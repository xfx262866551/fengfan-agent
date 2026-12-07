package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"golang.org/x/sync/singleflight"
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
	// Kind 是 company / department / department_peer / unassigned / self。
	//
	// 任务190/A101（R1.2）：新增两档——
	//   - `department_peer`：普通员工，可见范围升级为「本部门同僚 +
	//     本部门共享 AI 工位」的白名单态势（决策 1 方案 A）；
	//   - `unassigned`：无部门 / 部门停用的用户，返回空组织数据的隔离态
	//     （决策 2 方案 A），不泄露任何部门或同事。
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
	//
	// 任务190 起：`department_peer` 也置 true——它表达的是「**不能**查他人
	// 推进时间轴 / 不能对真人发令」这条权限边界，而**不再**意味着"只能看到
	// 自己一个工位"。可见成员由 `PeerVisible` 单独控制，两者刻意分离：
	// 若继续用 SelfOnly 同时表达"可见范围"和"能不能查别人"，任何一处
	// 想放宽都会连带放宽权限边界。
	SelfOnly bool
	// PeerVisible 表示这是「本部门同僚可见」的员工视图（任务190/A101）。
	// 为 true 时：可见成员 = 本部门全部 active 成员 + 本部门共享 AI 工位；
	// 但查他人时间轴、对真人下发指令仍按 SelfOnly 的权限边界拒绝。
	PeerVisible bool
	// Unassigned 表示调用者没有有效部门归属（无部门 / 部门停用）。
	// 为 true 时返回空组织数据，不查也不返回任何部门成员。
	Unassigned bool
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

// OfficePendingDirectiveCounter 统计某用户的未完结指令数（任务181 联动）。
//
// 窄接口：态势只需要一个数字，不需要指令的任何内容。
type OfficePendingDirectiveCounter interface {
	CountPendingForUser(ctx context.Context, userID string) (int, error)
}

const officePresenceSnapshotCoalesceTTL = 250 * time.Millisecond

type cachedPresenceBase struct {
	snapshot     *types.OfficePresenceSnapshot
	avatars      map[string]string
	orgVersion   uint64
	stateVersion uint64
	builtAt      time.Time
	expiresAt    time.Time
}

// OfficeCollaborationService 组装实时态势快照与时间轴。
type OfficeCollaborationService struct {
	presence *TeamPresenceAggregator
	members  OfficeMemberReader
	users    OfficeUserReader
	tenants  OfficeTenantReader
	audit    OfficeAuditSink
	// pending 是任务180↔181 联动：待确认批示计数（nil = 未接线，恒为 0）。
	pending OfficePendingDirectiveCounter
	// aiSeats 是任务184/A95：部门共享智能体/自动化工位投影（nil = 未接线）。
	aiSeats OfficeAISeatReader
	// aiRuns 是任务187/A98：AI 工位只读脱敏运行摘要（nil = 未接线，摘要为空）。
	aiRuns OfficeAIRunSummaryReader

	// 任务215/A121：同范围 SSE 350ms 刷新合并（singleflight + 250ms 底座缓存 + 调用者独立 AvatarVariant 克隆）。
	snapMu    sync.RWMutex
	snapCache map[string]*cachedPresenceBase
	snapSF    singleflight.Group
}

// WithOfficeAIRunSummaryReader 装配 AI 工位运行摘要数据面（任务187/A98）。
func (s *OfficeCollaborationService) WithOfficeAIRunSummaryReader(reader OfficeAIRunSummaryReader) {
	if s == nil {
		return
	}
	s.aiRuns = reader
}

// WithOfficePendingDirectiveCounter 装配待批示计数（任务181 联动）。
func (s *OfficeCollaborationService) WithOfficePendingDirectiveCounter(
	c OfficePendingDirectiveCounter,
) {
	if s == nil {
		return
	}
	s.pending = c
}

// WithOfficeAISeatReader 装配 AI 数字员工工位读取面（任务184/A95）。
func (s *OfficeCollaborationService) WithOfficeAISeatReader(reader OfficeAISeatReader) {
	if s == nil {
		return
	}
	s.aiSeats = reader
}

// pendingDirectiveCount 读某用户的未完结指令数（nil 安全）。
func (s *OfficeCollaborationService) pendingDirectiveCount(ctx context.Context, userID string) int {
	if s == nil || s.pending == nil || userID == "" {
		return 0
	}
	n, err := s.pending.CountPendingForUser(ctx, userID)
	if err != nil {
		return 0
	}
	return n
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

// SetFocusMode 更新调用者本人的专注勿扰状态并广播态势事件（任务224/P1-12）。
func (s *OfficeCollaborationService) SetFocusMode(
	ctx context.Context, pathTenantID uint64, focus bool,
) (bool, error) {
	if s == nil || s.presence == nil {
		return false, werrors.NewServiceUnavailableError("office collaboration service is not configured")
	}
	caller := types.CallerFromContext(ctx)
	userID := strings.TrimSpace(caller.UserID)
	if userID == "" {
		if uid, ok := types.UserIDFromContext(ctx); ok && !types.IsSyntheticUserID(uid) {
			userID = strings.TrimSpace(uid)
		} else if u, ok := ctx.Value(types.UserContextKey).(*types.User); ok && u != nil {
			userID = strings.TrimSpace(u.ID)
		}
	}
	if userID == "" {
		return false, werrors.NewUnauthorizedError("missing caller identity")
	}
	if pathTenantID != 0 {
		if _, err := s.ResolveScope(ctx, pathTenantID, 0); err != nil {
			return false, err
		}
	}
	s.presence.SetFocusMode(caller.TenantID, userID, focus)
	return focus, nil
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
			// 任务186/187 复核返工 P1-2：允许下钻「总部专区」= 根租户自身。
			// 根租户的 ParentID 为 nil，旧实现直接判 403，导致 L1 总览点击
			// 「总部专区」房间整页报错并断流（:18081 实测）。
			// 下钻根租户的意义是「只看总部自有成员 + 总部 zone」，因此不是
			// 退回全公司视图（那样会混入所有子部门）。非公司管理员传 rootID
			// 仍会被下面的员工/部门分支拒绝。
			if requestedDept == root.ID {
				if !isOfficeTenantActive(root.Status) {
					s.denyAndAudit(ctx, caller, requestedDept, "drilldown_disabled_department")
					return nil, ErrOfficeForbidden
				}
				scope.Kind = "department"
				scope.DeptTenantID = requestedDept
				return scope, nil
			}
			// 下钻目标必须是本公司的部门（否则等于跨公司）。
			dept, deptErr := s.tenants.GetTenantByID(ctx, requestedDept)
			if deptErr != nil || dept == nil || dept.ParentID == nil || *dept.ParentID != root.ID {
				s.denyAndAudit(ctx, caller, requestedDept, "invalid_department_drilldown")
				return nil, ErrOfficeForbidden
			}
			// 任务180/A91 返工 P1-4：停用部门不在任何态势视图里可见，
			// 下钻它按越权处理（而不是返回一个空列表让人以为「这个部门没人」）。
			if !isOfficeTenantActive(dept.Status) {
				s.denyAndAudit(ctx, caller, requestedDept, "drilldown_disabled_department")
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
		// 任务180/A91 返工 P1-4：本部门已停用时不给态势视图。
		if s.tenants != nil {
			if own, ownErr := s.tenants.GetTenantByID(ctx, caller.TenantID); ownErr == nil &&
				own != nil && !isOfficeTenantActive(own.Status) {
				s.denyAndAudit(ctx, caller, caller.TenantID, "own_department_disabled")
				return nil, ErrOfficeForbidden
			}
		}
		scope.Kind = "department"
		scope.DeptTenantID = caller.TenantID
		return scope, nil
	}

	// 普通员工：本部门同僚 + 本部门共享 AI 工位的白名单态势（任务190/A101）。
	// 带 dept 参数指向别部门仍是越权。
	if requestedDept != 0 && requestedDept != caller.TenantID {
		s.denyAndAudit(ctx, caller, requestedDept, "employee_cross_department")
		return nil, ErrOfficeForbidden
	}

	// 「无有效部门归属」判定（决策 2 方案 A）：调用者所在租户不存在，
	// 或该租户已被停用 → 隔离态，返回空组织数据。
	//
	// 注意判定顺序：必须在**后面**的 department_peer 之前，否则一个部门
	// 刚被停用的员工会走同僚分支，看到本部门（已冻结）的成员名单。
	if s.unassignedCaller(ctx, caller) {
		scope.Kind = "unassigned"
		scope.Unassigned = true
		scope.SelfOnly = true
		return scope, nil
	}

	scope.Kind = "department_peer"
	scope.DeptTenantID = caller.TenantID
	// 权限边界：仍然不能查他人时间轴、不能对真人发令。
	scope.SelfOnly = true
	// 可见范围：本部门同僚 + 本部门共享 AI 工位（与上面那条权限边界分开）。
	scope.PeerVisible = true
	return scope, nil
}

// unassignedCaller 判断调用者是否没有有效部门归属。
//
// 两种情形都算：所在租户查不到（无部门 / 已被删除），或租户已停用
// （部门冻结）。两者都返回空组织数据，不泄露任何部门或同事。
// tenants 未装配时按"有归属"处理（旧装配/单测兼容，不改变既有行为）。
func (s *OfficeCollaborationService) unassignedCaller(
	ctx context.Context, caller types.Caller,
) bool {
	if s.tenants == nil {
		return false
	}
	own, err := s.tenants.GetTenantByID(ctx, caller.TenantID)
	if err != nil || own == nil {
		return true
	}
	return !isOfficeTenantActive(own.Status)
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
// 顺序即优先级（任务190/A101 新增前两档）：
//  1. `Unassigned`：无有效部门 → **空列表**（隔离态，不查任何部门成员）；
//  2. `PeerVisible`：员工看本部门全部 active 成员（同僚白名单态势）；
//  3. `SelfOnly`：仅本人；
//  4. 指定部门：该部门成员；
//  5. 公司视图：根租户 + 全部子部门成员。
func (s *OfficeCollaborationService) visibleMembers(
	ctx context.Context, scope *OfficeScope,
) ([]*types.TenantMember, error) {
	if s.members == nil {
		return nil, werrors.NewServiceUnavailableError("tenant member service is not configured")
	}
	switch {
	case scope.Unassigned:
		// 隔离态：一条成员都不返回。调用方（handler）据此渲染「临时接待工位」。
		return nil, nil
	case scope.PeerVisible:
		// 员工的本部门同僚视图：与部门管理员看到的是同一批成员行，
		// 但后续的时间轴/发令权限仍按 SelfOnly 拒绝（两条边界刻意分开）。
		rows, err := s.members.ListByTenant(ctx, scope.CallerTenantID)
		if err != nil {
			return nil, err
		}
		out := make([]*types.TenantMember, 0, len(rows))
		for _, row := range rows {
			if row == nil || row.Status != types.TenantMemberStatusActive {
				continue
			}
			out = append(out, row)
		}
		return out, nil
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
			// 任务180/A91 返工 P1-4：停用部门的成员不进公司态势。
			// 停用的部门在组织上是「不存在」的，它的员工不该出现在 3D 办公室。
			if !isOfficeTenantActive(child.Status) {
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

// FindVisibleHumanMember verifies whether `targetUserID` is an active human colleague inside `scope` (Task 220 / A126).
func (s *OfficeCollaborationService) FindVisibleHumanMember(
	ctx context.Context, scope *OfficeScope, targetUserID string,
) (*types.TenantMember, error) {
	if s == nil || scope == nil || scope.Unassigned || strings.TrimSpace(targetUserID) == "" {
		return nil, ErrOfficeForbidden
	}
	members, err := s.visibleMembers(ctx, scope)
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		if m != nil && m.Status == types.TenantMemberStatusActive && m.UserID == targetUserID {
			return m, nil
		}
	}
	return nil, ErrOfficeForbidden
}

func presenceScopeCacheKey(scope *OfficeScope) (string, bool) {
	if scope == nil || scope.Unassigned {
		return "", false
	}
	// Pure SelfOnly (non-PeerVisible) scopes only fetch 1 member row; only multi-member scopes benefit from coalescing.
	if scope.SelfOnly && !scope.PeerVisible {
		return "", false
	}
	return fmt.Sprintf(
		"%s:%d:%d:%d:%t:%t",
		scope.Kind, scope.CompanyTenantID, scope.DeptTenantID, scope.CallerTenantID, scope.SelfOnly, scope.PeerVisible,
	), true
}

func personalizePresenceSnapshot(
	base *types.OfficePresenceSnapshot,
	avatars map[string]string,
	callerUserID string,
) *types.OfficePresenceSnapshot {
	if base == nil {
		return nil
	}
	cp := *base
	if len(base.Items) > 0 {
		items := make([]*types.PresenceItem, len(base.Items))
		for i, src := range base.Items {
			if src == nil {
				continue
			}
			row := *src
			if row.SeatKind == types.OfficeSeatKindHuman {
				if callerUserID != "" && row.UserID == callerUserID {
					row.AvatarVariant = avatars[callerUserID]
				} else {
					row.AvatarVariant = ""
				}
			}
			items[i] = &row
		}
		cp.Items = items
	}
	return &cp
}

// Presence 组装 /presence 响应（已按 scope 裁剪，多连接共享 250ms 底座快照并按调用者隔离个人手办模板）。
func (s *OfficeCollaborationService) Presence(
	ctx context.Context, scope *OfficeScope,
) (*types.OfficePresenceSnapshot, error) {
	callerUserID := types.CallerFromContext(ctx).UserID
	if callerUserID == "" && scope != nil {
		callerUserID = scope.CallerUserID
	}

	cacheKey, coalesce := presenceScopeCacheKey(scope)
	if !coalesce {
		base, avatars, err := s.computePresenceBase(ctx, scope)
		if err != nil {
			return nil, err
		}
		return personalizePresenceSnapshot(base, avatars, callerUserID), nil
	}

	now := s.presence.Now()
	curOrgVer := s.presence.OrgVersion()
	curStateVer := s.presence.StateVersion()

	s.snapMu.RLock()
	if s.snapCache != nil {
		if entry, ok := s.snapCache[cacheKey]; ok && entry != nil &&
			entry.orgVersion == curOrgVer && entry.stateVersion == curStateVer &&
			!now.Before(entry.builtAt) && now.Before(entry.expiresAt) {
			s.snapMu.RUnlock()
			return personalizePresenceSnapshot(entry.snapshot, entry.avatars, callerUserID), nil
		}
	}
	s.snapMu.RUnlock()

	val, err, _ := s.snapSF.Do(cacheKey, func() (any, error) {
		// Re-check inside singleflight
		nowInner := s.presence.Now()
		verInner := s.presence.OrgVersion()
		stateInner := s.presence.StateVersion()
		s.snapMu.RLock()
		if s.snapCache != nil {
			if entry, ok := s.snapCache[cacheKey]; ok && entry != nil &&
				entry.orgVersion == verInner && entry.stateVersion == stateInner &&
				!nowInner.Before(entry.builtAt) && nowInner.Before(entry.expiresAt) {
				s.snapMu.RUnlock()
				return entry, nil
			}
		}
		s.snapMu.RUnlock()

		// Detach cancellation so one disconnecting SSE client cannot abort a shared snapshot build.
		bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		sharedScope := *scope
		sharedScope.CallerUserID = ""

		base, avatars, computeErr := s.computePresenceBase(bgCtx, &sharedScope)
		if computeErr != nil {
			return nil, computeErr
		}
		builtNow := s.presence.Now()
		entry := &cachedPresenceBase{
			snapshot:     base,
			avatars:      avatars,
			orgVersion:   s.presence.OrgVersion(),
			stateVersion: stateInner,
			builtAt:      builtNow,
			expiresAt:    builtNow.Add(officePresenceSnapshotCoalesceTTL),
		}
		s.snapMu.Lock()
		if s.snapCache == nil {
			s.snapCache = make(map[string]*cachedPresenceBase)
		}
		if len(s.snapCache) > 256 {
			for k, v := range s.snapCache {
				if v == nil || !nowInner.Before(v.expiresAt) {
					delete(s.snapCache, k)
				}
			}
		}
		s.snapCache[cacheKey] = entry
		s.snapMu.Unlock()
		return entry, nil
	})
	if err != nil {
		return nil, err
	}
	entry := val.(*cachedPresenceBase)
	return personalizePresenceSnapshot(entry.snapshot, entry.avatars, callerUserID), nil
}

func (s *OfficeCollaborationService) computePresenceBase(
	ctx context.Context, scope *OfficeScope,
) (*types.OfficePresenceSnapshot, map[string]string, error) {
	now := s.presence.Now()
	members, err := s.visibleMembers(ctx, scope)
	if err != nil {
		return nil, nil, err
	}
	snapshot := &types.OfficePresenceSnapshot{
		CompanyTenantID: scope.CompanyTenantID,
		ScopeTenantID:   scope.DeptTenantID,
		Scope:           scope.Kind,
		GeneratedAt:     now.Format(time.RFC3339),
		EventSeq:        s.presence.StateVersion(),
		OrgVersion:      s.presence.OrgVersion(),
		CompanyBrand:    s.companyBrand(ctx, scope.CompanyTenantID, scope.CallerTenantID),
		Items:           make([]*types.PresenceItem, 0, len(members)),
		Zones:           make([]*types.OfficeZoneRef, 0),
	}
	if snapshot.ScopeTenantID == 0 {
		snapshot.ScopeTenantID = scope.CompanyTenantID
	}

	active := make([]*types.TenantMember, 0, len(members))
	seen := make(map[string]struct{}, len(members))
	userIDs := make([]string, 0, len(members))
	for _, m := range members {
		if m == nil || m.UserID == "" || m.Status != types.TenantMemberStatusActive {
			continue
		}
		if _, ok := seen[m.UserID]; ok {
			continue
		}
		seen[m.UserID] = struct{}{}
		active = append(active, m)
		userIDs = append(userIDs, m.UserID)
	}

	userRows := s.userRows(ctx, userIDs)
	alive := active[:0]
	avatars := make(map[string]string, len(active))
	for _, m := range active {
		u := userRows[m.UserID]
		if u != nil && !u.IsActive {
			continue
		}
		if u != nil && u.AvatarVariant != "" {
			avatars[m.UserID] = u.AvatarVariant
		}
		alive = append(alive, m)
	}
	active = alive

	names := displayNamesFromUserRows(active, userRows)
	deptNames := s.departmentNames(ctx, active, scope.CompanyTenantID)
	aiSeats := s.visibleAISeats(ctx, scope)

	for _, m := range active {
		item := s.presence.SnapshotFor(m.TenantID, m.UserID, now)
		if item == nil {
			continue
		}
		item.UserName = names[m.UserID]
		item.DeptTenantID = m.TenantID
		item.DeptName = deptNames[m.TenantID]
		item.JobTitle = m.JobTitle
		item.JobCategory = m.JobCategory
		if item.JobCategory == "" {
			item.JobCategory = types.JobCategoryGeneral
		}
		item.SeatIndex = m.SeatIndex
		item.SeatKind = types.OfficeSeatKindHuman
		item.AvatarVariant = ""
		item.PendingDirectiveCount = s.pendingDirectiveCount(ctx, m.UserID)
		snapshot.Items = append(snapshot.Items, item)
	}
	for _, seat := range aiSeats {
		progressPct := 0
		if seat.Status != types.OfficeStatusIdle {
			progressPct = seat.ProgressPct
			if progressPct <= 0 && seat.Status != types.OfficeStatusError {
				progressPct = 30
			}
			if progressPct > 100 {
				progressPct = 100
			}
		}
		summary := ""
		if seat.LatestOutputSummary != "" {
			summary = SanitizeAIOutputSummary(ctx, nil, seat.LatestOutputSummary)
		} else if seat.Status != types.OfficeStatusIdle && seat.Status != types.OfficeStatusError && seat.TopicLabel != "" {
			summary = SanitizeAIOutputSummary(ctx, nil, seat.TopicLabel)
		}
		item := &types.PresenceItem{
			UserID:   "ai:" + string(seat.SeatKind) + ":" + seat.EntityID,
			UserName: seat.Name, DeptTenantID: seat.TenantID,
			DeptName: deptNames[seat.TenantID], Status: seat.Status,
			ScreenBadge: seat.ScreenBadge, TopicLabel: seat.TopicLabel,
			SeatIndex: seat.SeatIndex, SeatKind: seat.SeatKind, AIEntityID: seat.EntityID,
			JobTitle: "AI 数字员工", JobCategory: types.JobCategoryGeneral,
			OnlineState:         types.OfficeOnlineIdle,
			Since:               now.Format(time.RFC3339),
			UpdatedAt:           now.Format(time.RFC3339),
			ProgressPct:         progressPct,
			LatestOutputSummary: summary,
		}
		if item.Status != types.OfficeStatusIdle {
			item.OnlineState = types.OfficeOnlineWorking
		}
		if item.DeptName == "" {
			item.DeptName = s.tenantName(ctx, seat.TenantID)
		}
		snapshot.Items = append(snapshot.Items, item)
	}

	for _, item := range snapshot.Items {
		if item.Status != types.OfficeStatusIdle {
			snapshot.WorkingMembers++
		}
	}
	// 稳定排序：人类工位在前，其余按部门、稳定工位号、姓名。
	sort.SliceStable(snapshot.Items, func(i, j int) bool {
		left, right := snapshot.Items[i], snapshot.Items[j]
		if (left.SeatKind == types.OfficeSeatKindHuman) != (right.SeatKind == types.OfficeSeatKindHuman) {
			return left.SeatKind == types.OfficeSeatKindHuman
		}
		if left.DeptTenantID != right.DeptTenantID {
			return left.DeptTenantID < right.DeptTenantID
		}
		if left.SeatIndex != right.SeatIndex {
			return left.SeatIndex < right.SeatIndex
		}
		return left.UserName < right.UserName
	})
	snapshot.TotalMembers = len(snapshot.Items)
	snapshot.Zones = s.officeZones(ctx, scope, snapshot.Items)

	if scope.Kind == "company" && scope.CompanyTenantID != 0 {
		snapshot.Departments = s.departmentRefs(ctx, scope.CompanyTenantID, snapshot.Items)
	}
	return snapshot, avatars, nil
}

// visibleAISeats 返回当前作用域内显式启用的 AI 工位（任务184/A95）。
func (s *OfficeCollaborationService) visibleAISeats(
	ctx context.Context, scope *OfficeScope,
) []*OfficeAISeatProjection {
	if s.aiSeats == nil || s.tenants == nil {
		return nil
	}
	tenantIDs := make([]uint64, 0, 8)
	switch {
	case scope.Unassigned:
		// 隔离态：没有任何组织数据可看。
		return nil
	case scope.PeerVisible:
		// 任务190/A101（决策 1 方案 A）：员工可见**本部门共享** AI 工位，
		// 但只输出白名单态势（姓名/岗位/粗粒度工作态），零 prompt/answer/个人库名。
		tenantIDs = append(tenantIDs, scope.CallerTenantID)
	case scope.SelfOnly:
		// 普通员工仅本人，不展示部门 AI 工位。
		return nil
	case scope.DeptTenantID != 0:
		tenantIDs = append(tenantIDs, scope.DeptTenantID)
	default:
		tenantIDs = append(tenantIDs, scope.CompanyTenantID)
		children, err := s.tenants.ListChildTenants(ctx, scope.CompanyTenantID)
		if err == nil {
			for _, child := range children {
				if child != nil && isOfficeTenantActive(child.Status) {
					tenantIDs = append(tenantIDs, child.ID)
				}
			}
		}
	}
	seats, err := s.aiSeats.ListOfficeAISeats(ctx, tenantIDs)
	if err != nil {
		return nil
	}
	return seats
}

// companyBrand 读取根租户公司品牌白名单；未配置时返回公司名与安全默认主题。
func (s *OfficeCollaborationService) companyBrand(
	ctx context.Context, companyTenantID, requestTenantID uint64,
) *types.OfficeCompanyBrand {
	if s.tenants == nil || companyTenantID == 0 {
		return nil
	}
	root, err := s.tenants.GetTenantByID(ctx, companyTenantID)
	if err != nil || root == nil {
		return nil
	}
	brand := &types.OfficeCompanyBrand{Name: root.Name, ThemePreset: "modern_blue"}
	if root.OfficeConfig != nil {
		if handle, ok := types.ParseResourcePath(root.OfficeConfig.BrandLogoFile); ok {
			logoRequestTenantID := requestTenantID
			if logoRequestTenantID == 0 {
				logoRequestTenantID = companyTenantID
			}
			brand.LogoURL = officeBrandLogoURL(logoRequestTenantID, handle)
		} else {
			brand.LogoURL = root.OfficeConfig.BrandLogoURL
		}
		brand.Slogan = root.OfficeConfig.BrandSlogan
		brand.AccentColor = root.OfficeConfig.AccentColor
		if root.OfficeConfig.ThemePreset != "" {
			brand.ThemePreset = root.OfficeConfig.ThemePreset
		}
	}
	return brand
}

// officeZones 构造当前作用域的分区清单，包含 0 人空部门与总部专区。
func (s *OfficeCollaborationService) officeZones(
	ctx context.Context, scope *OfficeScope, items []*types.PresenceItem,
) []*types.OfficeZoneRef {
	if s.tenants == nil {
		return nil
	}
	tenants := make([]*types.Tenant, 0, 8)
	if scope.SelfOnly || scope.DeptTenantID != 0 {
		tenantID := scope.CallerTenantID
		if scope.DeptTenantID != 0 {
			tenantID = scope.DeptTenantID
		}
		if tenant, err := s.tenants.GetTenantByID(ctx, tenantID); err == nil && tenant != nil {
			tenants = append(tenants, tenant)
		}
	} else {
		root, err := s.tenants.GetTenantByID(ctx, scope.CompanyTenantID)
		if err != nil || root == nil {
			return nil
		}
		tenants = append(tenants, root)
		children, childErr := s.tenants.ListChildTenants(ctx, scope.CompanyTenantID)
		if childErr == nil {
			for _, child := range children {
				if child != nil && isOfficeTenantActive(child.Status) {
					tenants = append(tenants, child)
				}
			}
		}
	}

	total := make(map[uint64]int)
	working := make(map[uint64]int)
	aiCount := make(map[uint64]int)
	for _, item := range items {
		if item == nil {
			continue
		}
		total[item.DeptTenantID]++
		if item.Status != types.OfficeStatusIdle {
			working[item.DeptTenantID]++
		}
		if item.SeatKind != types.OfficeSeatKindHuman {
			aiCount[item.DeptTenantID]++
		}
	}
	out := make([]*types.OfficeZoneRef, 0, len(tenants))
	for _, tenant := range tenants {
		if tenant == nil || !isOfficeTenantActive(tenant.Status) {
			continue
		}
		zone := &types.OfficeZoneRef{
			TenantID: tenant.ID, Name: tenant.Name, IsHQ: tenant.ParentID == nil,
			FloorNo: 1, SortOrder: int(tenant.ID), ZoneStyle: "modern_glass",
			TotalMembers: total[tenant.ID], WorkingMembers: working[tenant.ID], AISeatCount: aiCount[tenant.ID],
		}
		if tenant.OfficeConfig != nil {
			if tenant.OfficeConfig.FloorNo > 0 {
				zone.FloorNo = tenant.OfficeConfig.FloorNo
			}
			if !zone.IsHQ {
				zone.SortOrder = tenant.OfficeConfig.SortOrder
			}
			if tenant.OfficeConfig.ZoneColor != "" {
				zone.ZoneColor = tenant.OfficeConfig.ZoneColor
			}
			if tenant.OfficeConfig.ZoneStyle != "" {
				zone.ZoneStyle = tenant.OfficeConfig.ZoneStyle
			}
			if tenant.OfficeConfig.Capacity > 0 {
				zone.Capacity = tenant.OfficeConfig.Capacity
			}
			zone.Description = strings.TrimSpace(tenant.OfficeConfig.Description)
		}
		out = append(out, zone)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].FloorNo != out[j].FloorNo {
			return out[i].FloorNo < out[j].FloorNo
		}
		if out[i].IsHQ != out[j].IsHQ {
			return out[i].IsHQ
		}
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		return out[i].TenantID < out[j].TenantID
	})
	return out
}

func isOfficeTenantActive(status string) bool {
	return !strings.EqualFold(status, types.DepartmentStatusDisabled) && !strings.EqualFold(status, "inactive")
}

func (s *OfficeCollaborationService) tenantName(ctx context.Context, tenantID uint64) string {
	if s.tenants == nil {
		return ""
	}
	tenant, err := s.tenants.GetTenantByID(ctx, tenantID)
	if err != nil || tenant == nil {
		return ""
	}
	return tenant.Name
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
		// 停用部门不出现在下钻清单里（与 visibleMembers 口径一致）。
		if strings.EqualFold(child.Status, "disabled") {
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

// userRows 批量取用户行（判活/取名的共用入口，nil 安全）。
func (s *OfficeCollaborationService) userRows(
	ctx context.Context, userIDs []string,
) map[string]*types.User {
	if s.users == nil || len(userIDs) == 0 {
		return nil
	}
	rows, err := s.users.GetUsersByIDs(ctx, userIDs)
	if err != nil {
		return nil
	}
	return rows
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
	return displayNamesFromUserRows(members, rows)
}

func displayNamesFromUserRows(
	members []*types.TenantMember, rows map[string]*types.User,
) map[string]string {
	out := make(map[string]string, len(members))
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
		// 任务180/A91 返工 P2：只写**一条**审计。原实现在「目标在调用者租户有
		// 成员行」时会先写 cross_department_timeline，再无条件写
		// target_not_in_scope——同一请求两条相同性质的拒绝，污染审计台账。
		caller := types.CallerFromContext(ctx)
		reason := "target_not_in_scope"
		if !scope.SelfOnly {
			if _, lookErr := s.members.GetMembership(ctx, targetUserID, scope.CallerTenantID); lookErr == nil {
				reason = "cross_department_timeline"
			}
		}
		s.denyAndAudit(ctx, caller, 0, reason)
		return nil, ErrOfficeForbidden
	}

	now := time.Now()
	events, counters := s.presence.TimelineFor(target.TenantID, targetUserID, now)
	names := s.displayNames(ctx, []*types.TenantMember{target})
	deptNames := s.departmentNames(ctx, []*types.TenantMember{target}, scope.CompanyTenantID)
	current := s.presence.SnapshotFor(target.TenantID, targetUserID, now)
	if current != nil {
		current.UserName = names[targetUserID]
		current.DeptTenantID = target.TenantID
		current.DeptName = deptNames[target.TenantID]
		current.JobTitle = target.JobTitle
		current.JobCategory = target.JobCategory
		if current.JobCategory == "" {
			current.JobCategory = types.JobCategoryGeneral
		}
		current.SeatIndex = target.SeatIndex
		current.SeatKind = types.OfficeSeatKindHuman
		current.PendingDirectiveCount = s.pendingDirectiveCount(ctx, targetUserID)
	}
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
