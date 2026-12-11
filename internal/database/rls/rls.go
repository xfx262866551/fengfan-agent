// Package rls applies PostgreSQL row-level security to tenant-scoped reads and
// writes. Policies are default-permissive: they filter only inside a transaction
// that opts in with SET LOCAL app.rls_enforced = 'on'.
package rls

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// P3-04 (Architecture #7b): PostgreSQL row-level security defense in depth.
//
// Migration 000197 installs tenant_isolation_rls_policy on tenant-scoped
// tables. The policies only filter rows inside a transaction that sets
// app.rls_enforced = 'on', which WithTenantRLSTx does with transaction-local
// set_config(..., true) so the settings never leak to other requests sharing a
// pooled connection (safe with PgBouncer transaction pooling).
//
// Enforcement is opt-in with WEKNORA_DB_RLS_ENFORCED=true and requires the
// application to connect as a NOBYPASSRLS, non-superuser role; superusers and
// BYPASSRLS roles ignore every policy (see CheckRLSRole).

// ErrRLSTenantRequired is returned when enforcement is on but no tenant (and
// no bypass) was supplied, so the query would otherwise see nothing.
var ErrRLSTenantRequired = errors.New("rls: tenant id is required when row-level security is enforced")

type bypassRLSKey struct{}

// IsRLSEnforced reports whether WEKNORA_DB_RLS_ENFORCED enables enforcement.
func IsRLSEnforced() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("WEKNORA_DB_RLS_ENFORCED"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// WithBypassRLS marks ctx so WithTenantRLSTx lets the transaction see all
// tenants. Use it only for audited cross-tenant system jobs.
func WithBypassRLS(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, bypassRLSKey{}, true)
}

// RLSBypassed reports whether ctx carries WithBypassRLS.
//
// revive suggests renaming this to Bypassed to avoid the rls.RLSBypassed stutter,
// but the name is part of the package's public surface and reads better at call
// sites that do not alias the import. Kept deliberately.
//
//nolint:revive // the RLS prefix is intentional at cross-tenant call sites.
func RLSBypassed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(bypassRLSKey{}).(bool)
	return v
}

func isPostgres(db *gorm.DB) bool {
	return db != nil && db.Dialector != nil && db.Dialector.Name() == "postgres"
}

// rlsSetConfigSQL sets the three policy GUCs for the current transaction only.
const rlsSetConfigSQL = "SELECT set_config('app.rls_enforced', 'on', true), " +
	"set_config('app.current_tenant_id', ?, true), " +
	"set_config('app.bypass_rls', ?, true)"

// WithTenantRLSTx runs fn with tenant row-level security for tenantID.
//
// When enforcement is off, or the database is not PostgreSQL (SQLite has no
// RLS), fn runs directly on db with ctx and no extra transaction, preserving
// existing behavior. When on, fn runs inside a transaction whose first
// statement sets the policy GUCs locally; tenantID 0 without WithBypassRLS
// fails closed with ErrRLSTenantRequired.
func WithTenantRLSTx(ctx context.Context, db *gorm.DB, tenantID uint64, fn func(tx *gorm.DB) error) error {
	if db == nil {
		return errors.New("rls: db is required")
	}
	if fn == nil {
		return errors.New("rls: fn is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !IsRLSEnforced() || !isPostgres(db) {
		return fn(db.WithContext(ctx))
	}
	bypass := RLSBypassed(ctx)
	if tenantID == 0 && !bypass {
		return ErrRLSTenantRequired
	}
	bypassValue := "off"
	if bypass {
		bypassValue = "on"
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(rlsSetConfigSQL, strconv.FormatUint(tenantID, 10), bypassValue).Error; err != nil {
			return err
		}
		return fn(tx)
	})
}

// CheckRLSRole reports whether the connected PostgreSQL role bypasses RLS
// (superuser or BYPASSRLS), in which case enforcement has no effect. It returns
// (false, nil) for non-PostgreSQL databases.
func CheckRLSRole(ctx context.Context, db *gorm.DB) (bypasses bool, role string, err error) {
	if !isPostgres(db) {
		return false, "", nil
	}
	var row struct {
		Rolname      string
		Rolsuper     bool
		Rolbypassrls bool
	}
	if err := db.WithContext(ctx).Raw(
		"SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user",
	).Scan(&row).Error; err != nil {
		return false, "", err
	}
	return row.Rolsuper || row.Rolbypassrls, row.Rolname, nil
}
