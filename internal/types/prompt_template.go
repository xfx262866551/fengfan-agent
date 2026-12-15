package types

import "time"

// PromptTemplateScope 是提示词模板的三级作用域（迁移 000166，任务154/A80）。
//
// 三级口径与组织架构一致：公司级归公司根租户、部门级归部门子租户、个人级归
// 创建者本人。之所以要三级而不是只有个人模板：公司/部门沉淀下来的问法本来就
// 是组织资产，让员工各自复制一份等于没有沉淀。
type PromptTemplateScope string

const (
	// PromptTemplateScopeCompany 公司级：公司管理员维护，全公司可用。
	PromptTemplateScopeCompany PromptTemplateScope = "company"
	// PromptTemplateScopeDepartment 部门级：部门管理员维护，仅本部门可用。
	PromptTemplateScopeDepartment PromptTemplateScope = "department"
	// PromptTemplateScopePersonal 个人级：员工本人维护，仅自己可见。
	PromptTemplateScopePersonal PromptTemplateScope = "personal"
)

// IsValid 报告作用域是否为已知三级之一。未知值必须拒绝而不是回退成个人级：
// 回退会让「写成 companyy 的公司模板」静默变成某个人的私有模板。
func (s PromptTemplateScope) IsValid() bool {
	switch s {
	case PromptTemplateScopeCompany, PromptTemplateScopeDepartment, PromptTemplateScopePersonal:
		return true
	default:
		return false
	}
}

// PromptTemplateEntity 是 prompt_templates_library 的一行。
type PromptTemplateEntity struct {
	ID string `gorm:"primaryKey;column:id" json:"id"`
	// TenantID 是模板归属租户：公司级=根租户，部门级=部门子租户，个人级=创建者所在租户。
	TenantID uint64 `gorm:"column:tenant_id;index" json:"tenant_id"`
	// Scope 见 PromptTemplateScope。
	Scope string `gorm:"column:scope" json:"scope"`
	// DepartmentTenantID 仅部门级使用；其余为空。
	DepartmentTenantID *uint64 `gorm:"column:department_tenant_id" json:"department_tenant_id,omitempty"`
	// OwnerUserID 仅个人级使用；其余为空。
	OwnerUserID    string `gorm:"column:owner_user_id" json:"owner_user_id,omitempty"`
	Title          string `gorm:"column:title" json:"title"`
	GroupName      string `gorm:"column:group_name" json:"group_name,omitempty"`
	Body           string `gorm:"column:body" json:"body"`
	CurrentVersion int    `gorm:"column:current_version;not null;default:1" json:"current_version"`
	// Variables 是从 Body 抽出的变量名，JSON 数组字符串。落库时算好，
	// 避免 / 面板每次打开都对每条模板正则解析一遍。
	Variables string `gorm:"column:variables" json:"variables"`
	SortOrder int    `gorm:"column:sort_order" json:"sort_order"`
	Enabled   bool   `gorm:"column:enabled" json:"enabled"`

	CreatedByUserID string     `gorm:"column:created_by_user_id" json:"created_by_user_id"`
	CreatedAt       time.Time  `gorm:"column:created_at" json:"created_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt       *time.Time `gorm:"column:deleted_at;index" json:"-"`
}

// TableName pins the table so a rename of the struct cannot silently point
// GORM at a table that does not exist.
func (PromptTemplateEntity) TableName() string { return "prompt_templates_library" }

// WorkspaceScenarioCardEntity 是 workspace_scenario_cards 的一行：新建对话首页
// 的场景卡。表里没有行不是错误状态——前端按既有约定回退到
// enterpriseOverrides.ts 的默认 4 卡。
type WorkspaceScenarioCardEntity struct {
	ID string `gorm:"primaryKey;column:id" json:"id"`
	// TenantID 是卡片生效的租户：根租户=全公司，部门子租户=仅该部门。
	TenantID    uint64 `gorm:"column:tenant_id;index" json:"tenant_id"`
	Prompt      string `gorm:"column:prompt" json:"prompt"`
	Emoji       string `gorm:"column:emoji" json:"emoji"`
	Title       string `gorm:"column:title" json:"title"`
	Description string `gorm:"column:description" json:"description"`
	SortOrder   int    `gorm:"column:sort_order" json:"sort_order"`
	Enabled     bool   `gorm:"column:enabled" json:"enabled"`

	CreatedByUserID string     `gorm:"column:created_by_user_id" json:"created_by_user_id"`
	CreatedAt       time.Time  `gorm:"column:created_at" json:"created_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt       *time.Time `gorm:"column:deleted_at;index" json:"-"`
}

// TableName pins the table.
func (WorkspaceScenarioCardEntity) TableName() string { return "workspace_scenario_cards" }
