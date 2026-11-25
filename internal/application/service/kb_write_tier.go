package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// A32 / PRD 7.2-32：读写权限按层级锁定。
//
// 写判定是读判定的子集：先过同一条企业分层门（同租户/组织共享/审批授权/
// 个人库/敏感库），再叠加层级写角色。这样不会出现「搜不到却能改」；反过来
// 「能搜到但改不了」是设计本身（普通成员只读、共享只读）。
//
// 受信 worker 走 WithKBTaskWrite 的任务 grant，不由本判定覆盖——数据源同步、
// 文档提取等后台续跑必须保持可用（RequireKBWrite 会识别 task grant 并跳过）。

// SetEnterpriseTierWriteGate injects the A32 switch resolver.
func (s *knowledgeBaseService) SetEnterpriseTierWriteGate(fn func(context.Context) bool) {
	s.enterpriseTierWriteGate = fn
}

// CheckWritableForKB implements access.KBWriteTierChecker.
//
// Callers: KB access middleware (HTTP write routes), RequireKBWrite (service
// writes), and kbWritableIDs (agent wiki write scope).
func (s *knowledgeBaseService) CheckWritableForKB(
	ctx context.Context, kbID string, kbTenantID uint64,
) (bool, error) {
	if s == nil || kbID == "" || kbTenantID == 0 {
		return false, nil
	}
	// 任务157/A83：已归档为只读的离职个人库（CreatorID 清空）在任何开关状态下均不可写。
	if s.enterpriseGates.Meta != nil {
		if meta, ok, err := s.enterpriseGates.Meta.GetKBTierMeta(ctx, kbID); err == nil && ok &&
			types.KBHierarchy(meta.Hierarchy) == types.KBHierarchyPersonal && meta.CreatorID == "" {
			return false, nil
		}
	}
	// Switch off or gate unwired: keep the previous "creator OR Admin+" path.
	if s.enterpriseTierWriteGate == nil || !s.enterpriseTierWriteGate(ctx) ||
		s.enterpriseGates.Meta == nil {
		return true, nil
	}

	// 写 ⊆ 读：读门不过（个人库他人、敏感库未签、无共享/授权）就不允许写。
	readable, reason, err := s.enterpriseGates.CheckReadable(
		ctx, kbID, kbTenantID, types.OrgRoleViewer)
	if err != nil {
		return false, err
	}
	if !readable {
		logger.Debugf(ctx, "KB write denied by read gate: kb=%s reason=%s", kbID, reason)
		return false, nil
	}

	meta, ok, err := s.enterpriseGates.Meta.GetKBTierMeta(ctx, kbID)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	caller := types.CallerFromContext(ctx)
	switch types.KBHierarchy(meta.Hierarchy) {
	case types.KBHierarchyPersonal:
		// 个人库只有本人可增删改查（管理员也不例外）。
		return meta.CreatorID != "" && caller.UserID == meta.CreatorID, nil
	case types.KBHierarchyDepartment:
		// 部门库只有该部门管理者可写；普通成员、跨部门共享 editor 都只读。
		return caller.TenantID != 0 && caller.TenantID == meta.TenantID &&
			caller.Role.HasPermission(types.TenantRoleAdmin), nil
	case types.KBHierarchyEnterprise:
		// 企业库只有主租户（parent_id 链的根）管理者可写。
		if caller.TenantID == 0 || !caller.Role.HasPermission(types.TenantRoleAdmin) {
			return false, nil
		}
		root, err := s.tenantRootID(ctx, meta.TenantID)
		if err != nil {
			return false, err
		}
		return caller.TenantID == root, nil
	default:
		// 未知层级 fail-closed：不认识的库不能写。
		return false, nil
	}
}

// tenantRootID walks tenants.parent_id to the top-level workspace. Department
// workspaces are child tenants (000149); the enterprise manager is an Admin of
// the root.
func (s *knowledgeBaseService) tenantRootID(ctx context.Context, tenantID uint64) (uint64, error) {
	if tenantID == 0 {
		return 0, errors.New("tenant id is required")
	}
	if s.tenantRepo == nil {
		return tenantID, nil
	}
	current := tenantID
	for depth := 0; depth < 16; depth++ {
		tenant, err := s.tenantRepo.GetTenantByID(ctx, current)
		if err != nil {
			return 0, err
		}
		if tenant == nil {
			return 0, fmt.Errorf("tenant %d not found", current)
		}
		if tenant.ParentID == nil || *tenant.ParentID == 0 {
			return tenant.ID, nil
		}
		current = *tenant.ParentID
	}
	return 0, errors.New("tenant hierarchy exceeds depth limit")
}

// WireEnterpriseTierWriteGate wires the A32 switch to system settings. The
// tier gate itself (enterpriseGates) is installed by WireEnterpriseTierGate.
func WireEnterpriseTierWriteGate(
	svc interfaces.KnowledgeBaseService, settings interfaces.SystemSettingService,
) {
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	if settings == nil {
		kbs.SetEnterpriseTierWriteGate(func(context.Context) bool { return true })
		return
	}
	kbs.SetEnterpriseTierWriteGate(func(ctx context.Context) bool {
		return settings.GetBool(ctx,
			"enterprise.tier_write_gate",
			"ENTERPRISE_TIER_WRITE_GATE", true)
	})
}
