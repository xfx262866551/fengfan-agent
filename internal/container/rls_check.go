package container

import (
	"context"

	"github.com/Tencent/WeKnora/internal/database/rls"
	"github.com/Tencent/WeKnora/internal/logger"
	"gorm.io/gorm"
)

// warnIfRLSIneffective logs loudly when WEKNORA_DB_RLS_ENFORCED is on but the
// connected PostgreSQL role is a superuser or has BYPASSRLS, in which case
// every tenant_isolation_rls_policy (migration 000197) is silently ignored.
func warnIfRLSIneffective(db *gorm.DB) {
	if !rls.IsRLSEnforced() || db == nil {
		return
	}
	ctx := context.Background()
	bypasses, role, err := rls.CheckRLSRole(ctx, db)
	if err != nil {
		logger.Warnf(ctx, "[RLS] could not inspect database role: %v", err)
		return
	}
	if bypasses {
		logger.Warnf(ctx, "[RLS] WEKNORA_DB_RLS_ENFORCED=true but database role %q is superuser/BYPASSRLS; "+
			"row-level security has NO effect. Connect as a NOBYPASSRLS, non-superuser role.", role)
		return
	}
	logger.Infof(ctx, "[RLS] Row-level security enforcement active for role %q", role)
}
