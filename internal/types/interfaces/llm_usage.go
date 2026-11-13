package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// LLMUsageRepository persists per-call LLM usage metering (PRD 8-10:
// token 计量 + server_tool_use 按次计费) and aggregates by department.
type LLMUsageRepository interface {
	// Create records one metered call. Caller fills TenantID / UserID /
	// Provider / Model / tokens / server_tool_use counts / Scene / SessionID.
	Create(ctx context.Context, usage *types.LLMUsage) error

	// ListByTenant returns usage rows for one tenant within a time window.
	ListByTenant(ctx context.Context, tenantID uint64, since, until time.Time, limit int) ([]*types.LLMUsage, error)

	// AggregateByDepartment returns per-department token/search totals
	// (joined through the org/tenant membership the wiring supplies via
	// deptLookup). The map key is the department/tenant id as string.
	AggregateByTenant(
		ctx context.Context, tenantID uint64, since, until time.Time,
	) (inputTokens, outputTokens int64, webSearchRequests int64, err error)
}
