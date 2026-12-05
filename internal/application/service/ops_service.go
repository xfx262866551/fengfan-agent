package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 任务149/A75：运营看板的服务层——**权限边界就在这里**。
//
// 三条硬规则（设计 §5.5 / 风险 R8）：
//  1. 公司管理员：公司根租户 + 全部下属部门，可看任意员工与任意模型；
//  2. 部门管理员：**只有自己管理的那个部门**，越界由这里直接拒（handler 转 403）；
//  3. 普通员工：无权看榜单与他人流水。
//
// 判定放在服务层而不是 handler，是为了让「可见租户集合」只有一个来源——
// 任何新接口都必须经过它，不可能忘掉权限检查。

// ErrOpsForbidden 表示调用者无权查看目标范围。
var ErrOpsForbidden = errors.New("operation stats: forbidden for this caller")

// ErrOpsUserOutOfScope 表示目标员工不在调用者可见范围内。
var ErrOpsUserOutOfScope = errors.New("operation stats: target user is out of scope")

// OpsScope 是一次查询的授权范围。
type OpsScope struct {
	// TenantIDs 是本次可查询的租户集合（公司管理员是根+部门，部门管理员是单个部门）。
	TenantIDs []uint64
	// IsCompanyAdmin 决定是否允许查看全公司汇总。
	IsCompanyAdmin bool
	// DepartmentTenantID 非 0 时表示调用者是部门管理员（只能看这些部门的交集）。
	// 身兼多部门管理时这里为空，由 RequireDepartmentAccess 按 TenantIDs 逐个校验。
	DepartmentTenantID uint64
	// ManagedDepartmentIDs 列出调用者以 owner/admin 身份管理的部门。
	ManagedDepartmentIDs []uint64
}

// OpsService 提供运营看板的四类查询及阶段 10 AgentOps 轨迹/成果/盲区聚合。
type OpsService struct {
	ops       repository.OpsRepository
	tenants   interfaces.TenantService
	members   interfaces.TenantMemberService
	users     interfaces.UserService
	analytics *repository.OpsAnalyticsRepository
	quality   interfaces.KnowledgeQualityRepository
	audit     interfaces.AuditLogService
}

// NewOpsService constructs the service.
func NewOpsService(
	ops repository.OpsRepository,
	tenants interfaces.TenantService,
	members interfaces.TenantMemberService,
	users interfaces.UserService,
) *OpsService {
	return &OpsService{ops: ops, tenants: tenants, members: members, users: users}
}

// ResolveScope 计算调用者可查询的租户集合。
//
// 顺序刻意如此：先判「是不是公司管理员」（根租户 owner/admin），再判
// 「是不是某个部门的管理者」。两者都不是 → 无权访问看板。
func (s *OpsService) ResolveScope(ctx context.Context, caller *types.Caller) (*OpsScope, error) {
	if caller == nil {
		return nil, ErrOpsForbidden
	}
	userID := caller.UserID
	if userID == "" {
		// API key 调用没有「人」，看板是给人用的，一律拒绝。
		return nil, ErrOpsForbidden
	}

	root, err := s.tenants.GetCompanyRootTenant(ctx)
	if err != nil {
		return nil, err
	}

	memberships, err := s.members.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}

	isCompanyAdmin := types.IsSystemAdminFromContext(ctx)
	var allTenants []*types.Tenant
	if s.tenants != nil {
		if listed, listErr := s.tenants.ListTenants(ctx); listErr == nil {
			allTenants = listed
		} else {
			return nil, listErr
		}
	}
	tenantByID := make(map[uint64]*types.Tenant, len(allTenants))
	for _, t := range allTenants {
		if t != nil {
			tenantByID[t.ID] = t
		}
	}

	var managedDepartments []uint64
	seenDept := make(map[uint64]bool)
	for _, m := range memberships {
		if m.Role != types.TenantRoleOwner && m.Role != types.TenantRoleAdmin {
			continue
		}
		if root != nil && m.TenantID == root.ID {
			isCompanyAdmin = true
			continue
		}
		if root == nil {
			continue
		}
		dept := tenantByID[m.TenantID]
		if dept == nil || dept.ParentID == nil || *dept.ParentID != root.ID {
			continue
		}
		if dept.Status == types.DepartmentStatusDisabled || dept.DeletedAt.Valid {
			continue
		}
		if !seenDept[m.TenantID] {
			seenDept[m.TenantID] = true
			managedDepartments = append(managedDepartments, m.TenantID)
		}
	}

	if isCompanyAdmin {
		ids := []uint64{}
		if root != nil {
			ids = append(ids, root.ID)
		}
		departments, err := s.companyDepartments(ctx, root)
		if err != nil {
			return nil, err
		}
		ids = append(ids, departments...)
		return &OpsScope{TenantIDs: ids, IsCompanyAdmin: true}, nil
	}

	if len(managedDepartments) == 0 {
		// 普通员工：无看板权限（后续可单独提供「我的用量」卡片）。
		return nil, ErrOpsForbidden
	}
	// 部门管理员：只能看自己管理的部门；身兼多部门时全部可见（都是他管），
	// 但**不能**看全公司汇总——RequireDepartmentAccess(0) 会拒绝。
	return &OpsScope{
		TenantIDs:            managedDepartments,
		ManagedDepartmentIDs: managedDepartments,
	}, nil
}

// companyDepartments 返回公司根租户下属的全部部门租户 ID。
func (s *OpsService) companyDepartments(ctx context.Context, root *types.Tenant) ([]uint64, error) {
	if root == nil {
		return nil, nil
	}
	all, err := s.tenants.ListTenants(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]uint64, 0, len(all))
	for _, t := range all {
		if t == nil || t.ParentID == nil || *t.ParentID != root.ID {
			continue
		}
		if t.Status == types.DepartmentStatusDisabled {
			// 停用部门的历史用量仍属公司资产，公司管理员可以看。
			// 这里保留，只是不额外扩大范围。
		}
		out = append(out, t.ID)
	}
	return out, nil
}

// RequireDepartmentAccess 校验「请求里指定的部门」是否在调用者范围内。
//
// departmentTenantID == 0 表示不按部门过滤：只有公司管理员可以这么做。
func (s *OpsService) RequireDepartmentAccess(scope *OpsScope, departmentTenantID uint64) error {
	if scope == nil {
		return ErrOpsForbidden
	}
	if departmentTenantID == 0 {
		if scope.IsCompanyAdmin {
			return nil
		}
		return ErrOpsForbidden
	}
	for _, id := range scope.TenantIDs {
		if id == departmentTenantID {
			return nil
		}
	}
	return ErrOpsForbidden
}

// Overview 返回公司总览。
func (s *OpsService) Overview(
	ctx context.Context, scope *OpsScope, since, until time.Time,
) (*repository.OpsOverview, error) {
	return s.ops.Overview(ctx, scope.TenantIDs, since, until)
}

// Users 返回员工榜，并补齐姓名与部门名。
//
// 姓名来自用户表：llm_usage 只存 user_id（隐私最小化），姓名在这里 join
// 内存映射，避免 SQL 里跨库 join 用户表。
func (s *OpsService) Users(
	ctx context.Context, scope *OpsScope, since, until time.Time,
	limit int, orderBy, search string, departmentTenantID uint64,
) ([]*repository.OpsUserRow, error) {
	if err := s.RequireDepartmentAccess(scope, departmentTenantID); err != nil {
		return nil, err
	}
	trimmedSearch := strings.TrimSpace(search)
	fetchLimit := limit
	repoSearch := ""
	if trimmedSearch != "" {
		// 先拉榜再用用户表姓名/邮箱做不区分大小写匹配，不在 llm_usage 存姓名。
		fetchLimit = 1000
	}
	rows, err := s.ops.Users(
		ctx, scope.TenantIDs, since, until, fetchLimit, orderBy, repoSearch, departmentTenantID)
	if err != nil {
		return nil, err
	}
	emailByID := s.decorateUsers(ctx, rows)
	if trimmedSearch != "" {
		needle := strings.ToLower(trimmedSearch)
		filtered := make([]*repository.OpsUserRow, 0, len(rows))
		for _, row := range rows {
			if strings.Contains(strings.ToLower(row.UserName), needle) ||
				strings.Contains(strings.ToLower(emailByID[row.UserID]), needle) ||
				strings.Contains(strings.ToLower(row.UserID), needle) {
				filtered = append(filtered, row)
			}
		}
		if limit > 0 && len(filtered) > limit {
			filtered = filtered[:limit]
		}
		rows = filtered
	}
	return rows, nil
}

// UserActivities 返回单人行为流水；先校验目标用户确实在范围内。
func (s *OpsService) UserActivities(
	ctx context.Context, scope *OpsScope, userID string, since, until time.Time, limit int,
) ([]*repository.OpsActivityRow, error) {
	if scope == nil || userID == "" {
		return nil, ErrOpsForbidden
	}
	if !s.userInScope(ctx, scope, userID) {
		return nil, ErrOpsUserOutOfScope
	}
	return s.ops.UserActivities(ctx, scope.TenantIDs, userID, since, until, limit)
}

// Models 返回按真实模型/供应商的统计。
func (s *OpsService) Models(
	ctx context.Context, scope *OpsScope, since, until time.Time,
) ([]*repository.OpsModelRow, error) {
	return s.ops.Models(ctx, scope.TenantIDs, since, until)
}

// userInScope 判断目标用户是否属于调用者可见的任一租户。
func (s *OpsService) userInScope(ctx context.Context, scope *OpsScope, userID string) bool {
	memberships, err := s.members.ListByUser(ctx, userID)
	if err != nil {
		return false
	}
	for _, m := range memberships {
		for _, id := range scope.TenantIDs {
			if m.TenantID == id {
				return true
			}
		}
	}
	return false
}

// decorateUsers 补姓名与部门名并返回 userID -> email 映射（查不到就留空，不阻塞）。
func (s *OpsService) decorateUsers(ctx context.Context, rows []*repository.OpsUserRow) map[string]string {
	emailByID := make(map[string]string, len(rows))
	if len(rows) == 0 || s.users == nil {
		return emailByID
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UserID != "" {
			ids = append(ids, row.UserID)
		}
	}
	if len(ids) == 0 {
		return emailByID
	}
	byID, err := s.users.GetUsersByIDs(ctx, ids)
	if err != nil || len(byID) == 0 {
		return emailByID
	}
	root, _ := s.tenants.GetCompanyRootTenant(ctx)
	deptNames := s.departmentNames(ctx, root)
	for _, row := range rows {
		if u, ok := byID[row.UserID]; ok && u != nil {
			emailByID[row.UserID] = u.Email
			row.UserName = u.Username
			if row.UserName == "" {
				row.UserName = u.Email
			}
		}
		row.DepartmentName = deptNames[row.TenantID]
	}
	return emailByID
}

func (s *OpsService) departmentNames(ctx context.Context, root *types.Tenant) map[uint64]string {
	if root == nil {
		return nil
	}
	all, err := s.tenants.ListTenants(ctx)
	if err != nil {
		return nil
	}
	out := make(map[uint64]string, len(all))
	for _, t := range all {
		if t == nil || t.ParentID == nil || *t.ParentID != root.ID {
			continue
		}
		out[t.ID] = t.Name
	}
	return out
}
