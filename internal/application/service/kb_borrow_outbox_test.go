package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/outbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// P3-03: with the outbox enabled, approving a borrow request commits an outbox
// event atomically with the grant, and the relay writes the audit row and the
// requester notification in the same transaction that marks it delivered.
func TestKBBorrowApproval_TransactionalOutboxDeliversAuditAndNotification(t *testing.T) {
	svcIface, db, _ := kbGrantHarness(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1) // :memory: databases are per-connection
	require.NoError(t, db.AutoMigrate(&outbox.Event{}, &types.AuditLog{}))

	target, ok := svcIface.(BorrowOutboxTarget)
	require.True(t, ok)
	target.EnableOutbox()

	ctx := context.Background()
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}
	mgr3Caller := types.Caller{TenantID: 3, UserID: "mgr3"}
	requests, err := svcIface.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, intPtr(7), "outbox")
	require.NoError(t, err)
	reqID := requests[0].ID

	reviewed, err := svcIface.ReviewBorrowRequest(ctx, mgr3Caller, reqID, true, types.KBBorrowTargetSelf, nil, "ok")
	require.NoError(t, err)
	require.Equal(t, types.KBBorrowStatusApproved, reviewed.Status)
	require.NotNil(t, reviewed.GrantID)

	var events []outbox.Event
	require.NoError(t, db.Where("event_type = ?", EventKBBorrowApproved).Find(&events).Error)
	require.Len(t, events, 1)
	assert.Equal(t, outbox.StatusPending, events[0].Status)
	assert.Equal(t, reqID, events[0].AggregateID)

	countNotifications := func() int64 {
		var n int64
		require.NoError(t, db.Model(&types.Notification{}).
			Where("user_id = ? AND kind = ? AND source_id = ?", "emp", "kb_borrow", reqID).Count(&n).Error)
		return n
	}
	countAudits := func() int64 {
		var n int64
		require.NoError(t, db.Model(&types.AuditLog{}).
			Where("action = ? AND target_id = ?", types.AuditActionKBBorrowApproved, *reviewed.GrantID).Count(&n).Error)
		return n
	}
	assert.Zero(t, countNotifications(), "side effects must wait for the relay")
	assert.Zero(t, countAudits())

	// A second approval loses the CAS and must not enqueue another event.
	_, err = svcIface.ReviewBorrowRequest(ctx, mgr3Caller, reqID, true, types.KBBorrowTargetSelf, nil, "again")
	require.Error(t, err)
	var total int64
	require.NoError(t, db.Model(&outbox.Event{}).Count(&total).Error)
	assert.EqualValues(t, 1, total)

	relay := outbox.NewRelayWorker(db, outbox.RelayConfig{WorkerID: "test"})
	require.NoError(t, relay.Register(EventKBBorrowApproved, target.HandleBorrowApprovedOutbox))
	n, err := relay.RunOnce(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	var delivered outbox.Event
	require.NoError(t, db.Where("id = ?", events[0].ID).First(&delivered).Error)
	assert.Equal(t, outbox.StatusDelivered, delivered.Status)
	assert.EqualValues(t, 1, countNotifications())
	assert.EqualValues(t, 1, countAudits())

	var audit types.AuditLog
	require.NoError(t, db.Where("action = ?", types.AuditActionKBBorrowApproved).First(&audit).Error)
	assert.Equal(t, uint64(3), audit.TenantID)
	assert.Equal(t, "mgr3", audit.ActorUserID)
	assert.Equal(t, "kb-dept3", audit.ScopeID)

	// Notification writes are idempotent if a handler is ever re-run.
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return target.HandleBorrowApprovedOutbox(ctx, tx, &delivered)
	}))
	assert.EqualValues(t, 1, countNotifications())

	// Malformed payloads are rejected (and therefore retried / dead-lettered).
	bad := outbox.Event{ID: "bad", EventType: EventKBBorrowApproved, Payload: types.JSON(`{"request_id":""}`)}
	require.Error(t, target.HandleBorrowApprovedOutbox(ctx, db, &bad))
}
