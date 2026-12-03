package service

import (
	"context"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// DepartmentUsageRow 是部门维度报表的一行（任务19 / A9 部门归因）。
//
// 任务192/A103：x-agent 投影部门名与各项计数。tenant_id 也投影——它是
// document_workflow.list 等「按部门视角」操作的入参，助手需要它才能把
// 用户说的「研发部」映射成可执行的路径参数。
type DepartmentUsageRow struct {
	TenantID            uint64  `json:"tenant_id" extensions:"x-agent=dept_tenant_id"`
	DepartmentName      string  `json:"department_name" extensions:"x-agent"`
	IsRoot              bool    `json:"is_root" extensions:"x-agent"`
	InputTokens         int64   `json:"input_tokens" extensions:"x-agent"`
	OutputTokens        int64   `json:"output_tokens" extensions:"x-agent"`
	CacheReadTokens     int64   `json:"cache_read_tokens" extensions:"x-agent"`
	CacheCreationTokens int64   `json:"cache_creation_tokens" extensions:"x-agent"`
	CacheHitRate        float64 `json:"cache_hit_rate" extensions:"x-agent"`
	WebSearchRequests   int64   `json:"web_search_requests" extensions:"x-agent"`
}

// DepartmentUsageReport 是按部门分组的用量报表。
type DepartmentUsageReport struct {
	Period              string               `json:"period" extensions:"x-agent"`
	Departments         []DepartmentUsageRow `json:"departments" extensions:"x-agent"`
	InputTokens         int64                `json:"input_tokens" extensions:"x-agent"`
	OutputTokens        int64                `json:"output_tokens" extensions:"x-agent"`
	CacheReadTokens     int64                `json:"cache_read_tokens" extensions:"x-agent"`
	CacheCreationTokens int64                `json:"cache_creation_tokens" extensions:"x-agent"`
	CacheHitRate        float64              `json:"cache_hit_rate" extensions:"x-agent"`
	WebSearches         int64                `json:"web_search_requests" extensions:"x-agent"`
	UnmappedCount       int64                `json:"unmapped_tenants" extensions:"x-agent"`
}

// UsageDepartmentService 把 llm_usage 按部门（子租户）分组汇总（任务19）。
// D1 修订三：部门=子租户；external_org_nodes 提供 tenant_id → 部门名。
// 未映射到任何部门的租户（例如个人空间）单独计数，不丢失用量。
type UsageDepartmentService struct {
	usage interfaces.LLMUsageRepository
	orgs  repository.ExternalOrgNodeRepository
}

// NewUsageDepartmentService constructs the service.
func NewUsageDepartmentService(
	usage interfaces.LLMUsageRepository, orgs repository.ExternalOrgNodeRepository,
) *UsageDepartmentService {
	return &UsageDepartmentService{usage: usage, orgs: orgs}
}

// ByDepartment 返回指定时间窗内的部门用量报表。
// rootTenantID 是申报表的汇总租户（通常是企业主租户）；为 0 时包含全部租户。
func (s *UsageDepartmentService) ByDepartment(
	ctx context.Context, rootTenantID uint64, since, until time.Time, period string,
) (*DepartmentUsageReport, error) {
	nodes, err := s.orgs.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	nameByTenant := make(map[uint64]string, len(nodes))
	rootByTenant := make(map[uint64]bool, len(nodes))
	tenantIDs := make([]uint64, 0, len(nodes))
	for _, node := range nodes {
		if node.TenantID == 0 {
			continue
		}
		if _, ok := nameByTenant[node.TenantID]; !ok {
			tenantIDs = append(tenantIDs, node.TenantID)
		}
		nameByTenant[node.TenantID] = node.Name
		rootByTenant[node.TenantID] = node.IsRoot
	}
	if rootTenantID != 0 {
		if _, ok := nameByTenant[rootTenantID]; !ok {
			nameByTenant[rootTenantID] = ""
			tenantIDs = append(tenantIDs, rootTenantID)
		}
	}

	rows, err := s.usage.AggregateByTenants(ctx, tenantIDs, since, until)
	if err != nil {
		return nil, err
	}
	report := &DepartmentUsageReport{Period: period, Departments: make([]DepartmentUsageRow, 0, len(rows))}
	seen := make(map[uint64]bool, len(rows))
	for _, row := range rows {
		seen[row.TenantID] = true
		report.Departments = append(report.Departments, DepartmentUsageRow{
			TenantID: row.TenantID, DepartmentName: nameByTenant[row.TenantID],
			IsRoot:      rootByTenant[row.TenantID],
			InputTokens: row.InputTokens, OutputTokens: row.OutputTokens,
			CacheReadTokens: row.CacheReadTokens, CacheCreationTokens: row.CacheCreationTokens,
			CacheHitRate:      row.CacheHitRate,
			WebSearchRequests: row.WebSearchRequests,
		})
		report.InputTokens += row.InputTokens
		report.OutputTokens += row.OutputTokens
		report.CacheReadTokens += row.CacheReadTokens
		report.CacheCreationTokens += row.CacheCreationTokens
		report.WebSearches += row.WebSearchRequests
	}
	if report.InputTokens > 0 && report.CacheReadTokens > 0 {
		if report.CacheReadTokens >= report.InputTokens {
			report.CacheHitRate = 1.0
		} else {
			report.CacheHitRate = float64(report.CacheReadTokens) / float64(report.InputTokens)
		}
	}
	// 已映射但窗口内无用量的部门补 0 行：报表需要完整部门清单。
	for _, tenantID := range tenantIDs {
		if seen[tenantID] {
			continue
		}
		report.Departments = append(report.Departments, DepartmentUsageRow{
			TenantID: tenantID, DepartmentName: nameByTenant[tenantID],
			IsRoot: rootByTenant[tenantID],
		})
	}
	sort.SliceStable(report.Departments, func(i, j int) bool {
		left := report.Departments[i]
		right := report.Departments[j]
		if left.IsRoot != right.IsRoot {
			return left.IsRoot // 根部门置顶
		}
		return left.InputTokens+left.OutputTokens > right.InputTokens+right.OutputTokens
	})
	return report, nil
}
