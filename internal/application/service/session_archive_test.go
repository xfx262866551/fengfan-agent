package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/background"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

func TestSessionArchiveService(t *testing.T) {
	svc, db := newTestSessionService(t)
	svc.busyGate = NewSessionBusyGate()
	ctx := testSessionScopeContext(1, "alice")
	row := &types.Session{TenantID: 1, UserID: "alice", Title: "keep", LastRequestState: &types.SessionLastRequestState{AgentID: "keep-agent"}}
	require.NoError(t, db.Create(row).Error)
	_, err := svc.SetSessionArchived(testSessionScopeContext(1, "bob"), row.ID, true)
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
	_, err = svc.SetSessionArchived(testSessionScopeContext(2, "alice"), row.ID, true)
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
	_, release, err := svc.HoldSandboxTurn(ctx, row.ID, "")
	require.NoError(t, err)
	_, err = svc.SetSessionArchived(ctx, row.ID, true)
	require.ErrorIs(t, err, apperrors.ErrSessionArchiveBusy)
	release()
	svc.background = &BackgroundWork{Registry: background.NewMemoryActivityRegistry(nil)}
	ref := interfaces.SessionRef{TenantID: 1, SessionID: row.ID}
	require.NoError(t, svc.background.Registry.Add(ctx, ref, interfaces.BackgroundActivity{ID: "job", Kind: "shell"}, time.Minute, 0))
	_, err = svc.SetSessionArchived(ctx, row.ID, true)
	require.ErrorIs(t, err, apperrors.ErrSessionArchiveBusy)
	require.NoError(t, svc.background.Registry.Remove(ctx, ref, "job"))
	archived, err := svc.SetSessionArchived(ctx, row.ID, true)
	require.NoError(t, err)
	require.NotNil(t, archived.ArchivedAt)
	again, err := svc.SetSessionArchived(ctx, row.ID, true)
	require.NoError(t, err)
	require.True(t, archived.ArchivedAt.Equal(*again.ArchivedAt))
	require.Equal(t, "keep-agent", again.LastRequestState.AgentID)
	read, err := svc.GetOwnedSession(ctx, row.ID)
	require.NoError(t, err)
	require.NotNil(t, read.ArchivedAt)
	_, release, err = svc.HoldSandboxTurn(ctx, row.ID, "")
	require.ErrorIs(t, err, apperrors.ErrSessionArchived)
	release()
	// Shared-agent execution tenants must not change the session lookup scope.
	sharedCtx := types.WithSandboxTenantID(types.WithExecutionTenant(ctx, 99), 1)
	sharedReq := &types.QARequest{Session: row, TurnLeaseHeld: true}
	require.ErrorIs(t, svc.AgentQA(sharedCtx, sharedReq, nil), apperrors.ErrSessionArchived)
	require.ErrorIs(t, svc.KnowledgeQA(sharedCtx, sharedReq, nil), apperrors.ErrSessionArchived)
	// Stale caller snapshots must still be rejected before model/event work.
	req := &types.QARequest{Session: row}
	require.ErrorIs(t, svc.AgentQA(ctx, req, nil), apperrors.ErrSessionArchived)
	require.ErrorIs(t, svc.KnowledgeQA(ctx, req, nil), apperrors.ErrSessionArchived)
	restored, err := svc.SetSessionArchived(ctx, row.ID, false)
	require.NoError(t, err)
	require.Nil(t, restored.ArchivedAt)
	restored, err = svc.SetSessionArchived(ctx, row.ID, false)
	require.NoError(t, err)
	require.Nil(t, restored.ArchivedAt)
	_, release, err = svc.HoldSandboxTurn(ctx, row.ID, "")
	require.NoError(t, err)
	release()
	require.NoError(t, db.Delete(row).Error)
	_, err = svc.SetSessionArchived(ctx, row.ID, false)
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
}

func TestSessionArchiveRejectSnapshotWithoutRepository(t *testing.T) {
	now := time.Now()
	svc := &sessionService{}
	req := &types.QARequest{Session: &types.Session{ID: "s", ArchivedAt: &now}}
	require.ErrorIs(t, svc.AgentQA(context.Background(), req, nil), apperrors.ErrSessionArchived)
	require.ErrorIs(t, svc.KnowledgeQA(context.Background(), req, nil), apperrors.ErrSessionArchived)
}

// Pause the database write while the archive exclusion window is held.
type blockingArchiveRepository struct {
	interfaces.SessionRepository
	entered chan struct{}
	proceed chan struct{}
}

func (r *blockingArchiveRepository) SetArchived(ctx context.Context, tenant uint64, owner, id string, archived bool) (*types.Session, error) {
	close(r.entered)
	<-r.proceed
	return r.SessionRepository.(interfaces.SessionArchiveRepository).SetArchived(ctx, tenant, owner, id, archived)
}
func TestSessionArchiveExcludesConcurrentSend(t *testing.T) {
	svc, db := newTestSessionService(t)
	svc.busyGate = NewSessionBusyGate()
	ctx := testSessionScopeContext(1, "alice")
	row := &types.Session{TenantID: 1, UserID: "alice"}
	require.NoError(t, db.Create(row).Error)
	store := &blockingArchiveRepository{SessionRepository: svc.sessionRepo, entered: make(chan struct{}), proceed: make(chan struct{})}
	svc.sessionRepo = store
	done := make(chan error, 1)
	go func() { _, err := svc.SetSessionArchived(ctx, row.ID, true); done <- err }()
	<-store.entered
	_, release, err := svc.HoldSandboxTurn(ctx, row.ID, "")
	require.ErrorIs(t, err, sandbox.ErrSessionRewindLocked)
	release()
	close(store.proceed)
	require.NoError(t, <-done)
	_, release, err = svc.HoldSandboxTurn(ctx, row.ID, "")
	require.ErrorIs(t, err, apperrors.ErrSessionArchived)
	release()
}

type archiveLiveRunStub struct {
	interfaces.StreamManager
	live string
}

func (s archiveLiveRunStub) GetLiveRun(context.Context, string) (string, string, error) {
	return s.live, "request", nil
}
func TestSessionArchiveRejectsSharedLiveRun(t *testing.T) {
	svc, db := newTestSessionService(t)
	svc.busyGate = NewSessionBusyGate()
	svc.archiveLiveRuns = archiveLiveRunStub{live: "assistant"}
	row := &types.Session{TenantID: 1, UserID: "alice"}
	require.NoError(t, db.Create(row).Error)
	_, err := svc.SetSessionArchived(testSessionScopeContext(1, "alice"), row.ID, true)
	require.ErrorIs(t, err, apperrors.ErrSessionArchiveBusy)
}
