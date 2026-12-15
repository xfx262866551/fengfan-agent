package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// OrgStructureService 公司-部门两级组织架构（阶段 1d，A49–A52）。
//
// 判定口径（design D2，不新增角色值，用「角色 + 租户类型」组合）：
//   - 公司管理者：tenant_members.role IN (owner, admin) 且所在租户 parent_id IS NULL
//   - 部门管理者：tenant_members.role IN (owner, admin) 且所在租户 parent_id 非空
//   - 部门成员：contributor / viewer 且所在租户 parent_id 非空
//
// 所有写操作都先过 enterprise.org_structure 开关（默认 false）与身份校验，
// 前端过滤不作为安全边界（design D4 同思路）。
type OrgStructureService interface {
	// IsOrgStructureEnabled reads the enterprise.org_structure switch.
	IsOrgStructureEnabled(ctx context.Context) bool

	// IsCompanyAdmin reports whether the user holds an owner/admin
	// membership in the company root tenant.
	IsCompanyAdmin(ctx context.Context, userID string) (bool, error)

	// IsDepartmentManager reports whether the user holds an owner/admin
	// membership in the given department (child) tenant.
	IsDepartmentManager(ctx context.Context, userID string, departmentID uint64) (bool, error)

	// EnsureCompanyRoot returns the single company root tenant, creating it
	// when missing. bootstrapUserID is granted owner membership only when
	// the root is newly created (or exists but has no members at all) —
	// the one-time bootstrap from design 3.3.
	EnsureCompanyRoot(ctx context.Context, bootstrapUserID string) (*types.Tenant, error)

	// CreateDepartment creates a department sub-tenant. Company admin only (A49③).
	CreateDepartment(ctx context.Context, caller types.Caller, name string) (*types.Tenant, error)

	// UpdateDepartment 任务184/A95：公司管理员修改部门显示名与 3D 空间配置。
	// 仍禁止物理删除；同公司活跃部门名称唯一，全部变更写审计并广播 org_changed。
	UpdateDepartment(ctx context.Context, caller types.Caller, departmentID uint64, req types.DepartmentOfficeUpdate) (*types.Tenant, error)

	// ListDepartments returns the company root and every department with
	// active member counts. Readable by any authenticated user so the
	// join-request page can list departments (A51②).
	ListDepartments(ctx context.Context) ([]*types.DepartmentSummary, error)

	// ListCompanyDepartmentKBs returns the metadata catalog of every
	// department-tier KB in active departments of the company: name, owning
	// department and document count only — no content (任务62/A55).
	// Readable by any authenticated user; content stays behind the gates.
	ListCompanyDepartmentKBs(ctx context.Context) ([]*types.DepartmentKBEntry, error)

	GetDepartmentSummary(ctx context.Context, departmentID uint64) (*types.DepartmentSummary, error)

	// GetDepartmentByID returns the department tenant or an error when the
	// id is not a department (child tenant).
	GetDepartmentByID(ctx context.Context, departmentID uint64) (*types.Tenant, error)

	// SetDepartmentStatus enables/disables a department. Company admin only.
	// Freezing semantics for KBs land in task 59 (A52⑤⑥ / A60).
	SetDepartmentStatus(ctx context.Context, caller types.Caller, departmentID uint64, status string) (*types.Tenant, error)

	// SetDepartmentManager grants the user an owner/admin membership in the
	// department. Company admin only (A50①). Effective immediately — roles
	// resolve from tenant_members per request (A50②). A user may be a member
	// of one department and a manager of another (A50③).
	SetDepartmentManager(ctx context.Context, caller types.Caller, departmentID uint64, userID string) (*types.DepartmentManagerInfo, error)

	// UnsetDepartmentManager demotes the user's admin/owner membership in
	// the department back to contributor (A50 revocation path). Full member
	// removal stays with the existing /tenants/:id/members endpoints.
	UnsetDepartmentManager(ctx context.Context, caller types.Caller, departmentID uint64, userID string) error

	// ListDepartmentManagers lists the department's owner/admin members.
	ListDepartmentManagers(ctx context.Context, caller types.Caller, departmentID uint64) ([]*types.DepartmentManagerInfo, error)

	// ListCompanyMembers lists every active employee of the company (root
	// tenant + departments) for the manager picker. Company admin only
	// (任务70/A61①：管理员必须能按姓名/邮箱选人，而不是手填 UUID).
	ListCompanyMembers(ctx context.Context, caller types.Caller) ([]*types.CompanyMemberInfo, error)

	// CreateJoinRequest submits a department join request. Only users
	// without any department membership may apply (一人一部门；A51②).
	CreateJoinRequest(ctx context.Context, caller types.Caller, departmentID uint64, reason string) (*types.DepartmentJoinRequest, error)

	// ListMyJoinRequests returns the caller's own join requests.
	ListMyJoinRequests(ctx context.Context, userID string) ([]*types.DepartmentJoinRequest, error)

	// ListPendingJoinRequests returns pending requests for every department
	// of the company. Company admin only (A51③).
	ListPendingJoinRequests(ctx context.Context, caller types.Caller) ([]*types.DepartmentJoinRequest, error)

	// ReviewJoinRequest approves or rejects a pending request. Approval adds
	// the user as a department member and provisions their personal KB in
	// the department tenant (A51④ / design D3).
	ReviewJoinRequest(ctx context.Context, caller types.Caller, requestID string, approve bool) (*types.DepartmentJoinRequest, error)

	// AddDepartmentMember onboards a real user account into an active company
	// department (or company HQ for CompanyAdmin), enforcing role boundaries,
	// single-department membership, personal-KB provisioning, and audit logging.
	AddDepartmentMember(ctx context.Context, caller types.Caller, departmentID uint64, req types.AddDepartmentMemberRequest) (*types.AddDepartmentMemberResult, error)
}

// KBBorrowService 阶段 1d 借调/分享/再分配（任务63/64，A56–A58）。
// 授权结果统一存 kb_access_grants（design D5），申请队列存 kb_borrow_requests；
// 读门（ShareReadable / buildSearchTargets）按授权放行，内容仍走分层门。
type KBBorrowService interface {
	// CreateBorrowRequest submits a batch borrow request for department-tier
	// KBs（A56①②：天数 1~永久、理由可选、一次多库）。
	CreateBorrowRequest(ctx context.Context, caller types.Caller, kbIDs []string, days *int, reason string) ([]*types.KBBorrowRequest, error)

	// ListPendingBorrowRequests returns the caller's departments' pending queue（A56③）。
	ListPendingBorrowRequests(ctx context.Context, caller types.Caller) ([]*types.KBBorrowRequest, error)

	// ListMyBorrowRequests returns the caller's own borrow requests.
	ListMyBorrowRequests(ctx context.Context, userID string) ([]*types.KBBorrowRequestView, error)

	// ReviewBorrowRequest approves/rejects one request row. Approval writes a
	// kb_access_grants row with target=self or target=department（A56④；
	// 只有部门管理者能选 department，A56⑤⑥）。comment 是审批意见
	// （任务39/A34：拒绝理由/批准说明，可空）。
	ReviewBorrowRequest(ctx context.Context, caller types.Caller, requestID string, approve bool, target string, days *int, comment string) (*types.KBBorrowRequest, error)

	// AssignDepartmentGrant distributes a borrow-to-department grant to
	// department members（A57①：全部/部分指定）。
	AssignDepartmentGrant(ctx context.Context, caller types.Caller, grantID string, userIDs []string) ([]*types.KBBorrowGrant, error)

	// ListMyGrants returns the caller's active grants（借调剩 X 天/分享自 XX 角标）。
	// 触发被动到期结算与到期通知（A56⑦/A58⑦）。
	ListMyGrants(ctx context.Context, userID string) ([]*types.KBGrantView, error)

	// ListGrantedByMe returns grants the caller handed out（库主/管理者取消入口）。
	ListGrantedByMe(ctx context.Context, userID string) ([]*types.KBGrantView, error)

	// ListDepartmentBorrowGrants returns active borrow-to-department grants for
	// every active child department where the caller is a department manager（A57① 再分配列表真源）。
	ListDepartmentBorrowGrants(ctx context.Context, caller types.Caller) ([]*types.KBGrantView, error)

	// RevokeGrant cancels an active grant immediately（A56⑧/A58④）；
	// 授权方或公司管理者可取消；department grant 级联撤销其 assign 子授权。
	RevokeGrant(ctx context.Context, caller types.Caller, grantID string) error

	// SharePersonalKB shares the caller's personal KB with a colleague
	// （A58②⑥：1 天~永久；被分享人不能再转授，A58⑤）。
	SharePersonalKB(ctx context.Context, caller types.Caller, kbID, targetUserID string, days *int) (*types.KBBorrowGrant, error)
}

// OrgLifecycleService 公司级人员离职冻结与跨部门调岗事务接口（任务157/A83）。
// 仅公司根租户 owner/admin 可调用，部门管理员与普通员工一律 403。
type OrgLifecycleService interface {
	OffboardMember(ctx context.Context, caller types.Caller, targetUserID string, req *types.OffboardMemberRequest) (*types.OffboardMemberResult, error)
	TransferDepartment(ctx context.Context, caller types.Caller, targetUserID string, req *types.TransferDepartmentRequest) (*types.TransferDepartmentResult, error)
}
