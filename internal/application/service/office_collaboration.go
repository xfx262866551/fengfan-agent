package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 任务180/A91：实时态势的**范围裁剪**与快照组装（design D5）。
//
// 三级可见范围是本文件的全部意义：
//
//	公司管理员（root Owner/Admin）  看全公司；可带 ?dept_tenant_id= 下钻某部门
//	部门管理员（部门 Owner/Admin）  仅本部门
//	普通员工                      仅本人
//
// 越权一律 ErrOfficeForbidden（handler 映射 403），且跨部门查询额外写
// `rbac.access_denied` 审计——这条是 tasks 180 明确要求的。

var (
	// ErrOfficeForbidden 表示调用者试图越过自己的可见范围（403）。
	ErrOfficeForbidden = errors.New("office collaboration access denied")
	// ErrOfficeInvalid 表示入参非法（400）。
	ErrOfficeInvalid = errors.New("invalid office collaboration request")
)

// OfficeScope 是一次查询被裁剪后的可见范围。
type OfficeScope struct {
	// Kind 是 company / department / self。
	Kind string
	// CompanyTenantID 是公司根租户。
	CompanyTenantID uint64
	// DeptTenantID 是本次视图覆盖的部门（0 = 全公司或本人）。
	DeptTenantID uint64
	// CallerTenantID 是调用者所在租户。
	CallerTenantID uint64
	// CallerUserID 是调用者。
	CallerUserID string
	// SelfOnly 表示只能看本人。
	SelfOnly bool
}

// OfficeMemberReader 是态势服务需要的成员面（窄接口）。
type OfficeMemberReader interface {
	GetMembership(ctx context.Context, userID string, tenantID uint64) (*types.TenantMember, error)
	ListByTenant(ctx context.Context, tenantID uint64) ([]*types.TenantMember, error)
}

// OfficeUserReader 是态势服务需要的用户面（窄接口）。
// 与 interfaces.UserService 的批量签名一致（返回 map），避免多一层适配。
type OfficeUserReader interface {
	GetUsersByIDs(ctx context.Context, ids []string) (map[string]*types.User, error)
}

// OfficeTenantReader 是态势服务需要的租户面（窄接口）。
type OfficeTenantReader interface {
	GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error)
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
	ListChildTenants(ctx context.Context, parentID uint64) ([]*types.Tenant, error)
}

// OfficeAuditSink 是审计窄接口（跨部门拒绝时写 rbac.access_denied）。
type OfficeAuditSink interface {
	Log(ctx context.Context, entry *types.AuditLog) error
}

// OfficeCollaborationService 组装实时态势快照与时间轴。
type OfficeCollaborationService struct {
	presence *TeamPresenceAggregator
	members  OfficeMemberReader
	users    OfficeUserReader
	tenants  OfficeTenantReader
	audit    OfficeAuditSink
}

// NewOfficeCollaborationServiceForContainer 用容器可解析的具体接口构造服务。
func NewOfficeCollaborationServiceForContainer(
	presence *TeamPresenceAggregator,
	members interfaces.TenantMemberService,
	users interfaces.UserService,
	tenants interfaces.TenantRepository,
	audit interfaces.AuditLogService,
) *OfficeCollaborationService {
	var sink OfficeAuditSink
	if audit != nil {
		sink = audit
	}
	return &OfficeCollaborationService{
		presence: presence,
		members:  members,
		users:    users,
		tenants:  tenants,
		audit:    sink,
	}
}

// ResolveScope 计算调用者的可见范围。
//
// requestedDept 非 0 表示调用方要求下钻某部门；只有公司管理员可以这么做，
// 其他人带这个参数一律 403（不是静默忽略——静默忽略会让越权探测无声无息）。
func (s *OfficeCollaborationService) ResolveScope(
	ctx context.Context, pathTenantID uint64, requestedDept uint64,
) (*OfficeScope, error) {
	if s == nil {
		return nil, werrors.NewServiceUnavailableError("office collaboration service is not configured")
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" || caller.TenantID == 0 {
		return nil, werrors.NewUnauthorizedError("missing caller identity")
	}
	root, err := s.companyRoot(ctx)
	if err != nil {
		return nil, err
	}
	// 路径租户必须落在「调用者可管理的范围」内：根租户（公司视图）或调用者自己的租户。
	// 这样 /tenants/12/office/presence 由租户 11 的部门管理员调用会被这里挡下。
	if root != nil && pathTenantID != root.ID && pathTenantID != caller.TenantID {
		s.denyAndAudit(ctx, caller, pathTenantID, "tenant_mismatch")
		return nil, ErrOfficeForbidden
	}

	scope := &OfficeScope{
		CompanyTenantID: 0,
		DeptTenantID:    0,
		CallerTenantID:  caller.TenantID,
		CallerUserID:    caller.UserID,
	}
	if root != nil {
		scope.CompanyTenantID = root.ID
	}

	// 公司管理员：看全公司，可下钻。
	if root != nil && caller.TenantID == root.ID && isOfficeAdmin(caller.Role) {
		scope.Kind = "company"
		if requestedDept != 0 {
			// 下钻目标必须是本公司的部门（否则等于跨公司）。
			dept, deptErr := s.tenants.GetTenantByID(ctx, requestedDept)
			if deptErr != nil || dept == nil || dept.ParentID == nil || *dept.ParentID != root.ID {
				s.denyAndAudit(ctx, caller, requestedDept, "invalid_department_drilldown")
				return nil, ErrOfficeForbidden
			}
			scope.Kind = "department"
			scope.DeptTenantID = requestedDept
		}
		return scope, nil
	}

	// 部门管理员：仅本部门。
	if isOfficeAdmin(caller.Role) && (root == nil || caller.TenantID != root.ID) {
		if requestedDept != 0 && requestedDept != caller.TenantID {
			s.denyAndAudit(ctx, caller, requestedDept, "cross_department")
			return nil, ErrOfficeForbidden
		}
		scope.Kind = "department"
		scope.DeptTenantID = caller.TenantID
		return scope, nil
	}

	// 普通员工：仅本人。带 dept 参数即越权。
	if requestedDept != 0 && requestedDept != caller.TenantID {
		s.denyAndAudit(ctx, caller, requestedDept, "employee_cross_department")
		return nil, ErrOfficeForbidden
	}
	scope.Kind = "self"
	scope.SelfOnly = true
	return scope, nil
}

// isOfficeAdmin 判定公司/部门管理员（Owner 或 Admin）。
func isOfficeAdmin(role types.TenantRole) bool {
	return role == types.TenantRoleOwner || role == types.TenantRoleAdmin
}

// denyAndAudit 写一条 rbac.access_denied 审计（失败不阻断拒绝）。
func (s *OfficeCollaborationService) denyAndAudit(
	ctx context.Context, caller types.Caller, target uint64, reason string,
) {
	if s.audit == nil {
		return
	}
	detail := types.JSON([]byte(`{"reason":"` + reason + `","target_tenant_id":` + strconvUint(target) + `}`))
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    caller.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditActionAccessDenied,
		TargetType:  "office_presence",
		TargetID:    strconvUint(target),
		Details:     detail,
		Outcome:     types.AuditOutcomeDenied,
	})
}

// companyRoot 读公司根租户（nil 安全）。
func (s *OfficeCollaborationService) companyRoot(ctx context.Context) (*types.Tenant, error) {
	if s.tenants == nil {
		return nil, nil
	}
	return s.tenants.GetCompanyRootTenant(ctx)
}

// visibleMembers 返回本次视图覆盖的成员（去重后的 userID + 其租户）。
//
// 员工视图只返回本人；部门视图返回该部门成员；公司视图返回根租户 + 全部子部门成员。
func (s *OfficeCollaborationService) visibleMembers(
	ctx context.Context, scope *OfficeScope,
) ([]*types.TenantMember, error) {
	if s.members == nil {
		return nil, werrors.NewServiceUnavailableError("tenant member service is not configured")
	}
	switch {
	case scope.SelfOnly:
		member, err := s.members.GetMembership(ctx, scope.CallerUserID, scope.CallerTenantID)
		if err != nil {
			return nil, err
		}
		if member == nil {
			// 调用者在当前租户没有成员行：只给一个占位（仍有本人态势）。
			return []*types.TenantMember{{
				UserID: scope.CallerUserID, TenantID: scope.CallerTenantID,
				Status: types.TenantMemberStatusActive,
			}}, nil
		}
		return []*types.TenantMember{member}, nil
	case scope.DeptTenantID != 0:
		return s.members.ListByTenant(ctx, scope.DeptTenantID)
	default:
		// 公司视图：根租户 + 全部子部门。
		out, err := s.members.ListByTenant(ctx, scope.CompanyTenantID)
		if err != nil {
			return nil, err
		}
		children, childErr := s.tenants.ListChildTenants(ctx, scope.CompanyTenantID)
		if childErr != nil {
			return nil, childErr
		}
		for _, child := range children {
			if child == nil {
				continue
			}
			rows, listErr := s.members.ListByTenant(ctx, child.ID)
			if listErr != nil {
				continue
			}
			out = append(out, rows...)
		}
		return out, nil
	}
}

// Presence 组装 /presence 响应（已按 scope 裁剪）。
func (s *OfficeCollaborationService) Presence(
	ctx context.Context, scope *OfficeScope,
) (*types.OfficePresenceSnapshot, error) {
	now := time.Now()
	members, err := s.visibleMembers(ctx, scope)
	if err != nil {
		return nil, err
	}
	snapshot := &types.OfficePresenceSnapshot{
		CompanyTenantID: scope.CompanyTenantID,
		ScopeTenantID:   scope.DeptTenantID,
		Scope:           scope.Kind,
		GeneratedAt:     now.Format(time.RFC3339),
	}
	if snapshot.ScopeTenantID == 0 {
		snapshot.ScopeTenantID = scope.CompanyTenantID
	}

	// 只保留活跃成员（停用/待审批的不是「在场员工」）。
	active := make([]*types.TenantMember, 0, len(members))
	seen := make(map[string]struct{}, len(members))
	for _, m := range members {
		if m == nil || m.UserID == "" {
			continue
		}
		if m.Status != types.TenantMemberStatusActive {
			continue
		}
		key := presenceKey(m.TenantID, m.UserID)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		active = append(active, m)
	}

	names := s.displayNames(ctx, active)
	deptNames := s.departmentNames(ctx, active, scope.CompanyTenantID)

	items := make([]*types.PresenceItem, 0, len(active))
	for _, m := range active {
		item := s.presence.SnapshotFor(m.TenantID, m.UserID, now)
		if item == nil {
			continue
		}
		item.UserName = names[m.UserID]
		item.DeptTenantID = m.TenantID
		item.DeptName = deptNames[m.TenantID]
		// 待确认批示计数由任务181 的指令服务回填（此处 0，不猜测）。
		item.PendingDirectiveCount = 0
		items = append(items, item)
		if item.Status != types.OfficeStatusIdle {
			snapshot.WorkingMembers++
		}
	}
	// 稳定排序：工作中优先，再按姓名，避免看板每次刷新都跳位。
	sort.SliceStable(items, func(i, j int) bool {
		if (items[i].Status == types.OfficeStatusIdle) != (items[j].Status == types.OfficeStatusIdle) {
			return items[i].Status != types.OfficeStatusIdle
		}
		return items[i].UserName < items[j].UserName
	})
	snapshot.Items = items
	snapshot.TotalMembers = len(items)

	// 公司视图附带部门下钻清单（含各部门计数）。
	if scope.Kind == "company" && scope.CompanyTenantID != 0 {
		snapshot.Departments = s.departmentRefs(ctx, scope.CompanyTenantID, items)
	}
	return snapshot, nil
}

// departmentNames 批量取部门名（根租户自身显示为公司名）。
func (s *OfficeCollaborationService) departmentNames(
	ctx context.Context, members []*types.TenantMember, companyTenantID uint64,
) map[uint64]string {
	out := make(map[uint64]string, 8)
	if s.tenants == nil {
		return out
	}
	for _, m := range members {
		if m == nil {
			continue
		}
		if _, ok := out[m.TenantID]; ok {
			continue
		}
		tenant, err := s.tenants.GetTenantByID(ctx, m.TenantID)
		if err != nil || tenant == nil {
			out[m.TenantID] = ""
			continue
		}
		out[m.TenantID] = tenant.Name
	}
	return out
}

// departmentRefs 构造公司视图的部门下钻清单。
func (s *OfficeCollaborationService) departmentRefs(
	ctx context.Context, companyTenantID uint64, items []*types.PresenceItem,
) []*types.OfficeDepartmentRef {
	if s.tenants == nil {
		return nil
	}
	children, err := s.tenants.ListChildTenants(ctx, companyTenantID)
	if err != nil {
		return nil
	}
	working := make(map[uint64]int, len(children))
	total := make(map[uint64]int, len(children))
	for _, item := range items {
		total[item.DeptTenantID]++
		if item.Status != types.OfficeStatusIdle {
			working[item.DeptTenantID]++
		}
	}
	out := make([]*types.OfficeDepartmentRef, 0, len(children))
	for _, child := range children {
		if child == nil {
			continue
		}
		out = append(out, &types.OfficeDepartmentRef{
			TenantID:     child.ID,
			Name:         child.Name,
			TotalMembers: total[child.ID],
			WorkingCount: working[child.ID],
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TenantID < out[j].TenantID })
	return out
}

// displayNames 批量取用户展示名（只用姓名，不带邮箱——跨部门视角也不泄露联系方式）。
func (s *OfficeCollaborationService) displayNames(
	ctx context.Context, members []*types.TenantMember,
) map[string]string {
	out := make(map[string]string, len(members))
	if s.users == nil {
		return out
	}
	ids := make([]string, 0, len(members))
	seen := make(map[string]struct{}, len(members))
	for _, m := range members {
		if m == nil || m.UserID == "" {
			continue
		}
		if _, ok := seen[m.UserID]; ok {
			continue
		}
		seen[m.UserID] = struct{}{}
		ids = append(ids, m.UserID)
	}
	if len(ids) == 0 {
		return out
	}
	rows, err := s.users.GetUsersByIDs(ctx, ids)
	if err != nil {
		return out
	}
	for _, u := range rows {
		if u == nil {
			continue
		}
		name := strings.TrimSpace(u.Username)
		if name == "" {
			// 没有用户名时用邮箱本地部分（仍然不含完整邮箱）。
			if at := strings.Index(u.Email, "@"); at > 0 {
				name = u.Email[:at]
			}
		}
		out[u.ID] = name
	}
	return out
}

// Timeline 组装 /timeline 响应（已按 scope 校验目标员工可见性）。
func (s *OfficeCollaborationService) Timeline(
	ctx context.Context, scope *OfficeScope, targetUserID string,
) (*types.OfficeMemberTimeline, error) {
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return nil, ErrOfficeInvalid
	}
	// 员工只能查自己。
	if scope.SelfOnly && targetUserID != scope.CallerUserID {
		s.denyAndAudit(ctx, types.CallerFromContext(ctx), 0, "employee_peek_colleague")
		return nil, ErrOfficeForbidden
	}

	// 定位目标员工的成员行：先在视图范围内找，找不到再按调用者租户找
	//（员工视图时 caller 可能没有成员行）。
	members, err := s.visibleMembers(ctx, scope)
	if err != nil {
		return nil, err
	}
	var target *types.TenantMember
	for _, m := range members {
		if m != nil && m.UserID == targetUserID && m.Status == types.TenantMemberStatusActive {
			target = m
			break
		}
	}
	if target == nil {
		// 部门管理员查他部门员工：这不是「不存在」而是「越权」。
		if !scope.SelfOnly {
			if _, lookErr := s.members.GetMembership(ctx, targetUserID, scope.CallerTenantID); lookErr == nil {
				s.denyAndAudit(ctx, types.CallerFromContext(ctx), 0, "cross_department_timeline")
			}
			s.denyAndAudit(ctx, types.CallerFromContext(ctx), 0, "target_not_in_scope")
		}
		return nil, ErrOfficeForbidden
	}

	now := time.Now()
	events, counters := s.presence.TimelineFor(target.TenantID, targetUserID, now)
	current := s.presence.SnapshotFor(target.TenantID, targetUserID, now)
	names := s.displayNames(ctx, []*types.TenantMember{target})
	deptNames := s.departmentNames(ctx, []*types.TenantMember{target}, scope.CompanyTenantID)
	out := &types.OfficeMemberTimeline{
		UserID:       targetUserID,
		UserName:     names[targetUserID],
		DeptTenantID: target.TenantID,
		DeptName:     deptNames[target.TenantID],
		Current:      current,
		Counters:     counters,
		Events:       events,
		GeneratedAt:  now.Format(time.RFC3339),
	}
	return out, nil
}
