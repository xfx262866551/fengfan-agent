package container

import (
	"context"
	"os"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/common"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/outbox"
	appruntime "github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// outboxRelayCleanupName is the ResourceCleaner hook that stops the relay;
// orderProductionCleanups promotes it so it stops before the database closes.
const outboxRelayCleanupName = "OutboxRelay"

// outboxDisabled reports whether WEKNORA_OUTBOX_DISABLED opts producers out of
// the transactional outbox, restoring best-effort post-commit side effects.
// It never stops the relay: events enqueued before the flag was flipped, or by
// pods with a different setting, must still be delivered.
func outboxDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("WEKNORA_OUTBOX_DISABLED"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func newOutboxRelay(db *gorm.DB) *outbox.RelayWorker {
	return outbox.NewRelayWorker(db, outbox.RelayConfig{})
}

// shouldRunOutboxRelay mirrors where background handlers run: worker and
// scheduler roles, and an api role without Redis, which executes worker
// handlers in-process (see module_background.go).
func shouldRunOutboxRelay(role appruntime.ProcessRole, redisAvailable bool) bool {
	return role.RunWorkers() || role.RunSchedulers() || (!redisAvailable && role.RunHTTPAPI())
}

// startOutboxRelay registers event handlers, starts the relay where background
// work runs, and switches producers to the outbox unless WEKNORA_OUTBOX_DISABLED
// is set. Producers switch on every role (including api) because approvals are
// served by the API while delivery happens on worker-capable processes.
func startOutboxRelay(
	relay *outbox.RelayWorker,
	borrow service.BorrowOutboxTarget,
	cleaner interfaces.ResourceCleaner,
) error {
	ctx := context.Background()
	if relay == nil || borrow == nil {
		return nil
	}
	if err := relay.Register(service.EventKBBorrowApproved, borrow.HandleBorrowApprovedOutbox); err != nil {
		return err
	}

	role := appruntime.ActiveProcessRole()
	redisAvailable := common.ParseRedisClientConfigFromEnv().Enabled()
	if shouldRunOutboxRelay(role, redisAvailable) {
		relay.Start(ctx)
		if cleaner != nil {
			cleaner.RegisterWithName(outboxRelayCleanupName, func() error {
				relay.StopWithin(cleanupStepTimeout)
				return nil
			})
		} else {
			logger.Warnf(ctx, "[Outbox] Relay started without ResourceCleaner; graceful shutdown stop hook is not registered")
		}
		logger.Infof(ctx, "[Outbox] Relay started (role=%s)", role)
	} else {
		logger.Infof(ctx, "[Outbox] Relay not started on role=%s; worker/scheduler pods deliver events", role)
	}

	if outboxDisabled() {
		logger.Warnf(ctx, "[Outbox] WEKNORA_OUTBOX_DISABLED is set; new approval side effects stay best-effort (relay still drains pending events)")
		return nil
	}
	borrow.EnableOutbox()
	return nil
}
