package service

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// orgIdentityGate 阶段 1d（任务60/A53，design D4）：建库层级按身份白名单。
//
//	公司管理者（根租户 owner/admin）→ enterprise / personal
//	部门管理者（所在子租户 owner/admin）→ department / personal
//	普通员工 / API key    → personal（API key 保留 department 旧默认）
//
// 前端按身份过滤只是体验层，后端独立校验是安全边界。判定口径与
// OrgStructureService 一致（角色 + 租户类型组合），中间层各自拷贝一份
// 热路径实现的地方见 middleware.isCompanyAdminCaller——改动需同步。
type orgIdentityGate struct {
	tenantRepo interfaces.TenantRepository
	memberSvc  interfaces.TenantMemberService
	orgEnabled func(context.Context) bool
}

func newOrgIdentityGate(
	db *gorm.DB, memberSvc interfaces.TenantMemberService, settings interfaces.SystemSettingService,
) *orgIdentityGate {
	if db == nil {
		return nil
	}
	return &orgIdentityGate{
		tenantRepo: repository.NewTenantRepository(db),
		memberSvc:  memberSvc,
		orgEnabled: func(ctx context.Context) bool {
			return OrgStructureEnabled(ctx, settings)
		},
	}
}

// classify 把调用者的成员资格映射成两个身份位。deptManager 只在「当前执行
// 租户」上判定：A50③ 允许跨部门任职，但建库发生在执行租户里——成员身份
// 只够建个人库，管理者身份（切到所管部门后）才解锁部门库。
func (g *orgIdentityGate) classify(
	ctx context.Context, caller types.Caller,
) (companyAdmin, deptManager bool, err error) {
	if caller.UserID == "" || types.IsSyntheticUserID(caller.UserID) {
		return false, false, nil
	}
	memberships, err := g.memberSvc.ListByUser(ctx, caller.UserID)
	if err != nil {
		return false, false, err
	}
	for _, m := range memberships {
		if m == nil || (m.Role != types.TenantRoleOwner && m.Role != types.TenantRoleAdmin) {
			continue
		}
		tenant, tenantErr := g.tenantRepo.GetTenantByID(ctx, m.TenantID)
		if tenantErr != nil || tenant == nil {
			continue
		}
		if tenant.ParentID == nil {
			companyAdmin = true
		}
		if tenant.ParentID != nil && m.TenantID == caller.TenantID {
			deptManager = true
		}
	}
	return companyAdmin, deptManager, nil
}

// enforce 校验请求的层级并写回 kb.Hierarchy（CreateKnowledgeBase 落库前调用）。
func (g *orgIdentityGate) enforce(ctx context.Context, kb *types.KnowledgeBase) error {
	caller := types.CallerFromContext(ctx)
	synthetic := types.IsSyntheticUserID(caller.UserID)
	requested := types.KBHierarchy(strings.TrimSpace(string(kb.Hierarchy)))

	if !g.orgEnabled(ctx) {
		// design 3.2「回到现状」：开关关闭时保持历史行为——空值落 GORM 默认
		// department，显式值原样接受（独立部署没有部门/公司语义，强制 personal
		// 会把管理员建的工作区库变成"仅创建者可读"，破坏存量流程）。
		if requested == "" {
			kb.Hierarchy = types.KBHierarchyDepartment
		} else if !requested.IsValid() {
			kb.Hierarchy = types.KBHierarchyDepartment
		}
		return nil
	}

	if requested == "" {
		// D4：建库显式设置；缺省给最保守值。
		if synthetic {
			requested = types.KBHierarchyDepartment
		} else {
			requested = types.KBHierarchyPersonal
		}
	}
	if !requested.IsValid() {
		return werrors.NewValidationError("hierarchy 只能为 enterprise / department / personal")
	}

	companyAdmin, deptManager, err := g.classify(ctx, caller)
	if err != nil {
		return err
	}
	allowed := false
	switch {
	case companyAdmin:
		allowed = requested == types.KBHierarchyEnterprise || requested == types.KBHierarchyPersonal
	case deptManager:
		allowed = requested == types.KBHierarchyDepartment || requested == types.KBHierarchyPersonal
	case synthetic:
		// API key 没有人类身份：保留旧的工作区级语义（department/personal）。
		allowed = requested == types.KBHierarchyDepartment || requested == types.KBHierarchyPersonal
	default:
		allowed = requested == types.KBHierarchyPersonal
	}
	if !allowed {
		logger.Warnf(ctx, "KB hierarchy whitelist denied: user=%s tenant=%d requested=%s",
			caller.UserID, caller.TenantID, requested)
		return werrors.NewForbiddenError("当前身份无权创建该层级的知识库")
	}
	kb.Hierarchy = requested
	return nil
}

// enforceKBHierarchyWhitelist 是 CreateKnowledgeBase 的入口包装。
// gate 未接线（旧装配/测试）时保持历史默认 department，不做限制。
func (s *knowledgeBaseService) enforceKBHierarchyWhitelist(ctx context.Context, kb *types.KnowledgeBase) error {
	if s.orgIdentityGate == nil {
		if kb.Hierarchy == "" {
			kb.Hierarchy = types.KBHierarchyDepartment
		}
		return nil
	}
	return s.orgIdentityGate.enforce(ctx, kb)
}
