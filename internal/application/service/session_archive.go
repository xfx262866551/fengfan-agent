package service

import (
	"context"
	stderrors "errors"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// SetArchiveLiveRuns wires the same shared stream state used by HTTP sends.
func (s *sessionService) SetArchiveLiveRuns(streams interfaces.StreamManager) {
	s.archiveLiveRuns = streams
}

func (s *sessionService) rejectArchivedSend(ctx context.Context, sessionID string) error {
	if s.sessionRepo == nil {
		return nil
	}
	tenantID, ok := types.SandboxTenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return nil
	}
	row, err := s.sessionRepo.GetByID(ctx, tenantID, sessionID)
	if err != nil {
		return err
	}
	if row.ArchivedAt != nil {
		return apperrors.ErrSessionArchived
	}
	return nil
}

// Check under the send lease, not just the request's stale session snapshot.
func (s *sessionService) holdSandboxTurn(ctx context.Context, id, configID string) (context.Context, func(), error) {
	turnCtx, release, err := s.holdSandboxTurnLease(ctx, id, configID)
	if err != nil {
		return ctx, func() {}, err
	}
	if err := s.rejectArchivedSend(turnCtx, id); err != nil {
		release()
		return ctx, func() {}, err
	}
	return turnCtx, release, nil
}

// HTTP already holds the send lease; non-HTTP callers must take the same
// lease before any guardrail, model work or early-return reply runs.
func (s *sessionService) holdArchiveSend(ctx context.Context, req *types.QARequest) (context.Context, func(), error) {
	if req.Session.ArchivedAt != nil {
		return ctx, func() {}, apperrors.ErrSessionArchived
	}
	if req.Session.TenantID != 0 {
		ctx = types.WithSandboxTenantID(ctx, req.Session.TenantID)
	}
	if req.TurnLeaseHeld {
		return ctx, func() {}, s.rejectArchivedSend(ctx, req.Session.ID)
	}
	configID := ""
	if req.CustomAgent != nil {
		configID = req.CustomAgent.Config.SandboxConfigID
	}
	return s.holdSandboxTurn(ctx, req.Session.ID, configID)
}

func (s *sessionService) SetSessionArchived(ctx context.Context, id string, archived bool) (*types.Session, error) {
	source, err := s.GetOwnedSession(ctx, id)
	if err != nil {
		return nil, err
	}
	// Repeated operations never reset timestamps or revive deleted rows.
	if (source.ArchivedAt != nil) == archived {
		return source, nil
	}
	unlock, err := s.busyGate.TryLockRewind(id)
	if err != nil {
		return nil, apperrors.ErrSessionArchiveBusy
	}
	defer unlock()
	if archived {
		// Reuse the sandbox's exclusive session lock: it excludes both turn
		// leases and background activity registrations across replicas.
		workCtx := ctx
		release := func() {}
		var lockErr error
		mgr := s.sandboxMgr
		if s.sandboxPinner != nil {
			pin, err := s.sandboxPinner.Read(ctx, id)
			if err != nil {
				return nil, err
			}
			if !pin.IsZero() {
				mgr, err = resolveTenantSandboxForConfig(ctx, s.sandboxResolver, s.sandboxMgr, pin.TenantOr(source.TenantID), pin.ConfigID, nil)
				if err != nil {
					return nil, err
				}
			}
		}
		if locker, ok := mgr.(interface {
			LockRewindSession(context.Context, string) (context.Context, func(), error)
		}); ok {
			workCtx, release, lockErr = locker.LockRewindSession(ctx, id)
		} else if locker, ok := mgr.(interface {
			TryLockRewind(context.Context, string) (func(), error)
		}); ok {
			release, lockErr = locker.TryLockRewind(ctx, id)
		}

		if lockErr != nil {
			if stderrors.Is(lockErr, sandbox.ErrSessionRewindLocked) || stderrors.Is(lockErr, sandbox.ErrSessionTurnActive) || stderrors.Is(lockErr, sandbox.ErrSessionWorkActive) || stderrors.Is(lockErr, sandbox.ErrSessionWorkspaceBusy) {
				return nil, apperrors.ErrSessionArchiveBusy
			}
			return nil, lockErr
		}
		if release != nil {
			defer release()
		}
		if workCtx != nil {
			ctx = workCtx
		}
		if s.archiveLiveRuns != nil {
			live, _, err := s.archiveLiveRuns.GetLiveRun(ctx, id)
			if err != nil {
				return nil, err
			}
			if live != "" {
				return nil, apperrors.ErrSessionArchiveBusy
			}
		}
		if finder, ok := s.messageRepo.(rewindIncompleteFinder); ok {
			busy, err := finder.SessionHasIncompleteAssistant(ctx, id)
			if err != nil {
				return nil, err
			}
			if busy {
				return nil, apperrors.ErrSessionArchiveBusy
			}
		}
		if s.background != nil && s.background.Registry != nil {
			live, err := s.background.Registry.List(ctx, interfaces.SessionRef{TenantID: source.TenantID, SessionID: id})
			if err != nil {
				return nil, err
			}
			if len(live) > 0 {
				return nil, apperrors.ErrSessionArchiveBusy
			}
		}
	}
	store, ok := s.sessionRepo.(interfaces.SessionArchiveRepository)
	if !ok {
		return nil, apperrors.NewInternalServerError("session archive repository unavailable")
	}
	return store.SetArchived(ctx, source.TenantID, sessionUserIDFromContext(ctx), id, archived)
}
