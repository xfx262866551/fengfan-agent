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

	// AggregateByTenant sums one tenant's tokens/search over a window.
	AggregateByTenant(
		ctx context.Context, tenantID uint64, since, until time.Time,
	) (inputTokens, outputTokens, webSearchRequests int64, err error)

	// AggregateByTenants groups totals per tenant over a window (task 19
	// department dimension). Empty tenantIDs yields an empty result.
	AggregateByTenants(
		ctx context.Context, tenantIDs []uint64, since, until time.Time,
	) ([]DepartmentUsage, error)
}

// DepartmentUsage is one tenant's (department sub-tenant's) usage totals.
type DepartmentUsage struct {
	TenantID            uint64  `json:"tenant_id"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheHitRate        float64 `json:"cache_hit_rate"`
	WebSearchRequests   int64   `json:"web_search_requests"`
}
