package types

import (
	"time"
)

// 阶段 1d（组织架构与知识库授权）的类型集合。
// 出处：docs/enterprise/specs/阶段1d-组织架构与知识库授权
// 公司 = 根租户（tenants.parent_id IS NULL），部门 = 子租户（design D1）。

// 组织架构开关的注册键与 ENV 回退名。单一来源：system_setting.go 的 registry、
// 服务层 OrgStructureEnabled 与认证中间件共用，避免多处硬编码漂移。
const (
	OrgStructureSettingKey = "enterprise.org_structure"
	OrgStructureEnvName    = "ENTERPRISE_ORG_STRUCTURE"

	// 阶段 11a（任务204/A110）：IM 机器人渠道零信任身份门禁开关（生产默认开启）。
	IMZeroTrustSettingKey = "enterprise.im_zero_trust"
	IMZeroTrustEnvName    = "ENTERPRISE_IM_ZERO_TRUST"
)

// DepartmentStatus 取值。部门只有启用/停用两态：不可删除、不可改名（A49③）。
const (
	DepartmentStatusActive   = "active"
	DepartmentStatusDisabled = "disabled"
)

// DepartmentJoinRequestStatus 加入申请状态（迁移 000154 CHECK 约束同源）。
// 与共享空间 organization.go 的 JoinRequestStatus* 是两套东西，互不影响。
const (
	DepartmentJoinStatusPending  = "pending"
	DepartmentJoinStatusApproved = "approved"
	DepartmentJoinStatusRejected = "rejected"
)

// DepartmentSummary 部门列表视图。MemberCount 是该部门租户内 active 成员数。
type DepartmentSummary struct {
	ID           uint64              `json:"id" extensions:"x-agent"`
	Name         string              `json:"name" extensions:"x-agent"`
	ParentID     *uint64             `json:"parent_id,omitempty" extensions:"x-agent"`
	IsHQ         bool                `json:"is_hq,omitempty"`
	Status       string              `json:"status" extensions:"x-agent"`
	MemberCount  int64               `json:"member_count" extensions:"x-agent"`
	OfficeConfig *TenantOfficeConfig `json:"office_config,omitempty"`
	CreatedAt    time.Time           `json:"created_at" extensions:"x-agent"`
}

// DepartmentManagerInfo 部门管理者视图（公司管理员设置页用）。
type DepartmentManagerInfo struct {
	UserID       string `json:"user_id"`
	Username     string `json:"username,omitempty"`
	Email        string `json:"email,omitempty"`
	DepartmentID uint64 `json:"department_id"`
}

// CompanyMemberInfo 公司员工选择项（任务70/A61）：设部门管理者时下拉用。
// 来源是公司根租户 + 全部部门租户的 active membership，按 user 去重；
// DepartmentID 为空表示该员工目前只在公司根租户（通常是公司管理员）。
type CompanyMemberInfo struct {
	UserID         string      `json:"user_id" extensions:"x-agent"`
	Username       string      `json:"username,omitempty" extensions:"x-agent"`
	Email          string      `json:"email,omitempty"`
	DepartmentID   *uint64     `json:"department_id,omitempty" extensions:"x-agent"`
	DepartmentName string      `json:"department_name,omitempty" extensions:"x-agent"`
	Role           string      `json:"role,omitempty" extensions:"x-agent"`
	JobTitle       string      `json:"job_title" extensions:"x-agent"`
	JobCategory    JobCategory `json:"job_category" extensions:"x-agent"`
	SeatIndex      int         `json:"seat_index" extensions:"x-agent"`
}

// DepartmentKBEntry 部门库目录条目（阶段 1d 任务62/A55）。
// 只含名称/所属部门/文档数等元数据，不含任何文档内容或切片；
// 详情与检索仍走权限门（A55③：未获授权拿库 ID 调内容 API → 403）。
type DepartmentKBEntry struct {
	KBID           string `json:"kb_id"`
	KBName         string `json:"kb_name"`
	DepartmentID   uint64 `json:"department_id"`
	DepartmentName string `json:"department_name"`
	DocumentCount  int64  `json:"document_count"`
}

// DepartmentJoinRequest 部门加入申请（迁移 000154 的 department_join_requests 表）。
// 与「共享空间」的 organization_join_requests 无关，两者互不影响。
type DepartmentJoinRequest struct {
	// ID UUID 字符串，应用层生成（与 kb_access_requests 同约定）。
	ID string `json:"id" gorm:"primaryKey;type:varchar(36)"`
	// UserID 申请人。
	UserID string `json:"user_id" gorm:"type:varchar(36);not null;index"`
	// DeptTenantID 目标部门（子租户）。
	DeptTenantID uint64 `json:"dept_tenant_id" gorm:"not null;index"`
	// Reason 申请理由，可选。
	Reason string `json:"reason" gorm:"type:text"`
	// Status pending / approved / rejected。
	Status string `json:"status" gorm:"type:varchar(16);not null;default:'pending'" extensions:"x-agent"`
	// ReviewedBy 审批人（公司管理员）。
	ReviewedBy *string `json:"reviewed_by,omitempty" gorm:"type:varchar(36)"`
	// ReviewedAt 审批时间。
	ReviewedAt *time.Time `json:"reviewed_at,omitempty" extensions:"x-agent"`
	// CreatedAt 提交时间。
	CreatedAt time.Time `json:"created_at" extensions:"x-agent"`
	// Username / Email 申请人真实姓名与邮箱（非持久化列，由联表查询填充，任务158/A84）。
	Username string `json:"username,omitempty" gorm:"-"`
	Email    string `json:"email,omitempty" gorm:"-"`
}

// KBBorrowGrant 阶段 1d 统一授权行（迁移 000154 的 kb_access_grants 表，design D5）。
// borrow=借调、share=个人库分享、assign=借到本部门后的再分配——三种来源在
// 检索时的效果完全一样（"这个人能看这个库"），一张表一次查询（A59）。
type KBBorrowGrant struct {
	// ID UUID，应用层生成。授权 ID：borrow.revoke_grant 需要它。
	ID string `json:"id" gorm:"primaryKey;type:varchar(36)" extensions:"x-agent=grant_id"`
	// KBID 被授权的库。
	KBID string `json:"kb_id" gorm:"type:varchar(36);not null" extensions:"x-agent"`
	// GrantKind borrow / share / assign。
	GrantKind string `json:"grant_kind" gorm:"type:varchar(16);not null" extensions:"x-agent"`
	// GranteeUserID 授给个人（borrow-self / share / assign）。
	GranteeUserID *string `json:"grantee_user_id,omitempty" gorm:"type:varchar(36)"`
	// GranteeTenantID 借到部门（borrow-department）。
	GranteeTenantID *uint64 `json:"grantee_tenant_id,omitempty"`
	// AccessLevel 本期只有只读。
	AccessLevel string `json:"access_level" gorm:"type:varchar(16);not null;default:'read'" extensions:"x-agent"`
	// ExpiresAt NULL = 永久（借调天数最小 1 天、最大永久）。
	ExpiresAt *time.Time `json:"expires_at,omitempty" extensions:"x-agent"`
	// ParentGrantID 非 NULL = 本授权来自另一条授权（再分配），禁止再转（A57③④）。
	ParentGrantID *string `json:"parent_grant_id,omitempty" gorm:"type:varchar(36)"`
	// GrantedBy 授权发起人（share=库主 / borrow=申请人）。
	GrantedBy string `json:"granted_by" gorm:"type:varchar(36);not null"`
	// ApprovedBy 审批人（借调 = 部门管理者）。
	ApprovedBy *string `json:"approved_by,omitempty" gorm:"type:varchar(36)"`
	// Status active / revoked / expired。
	Status string `json:"status" gorm:"type:varchar(16);not null;default:'active'" extensions:"x-agent"`
	// RevokedAt 取消时间（A56⑧/A58④：取消立即生效）。
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	// CreatedAt 授权时间。
	CreatedAt time.Time `json:"created_at"`
}

// TableName 与迁移 000154 建的表对齐。
func (KBBorrowGrant) TableName() string {
	return "kb_access_grants"
}

// 授权来源与状态常量（与迁移 000154 的 CHECK 约束同源）。
const (
	KBGrantKindBorrow    = "borrow"
	KBGrantKindShare     = "share"
	KBGrantKindAssign    = "assign"
	KBGrantStatusActive  = "active"
	KBGrantStatusRevoked = "revoked"
	KBGrantStatusExpired = "expired"
	KBGrantAccessRead    = "read"
)

// KBBorrowRequest 借调申请（迁移 000155 的 kb_borrow_requests 表）。
// 每次批量申请为每个库建一行，BatchID 分组；批准时写入 KBBorrowGrant。
type KBBorrowRequest struct {
	// ID UUID，应用层生成。申请 ID：borrow.review 需要它。
	ID string `json:"id" gorm:"primaryKey;type:varchar(36)" extensions:"x-agent=request_id"`
	// BatchID 批量申请分组（A56②）。
	BatchID string `json:"batch_id" gorm:"type:varchar(36);not null;index"`
	// KBID 申请借调的库。
	KBID string `json:"kb_id" gorm:"type:varchar(36);not null" extensions:"x-agent=knowledge_base_id"`
	// RequesterUserID 申请人。
	RequesterUserID string `json:"requester_user_id" gorm:"type:varchar(36);not null;index"`
	// OwnerTenantID 库所属部门（审批队列归属）。
	OwnerTenantID uint64 `json:"owner_tenant_id" gorm:"not null;index"`
	// Days 借调天数；NULL = 永久，最小 1（A56①）。批准时可由管理者调整。
	Days *int `json:"days,omitempty"`
	// Reason 申请理由。
	Reason string `json:"reason" gorm:"type:text" extensions:"x-agent"`
	// Status pending / approved / rejected。
	Status string `json:"status" gorm:"type:varchar(16);not null;default:'pending'"`
	// Target 批准时确定的去向（仅部门管理者能选，A56④⑤）：self / department。
	// 指针类型：未审批时为 NULL（迁移 000155 的 CHECK 只接受 self/department/NULL）。
	Target *string `json:"target,omitempty" gorm:"type:varchar(16)"`
	// ReviewedBy 审批人。
	ReviewedBy *string `json:"reviewed_by,omitempty" gorm:"type:varchar(36)"`
	// ReviewedAt 审批时间。
	ReviewedAt *time.Time `json:"reviewed_at,omitempty" extensions:"x-agent"`
	// ReviewComment 审批意见（任务39/A34：拒绝理由 / 批准说明）。
	// 指针类型：NULL = 未填写（迁移 000156 新增列）。
	ReviewComment *string `json:"review_comment,omitempty" gorm:"type:text"`
	// GrantID 批准后生成的授权行。
	GrantID *string `json:"grant_id,omitempty" gorm:"type:varchar(36)"`
	// CreatedAt 提交时间。
	CreatedAt time.Time `json:"created_at" extensions:"x-agent"`
	// Username / Email 申请人真实姓名与邮箱（非持久化列，由联表查询填充，任务158/A84）。
	Username string `json:"username,omitempty" gorm:"-"`
	Email    string `json:"email,omitempty" gorm:"-"`
}

// KBBorrowRequestView 借调申请视图：申请行 + 库名 + 授权有效期
// （任务39/A34：申请人自查状态/有效期/审批意见/审批人）。
type KBBorrowRequestView struct {
	*KBBorrowRequest
	// KBName 申请的库名（元数据）。
	KBName string `json:"kb_name" extensions:"x-agent"`
	// GrantExpiresAt 批准后授权的到期时间；批准且 NULL = 永久。
	GrantExpiresAt *time.Time `json:"grant_expires_at,omitempty" extensions:"x-agent"`
	// ReviewedByName 审批人展示名（best-effort；悬空审批人回退 ID）。
	ReviewedByName string `json:"reviewed_by_name,omitempty" extensions:"x-agent"`
}

// KBGrantView 授权视图：grant 行 + 库名（"借调剩X天/分享自XX"角标与"我的授权"页用）。
type KBGrantView struct {
	*KBBorrowGrant
	// KBName 库名（元数据；内容仍走权限门）。
	KBName string `json:"kb_name" extensions:"x-agent"`
}

// TableName 与迁移 000155 建的表对齐。
func (KBBorrowRequest) TableName() string {
	return "kb_borrow_requests"
}

// 借调申请状态与去向常量（与迁移 000155 的 CHECK 约束同源）。
const (
	KBBorrowStatusPending  = "pending"
	KBBorrowStatusApproved = "approved"
	KBBorrowStatusRejected = "rejected"

	KBBorrowTargetSelf       = "self"
	KBBorrowTargetDepartment = "department"
)

// TableName 与迁移 000155 建的表对齐。
func (DepartmentJoinRequest) TableName() string {
	return "department_join_requests"
}

// 人员离职冻结资产处置策略（任务157/A83）。
const (
	OffboardAssetStrategyTransfer = "transfer"
	OffboardAssetStrategyArchive  = "archive"
)

// OffboardMemberRequest 人员离职冻结与资产交接请求（任务157/A83）。
type OffboardMemberRequest struct {
	AssetStrategy string `json:"asset_strategy" binding:"required"`
	TargetUserID  string `json:"target_user_id"`
	Reason        string `json:"reason"`
}

// OffboardMemberResult 离职冻结与交接明细。
type OffboardMemberResult struct {
	UserID              string    `json:"user_id"`
	Username            string    `json:"username"`
	Email               string    `json:"email"`
	AssetStrategy       string    `json:"asset_strategy"`
	TargetUserID        string    `json:"target_user_id,omitempty"`
	TargetUsername      string    `json:"target_username,omitempty"`
	RevokedAt           time.Time `json:"revoked_at"`
	RevokedGrantsCount  int64     `json:"revoked_grants_count"`
	TransferredKBIDs    []string  `json:"transferred_kb_ids"`
	ArchivedKBIDs       []string  `json:"archived_kb_ids"`
	TransferredAgentIDs []string  `json:"transferred_agent_ids"`
	ArchivedAgentIDs    []string  `json:"archived_agent_ids"`
	PreservedAgentIDs   []string  `json:"preserved_agent_ids,omitempty"`
	RemovedTenantIDs    []uint64  `json:"removed_tenant_ids"`
}

// TransferDepartmentRequest 跨部门调岗请求（任务157/A83）。
type TransferDepartmentRequest struct {
	TargetDepartmentID      uint64 `json:"target_department_id" binding:"required"`
	KeepOldDepartmentGrants bool   `json:"keep_old_department_grants"`
	Role                    string `json:"role"`
	Reason                  string `json:"reason"`
}

// TransferDepartmentResult 跨部门调岗结果明细。
type TransferDepartmentResult struct {
	UserID                  string   `json:"user_id"`
	Username                string   `json:"username"`
	Email                   string   `json:"email"`
	FromDepartmentIDs       []uint64 `json:"from_department_ids"`
	TargetDepartmentID      uint64   `json:"target_department_id"`
	TargetDepartmentName    string   `json:"target_department_name"`
	Role                    string   `json:"role"`
	KeepOldDepartmentGrants bool     `json:"keep_old_department_grants"`
	RevokedGrantsCount      int64    `json:"revoked_grants_count"`
	MovedPersonalKBIDs      []string `json:"moved_personal_kb_ids"`
	MovedCustomAgentIDs     []string `json:"moved_custom_agent_ids"`
	PreservedAgentIDs       []string `json:"preserved_agent_ids,omitempty"`
}

// AddDepartmentMemberRequest 部门真实员工账号入驻请求（任务195/A106）。
//   - CreateAccount=false：拉入已注册系统账号（公司管理员与本部门管理员可用）；
//   - CreateAccount=true：新建系统员工账号并原子入驻目标部门（仅公司管理员可用）。
type AddDepartmentMemberRequest struct {
	Email         string      `json:"email" binding:"required,email"`
	Role          TenantRole  `json:"role"`
	CreateAccount bool        `json:"create_account"`
	Username      string      `json:"username"`
	Password      *string     `json:"password,omitempty"`
	JobTitle      string      `json:"job_title"`
	JobCategory   JobCategory `json:"job_category"`
}

// AddDepartmentMemberResult 部门真实员工账号入驻返回结果。
type AddDepartmentMemberResult struct {
	UserID            string      `json:"user_id"`
	Username          string      `json:"username"`
	Email             string      `json:"email"`
	DepartmentID      uint64      `json:"department_id"`
	DepartmentName    string      `json:"department_name"`
	Role              TenantRole  `json:"role"`
	JobTitle          string      `json:"job_title,omitempty"`
	JobCategory       JobCategory `json:"job_category,omitempty"`
	GeneratedPassword string      `json:"generated_password,omitempty"`
}
