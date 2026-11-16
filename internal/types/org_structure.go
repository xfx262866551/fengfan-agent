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
	ID          uint64    `json:"id"`
	Name        string    `json:"name"`
	ParentID    *uint64   `json:"parent_id,omitempty"`
	Status      string    `json:"status"`
	MemberCount int64     `json:"member_count"`
	CreatedAt   time.Time `json:"created_at"`
}

// DepartmentManagerInfo 部门管理者视图（公司管理员设置页用）。
type DepartmentManagerInfo struct {
	UserID       string `json:"user_id"`
	Username     string `json:"username,omitempty"`
	Email        string `json:"email,omitempty"`
	DepartmentID uint64 `json:"department_id"`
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
	Status string `json:"status" gorm:"type:varchar(16);not null;default:'pending'"`
	// ReviewedBy 审批人（公司管理员）。
	ReviewedBy *string `json:"reviewed_by,omitempty" gorm:"type:varchar(36)"`
	// ReviewedAt 审批时间。
	ReviewedAt *time.Time `json:"reviewed_at,omitempty"`
	// CreatedAt 提交时间。
	CreatedAt time.Time `json:"created_at"`
}

// TableName 与迁移 000154 建的表对齐。
func (DepartmentJoinRequest) TableName() string {
	return "department_join_requests"
}
