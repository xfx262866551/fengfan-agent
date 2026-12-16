package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// Optional readiness checks for tools whose backing service is always wired by
// the container but can still be empty for a tenant. registerTools hides such a
// tool when the check says nothing is usable, instead of offering one whose
// every call fails and trips the tool-failure breaker.
//
// The checks are optional on purpose: a dependency that only implements the
// tool's runner interface (test stubs, older wiring) keeps the tool registered.

// externalDBAvailabilityChecker reports whether a tenant has at least one
// enabled external datasource that query_external_db can run against.
type externalDBAvailabilityChecker interface {
	HasEnabledDataSources(ctx context.Context, tenantID uint64) bool
}

// agentWorkflowAvailabilityChecker reports whether a tenant has at least one
// published workflow that run_agent_workflow can execute.
type agentWorkflowAvailabilityChecker interface {
	HasPublishedWorkflows(ctx context.Context, tenantID uint64) bool
}

// agentToolTenantID resolves the tenant the tool will run under, using the same
// sources the tools read: the tenant context key first, then the caller.
func agentToolTenantID(ctx context.Context) uint64 {
	if tenantID, ok := types.TenantIDFromContext(ctx); ok && tenantID != 0 {
		return tenantID
	}
	return types.CallerFromContext(ctx).TenantID
}

// agentToolResourceAvailable runs check when dep implements the optional
// checker C. It returns true when dep does not implement C, or when there is no
// tenant to check against, so the registration decision stays as it was before
// the check existed.
func agentToolResourceAvailable[C any](ctx context.Context, dep any, check func(C, uint64) bool) bool {
	checker, ok := dep.(C)
	if !ok {
		return true
	}
	tenantID := agentToolTenantID(ctx)
	if tenantID == 0 {
		return true
	}
	return check(checker, tenantID)
}
