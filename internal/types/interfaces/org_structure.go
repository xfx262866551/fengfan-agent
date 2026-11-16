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

	// ListDepartments returns the company root and every department with
	// active member counts. Readable by any authenticated user so the
	// join-request page can list departments (A51②).
	ListDepartments(ctx context.Context) ([]*types.DepartmentSummary, error)

	// ListCompanyDepartmentKBs returns the metadata catalog of every
	// department-tier KB in active departments of the company: name, owning
	// department and document count only — no content (任务62/A55).
	// Readable by any authenticated user; content stays behind the gates.
	ListCompanyDepartmentKBs(ctx context.Context) ([]*types.DepartmentKBEntry, error)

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
}
