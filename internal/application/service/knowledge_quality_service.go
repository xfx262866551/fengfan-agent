package service

import (
	"context"
	"time"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 任务156/A82：知识质量运营治理。
//
// 两件事：
//  1. 零命中/低命中文档巡检（本文件）；
//  2. 点踩转 FAQ（FeedbackService.PromoteToFAQ）。
//
// 巡检只读，绝不删文档（防坑 #2：到期或零命中都不是删除理由，删除必须人工）。

// DefaultZeroHitWindow 是巡检默认统计窗口。
const DefaultZeroHitWindow = 30 * 24 * time.Hour

// knowledgeQualityTenantLookup 是巡检判定可见范围所需的最小租户能力。
// 用窄接口而不是整个 TenantRepository：这里只要「取本租户」与「列子部门」，
// 而那个仓储接口有十几个方法。
type knowledgeQualityTenantLookup interface {
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
	ListChildTenants(ctx context.Context, parentID uint64) ([]*types.Tenant, error)
}

// KnowledgeQualityService 提供零命中/低命中文档巡检。
type KnowledgeQualityService struct {
	repo    interfaces.KnowledgeQualityRepository
	tenants knowledgeQualityTenantLookup
	members CompanyRootMemberLookup
	now     func() time.Time
}

// NewKnowledgeQualityService constructs the inspection service.
//
// 参数取 interfaces.TenantRepository 而不是窄接口：dig 只能按具体注册类型
// 解析依赖，窄接口没有注册项会让容器启动直接 FATAL。窄接口只用于服务内部
// 的测试替身（见 knowledgeQualityTenantLookup）。
func NewKnowledgeQualityService(
	repo interfaces.KnowledgeQualityRepository, tenants interfaces.TenantRepository,
) *KnowledgeQualityService {
	svc := &KnowledgeQualityService{repo: repo, now: time.Now}
	if tenants != nil {
		svc.tenants = tenants
	}
	return svc
}

// WithClock overrides the clock (tests).
func (s *KnowledgeQualityService) WithClock(now func() time.Time) *KnowledgeQualityService {
	s.now = now
	return s
}

// WithMemberLookup attaches a root-membership lookup (tests).
func (s *KnowledgeQualityService) WithMemberLookup(members CompanyRootMemberLookup) *KnowledgeQualityService {
	s.members = members
	return s
}

// ZeroHitDoc 是巡检接口返回的一行。
// ZeroHitDoc 是巡检接口返回的一行。
//
// 任务192/A103：x-agent 只投影「哪份文档、命中几次、何时到期」。FileName 与
// 租户 ID 不投影——文件名属隐私白名单之外，department 归属由调用方本来就
// 知道的 scope 表达。
type ZeroHitDoc struct {
	KnowledgeID     string     `json:"knowledge_id" extensions:"x-agent=knowledge_id"`
	Title           string     `json:"title" extensions:"x-agent"`
	FileName        string     `json:"file_name"`
	TenantID        uint64     `json:"tenant_id"`
	KnowledgeBaseID string     `json:"knowledge_base_id" extensions:"x-agent"`
	HitCount        int64      `json:"hit_count" extensions:"x-agent"`
	LastHitAt       *time.Time `json:"last_hit_at"`
	CreatedAt       time.Time  `json:"created_at" extensions:"x-agent"`
	ExpiresAt       *time.Time `json:"expires_at" extensions:"x-agent"`
}

// ZeroHitDocList 是巡检结果（含查询口径，便于前端显示"统计的是什么"）。
type ZeroHitDocList struct {
	Items       []ZeroHitDoc `json:"items" extensions:"x-agent"`
	Days        int          `json:"days" extensions:"x-agent"`
	MaxHits     int          `json:"max_hits" extensions:"x-agent"`
	Total       int          `json:"total" extensions:"x-agent"`
	ScopeTenant int          `json:"scope_tenant_count" extensions:"x-agent"`
}

// ZeroHitDocs 返回调用者可见范围内的零命中/低命中文档。
//
// 权限口径（与路由守卫一致）：只有公司根租户的管理员能看全公司；此处的
// service 层再判一次，是因为路由守卫只表达"是不是某个租户的 Admin"，
// 表达不了"是不是**公司根**的管理员"。
func (s *KnowledgeQualityService) ZeroHitDocs(
	ctx context.Context, caller types.Caller, days, maxHits, limit int,
) (*ZeroHitDocList, error) {
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	scopeIDs, err := s.resolveScopeTenants(ctx, caller)
	if err != nil {
		return nil, err
	}
	if days <= 0 {
		days = 30
	}
	if days > 365 {
		days = 365
	}
	if maxHits < 0 {
		maxHits = 0
	}
	since := s.now().Add(-time.Duration(days) * 24 * time.Hour)

	rows, err := s.repo.ZeroHitDocs(ctx, scopeIDs, since, maxHits, limit)
	if err != nil {
		return nil, err
	}
	items := make([]ZeroHitDoc, 0, len(rows))
	for _, row := range rows {
		items = append(items, ZeroHitDoc{
			KnowledgeID:     row.KnowledgeID,
			Title:           row.Title,
			FileName:        row.FileName,
			TenantID:        row.TenantID,
			KnowledgeBaseID: row.KnowledgeBaseID,
			HitCount:        row.HitCount,
			LastHitAt:       row.LastHitAt,
			CreatedAt:       row.CreatedAt,
			ExpiresAt:       row.ExpiresAt,
		})
	}
	return &ZeroHitDocList{
		Items:       items,
		Days:        days,
		MaxHits:     maxHits,
		Total:       len(items),
		ScopeTenant: len(scopeIDs),
	}, nil
}

// CompanyScopeTenants 返回调用者可治理的公司租户集合。
//
// 只有**公司根租户**的 owner/admin 通过；部门子租户的管理员与员工一律
// 403（§4 ⑥ 的负对照）。路由上的 AdminOrSystemAdmin 只看"本租户是否 admin"，
// 部门管理员在自己的子租户里正是 admin，因此这条判定必须在 service 层做。
//
// 返回顺序：根租户在前，其后是全部子部门。
func (s *KnowledgeQualityService) CompanyScopeTenants(
	ctx context.Context, caller types.Caller,
) ([]uint64, error) {
	return s.resolveScopeTenants(ctx, caller)
}

// resolveScopeTenants 计算可治理的公司租户集合（见 CompanyScopeTenants）。
func (s *KnowledgeQualityService) resolveScopeTenants(
	ctx context.Context, caller types.Caller,
) ([]uint64, error) {
	return resolveCompanyScopeTenants(ctx, s.tenants, caller, s.members)
}

// resolveCompanyScopeTenants 是「公司根管理员才能治理全公司」这一判定的
// 唯一实现。零命中巡检与点踩队列/转 FAQ 共用它，保证两处口径不会漂移。
//
// 平台系统管理员同样按公司根展开（他们被授权管整个安装，只给活动租户
// 反而看不到部门数据）；在根租户持有活跃 Owner/Admin 资格的公司管理员即便当前
// 切到子部门也照常放行；普通部门子租户管理员即使在本租户是 admin 也一律 403（§4 ⑥ 负对照）。
func resolveCompanyScopeTenants(
	ctx context.Context,
	tenants knowledgeQualityTenantLookup,
	caller types.Caller,
	memberLookups ...CompanyRootMemberLookup,
) ([]uint64, error) {
	if caller.TenantID == 0 {
		return nil, werrors.NewForbiddenError("无权访问知识质量治理")
	}
	if tenants == nil {
		return nil, werrors.NewServiceUnavailableError("无法解析工作空间层级")
	}
	tenant, err := tenants.GetTenantByID(ctx, caller.TenantID)
	if err != nil {
		return nil, err
	}
	if tenant == nil {
		return nil, werrors.NewNotFoundError("工作空间不存在")
	}
	// 定位公司根：调用者若已在根租户就用它，否则沿 parent_id 走上去。
	rootID := tenant.ID
	for depth := 0; depth < 16; depth++ {
		current, err := tenants.GetTenantByID(ctx, rootID)
		if err != nil {
			return nil, err
		}
		if current == nil {
			return nil, werrors.NewNotFoundError("工作空间不存在")
		}
		if current.ParentID == nil || *current.ParentID == 0 {
			break
		}
		rootID = *current.ParentID
	}

	systemAdmin := types.IsSystemAdminFromContext(ctx)
	if !systemAdmin {
		isRootTenant := tenant.ParentID == nil || *tenant.ParentID == 0
		authorized := isRootTenant && caller.Role.HasPermission(types.TenantRoleAdmin)
		if !authorized {
			var members CompanyRootMemberLookup
			if len(memberLookups) > 0 && memberLookups[0] != nil {
				members = memberLookups[0]
			} else {
				members = LookupCompanyRootMemberReader(tenants)
			}
			ok, mErr := hasActiveCompanyRootAdminMembership(ctx, members, caller.UserID, rootID)
			if mErr != nil {
				return nil, mErr
			}
			if !ok {
				return nil, werrors.NewForbiddenError("知识质量治理仅对公司管理员开放")
			}
		}
	}
	children, err := tenants.ListChildTenants(ctx, rootID)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, 1+len(children))
	ids = append(ids, rootID)
	for _, child := range children {
		if child != nil && child.ID != 0 {
			ids = append(ids, child.ID)
		}
	}
	return ids, nil
}
