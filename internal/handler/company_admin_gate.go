package handler

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 任务147/A73④（设计 §3.3① / D4）：解析引擎与底层基础设施配置收归公司管理员。
//
// 前后端双端收口：前端隐藏入口（不是安全边界），后端在写入口忽略或拒绝非法
// 参数。这里只做「判定」，具体过滤由各入口按自身请求形状执行。
//
// 判定顺序与 OrgStructureService.IsCompanyAdmin 一致（owner/admin + 根租户），
// 并额外放行平台系统管理员。orgSvc 为 nil 时（单测/旧装配）退回上下文里的
// 租户信息heuristic：当前租户就是根租户且角色为 owner/admin——此时不额外查库。
func callerIsCompanyAdmin(ctx context.Context, orgSvc interfaces.OrgStructureService) bool {
	if types.IsSystemAdminFromContext(ctx) {
		return true
	}
	if orgSvc != nil {
		userID, _ := types.UserIDFromContext(ctx)
		if userID != "" {
			if ok, err := orgSvc.IsCompanyAdmin(ctx, userID); err == nil {
				return ok
			}
		}
	}
	tenant, ok := types.TenantInfoFromContext(ctx)
	if !ok || tenant == nil || tenant.ParentID != nil {
		return false
	}
	role := types.TenantRoleFromContext(ctx)
	return role == types.TenantRoleOwner || role == types.TenantRoleAdmin
}
