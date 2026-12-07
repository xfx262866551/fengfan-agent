package datasource

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTask229_SchedulerReconcileAndStaleScheduleSkip(t *testing.T) {
	repo := newFakeDataSourceRepo()
	syncLogRepo := newFakeSyncLogRepo()
	enqueuer := &fakeTaskEnqueuer{}
	sched := NewScheduler(repo, syncLogRepo, enqueuer)

	ctx := context.Background()
	require.NoError(t, sched.Start(ctx))
	defer sched.Stop()

	// Peer replica inserts a new active data source in DB; Reconcile must pick it up.
	require.NoError(t, repo.Create(ctx, &types.DataSource{
		ID:           "ds-peer",
		TenantID:     1,
		Status:       types.DataSourceStatusActive,
		SyncSchedule: "0 0 * * * *",
	}))
	sched.Reconcile(ctx)
	assert.Equal(t, 1, sched.EntryCount())

	// Peer replica changes schedule in DB; stale triggerSync with old schedule must skip and re-sync!
	require.NoError(t, repo.Update(ctx, &types.DataSource{
		ID:           "ds-peer",
		TenantID:     1,
		Status:       types.DataSourceStatusActive,
		SyncSchedule: "0 30 * * * *",
	}))
	sched.triggerSyncWithSchedule("ds-peer", 1, "0 0 * * * *")
	assert.Equal(t, int64(0), enqueuer.count.Load(), "stale schedule tick must not enqueue sync")

	// Valid current schedule tick enqueues sync.
	sched.triggerSyncWithSchedule("ds-peer", 1, "0 30 * * * *")
	assert.Equal(t, int64(1), enqueuer.count.Load())

	// Peer replica pauses data source; Reconcile removes cron entry.
	require.NoError(t, repo.UpdateStatus(ctx, "ds-peer", types.DataSourceStatusPaused))
	sched.Reconcile(ctx)
	assert.Equal(t, 0, sched.EntryCount())
}
