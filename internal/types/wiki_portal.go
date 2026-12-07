package types

import (
	"errors"
	"time"
)

var (
	// ErrPortalInvalid 表示入参校验失败（400）。
	ErrPortalInvalid = errors.New("invalid wiki portal")
	// ErrPortalUnauthorized 表示门户要求登录态（company_auth / department_auth）但请求未携带有效登录凭证（401）。
	ErrPortalUnauthorized = errors.New("portal authentication required")
	// ErrPortalForbidden 表示当前调用者无权发布/管理/访问该门户（403）。
	ErrPortalForbidden = errors.New("wiki portal access denied")
	// ErrPortalNotFound 表示门户不存在或已删除（404）。
	ErrPortalNotFound = errors.New("wiki portal not found")
	// ErrPortalConflict 表示该知识库已有门户（409，重复发布必须走更新）。
	ErrPortalConflict = errors.New("wiki portal already exists for this knowledge base")
	// ErrPortalFrozen 表示门户所属部门已停用，门户被冻结（403）。
	ErrPortalFrozen = errors.New("wiki portal is frozen because its department is disabled")
	// ErrPortalTokenInvalid 表示 scoped_token 缺失/错误/已过期（403）。
	ErrPortalTokenInvalid = errors.New("wiki portal token is invalid or expired")
)

// 任务179/A90：Wiki 只读知识门户（design D4）。
//
// 一个知识库最多一个门户，对外用不可猜的 slug 寻址。三档访问门控：
//
//	company_auth     本公司有效成员可读
//	department_auth  本部门成员，或持有未过期借调授权者
//	scoped_token     持有有效令牌者（SHA-256 哈希常量时间比对）
//
// ⚠️ 个人知识库**严禁**发布门户：个人库内容只属于员工本人，做成只读门户
// 等于把它变成部门/公司可见资源。该约束在服务层强制（ErrPortalForbidden）。
// ⚠️ token_hash 只存哈希：明文只在签发时返回一次，服务端之后无法回显。

// PortalAccessMode 是门户的访问门控档位。
type PortalAccessMode string

const (
	// PortalAccessCompany 本公司任何有效成员可读。
	PortalAccessCompany PortalAccessMode = "company_auth"
	// PortalAccessDepartment 仅本部门成员或已授权借调者（默认档）。
	PortalAccessDepartment PortalAccessMode = "department_auth"
	// PortalAccessScopedToken 仅持有效令牌者。
	PortalAccessScopedToken PortalAccessMode = "scoped_token"
)

// PortalStatus 是门户的发布状态。
type PortalStatus string

const (
	// PortalStatusPublished 已发布，可按 access_mode 访问。
	PortalStatusPublished PortalStatus = "published"
	// PortalStatusRevoked 已下线，访问一律拒绝。
	PortalStatusRevoked PortalStatus = "revoked"
)

// IsValidPortalAccessMode 校验档位取值。
func IsValidPortalAccessMode(mode PortalAccessMode) bool {
	switch mode {
	case PortalAccessCompany, PortalAccessDepartment, PortalAccessScopedToken:
		return true
	}
	return false
}

// NormalizePortalAccessMode 把空串/未知值归一为默认档 department_auth。
//
// 默认取最保守的可用档：写成 company_auth 会让一次遗漏把部门库变成全公司可见。
func NormalizePortalAccessMode(mode PortalAccessMode) PortalAccessMode {
	if !IsValidPortalAccessMode(mode) {
		return PortalAccessDepartment
	}
	return mode
}

// NormalizePortalStatus 把空串/未知值归一为已发布。
func NormalizePortalStatus(status PortalStatus) PortalStatus {
	if status == PortalStatusRevoked {
		return PortalStatusRevoked
	}
	return PortalStatusPublished
}

// WikiPortal 是 wiki_portals 表的一行。
type WikiPortal struct {
	ID   string `yaml:"id"    json:"id"    gorm:"primaryKey;type:varchar(36)"`
	KBID string `yaml:"kb_id" json:"kb_id" gorm:"column:kb_id;type:varchar(36);not null;uniqueIndex:idx_wiki_portals_kb_id"`
	// TenantID 是门户所属租户 = 知识库归属租户（不是发布者的会话租户）。
	TenantID uint64 `yaml:"tenant_id" json:"tenant_id" gorm:"column:tenant_id;not null;index:idx_wiki_portals_tenant"`
	// Slug 是对外寻址标识，全局唯一，不可猜。
	Slug string `yaml:"slug" json:"slug" gorm:"type:varchar(128);not null;uniqueIndex:idx_wiki_portals_slug"`
	// Title/Description 是门户展示信息，可独立于知识库名。
	Title       string `yaml:"title"       json:"title"       gorm:"type:varchar(512);not null;default:''"`
	Description string `yaml:"description" json:"description" gorm:"type:text;not null;default:''"`
	// AccessMode 见 PortalAccessMode。
	AccessMode PortalAccessMode `yaml:"access_mode" json:"access_mode" gorm:"column:access_mode;type:varchar(24);not null;default:'department_auth'"`
	// TokenHash 只存 scoped_token 的 SHA-256 十六进制哈希；空串 = 未签发。
	// 这个字段**永远不进 JSON**：序列化出去等于泄露可离线爆破的素材。
	TokenHash string     `yaml:"-" json:"-" gorm:"column:token_hash;type:varchar(64);not null;default:''"`
	ExpiresAt *time.Time `yaml:"expires_at,omitempty" json:"expires_at,omitempty" gorm:"column:expires_at"`
	// Status 见 PortalStatus。
	Status      PortalStatus `yaml:"status" json:"status" gorm:"type:varchar(16);not null;default:'published';index:idx_wiki_portals_status"`
	PublishedBy string       `yaml:"published_by" json:"published_by" gorm:"column:published_by;type:varchar(64);not null;default:''"`
	CreatedAt   time.Time    `yaml:"created_at" json:"created_at" gorm:"column:created_at"`
	UpdatedAt   time.Time    `yaml:"updated_at" json:"updated_at" gorm:"column:updated_at"`
}

// TableName 固定表名，避免 GORM 复数化规则漂移。
func (WikiPortal) TableName() string { return "wiki_portals" }

// HasScopedToken 报告是否签发过令牌（只判断有无，不比对）。
func (p *WikiPortal) HasScopedToken() bool {
	return p != nil && p.TokenHash != ""
}

// EnsureDefaults 把空串归一为默认值，供历史行/直构对象使用。
func (p *WikiPortal) EnsureDefaults() {
	if p == nil {
		return
	}
	p.AccessMode = NormalizePortalAccessMode(p.AccessMode)
	p.Status = NormalizePortalStatus(p.Status)
}

// IsTokenExpired 报告令牌是否已过期。ExpiresAt 为空 = 不过期。
func (p *WikiPortal) IsTokenExpired(now time.Time) bool {
	if p == nil || p.ExpiresAt == nil {
		return false
	}
	return !p.ExpiresAt.After(now)
}

// PortalPublishInput 是发布/更新门户的入参。
type PortalPublishInput struct {
	KBID        string
	Slug        string
	Title       string
	Description string
	AccessMode  PortalAccessMode
	ExpiresAt   *time.Time
}

// PortalTokenIssue 是令牌签发结果。
//
// Token 是**明文**，只在签发/轮换的响应里出现一次；之后服务端只有哈希，
// 无法再次回显。调用方必须自行保存。
type PortalTokenIssue struct {
	Portal *WikiPortal
	Token  string
}

// PortalCatalogNode 是门户目录树的一个节点。
type PortalCatalogNode struct {
	Slug      string               `json:"slug"`
	Title     string               `json:"title"`
	PageType  string               `json:"page_type"`
	Depth     int                  `json:"depth"`
	SortOrder int                  `json:"sort_order"`
	Category  string               `json:"category,omitempty"`
	Children  []*PortalCatalogNode `json:"children,omitempty"`
}

// PortalPageView 是门户单页的只读视图。
type PortalPageView struct {
	KBID      string           `json:"kb_id,omitempty"`
	Slug      string           `json:"slug"`
	Title     string           `json:"title"`
	Summary   string           `json:"summary"`
	Content   string           `json:"content"`
	PageType  string           `json:"page_type"`
	Category  string           `json:"category,omitempty"`
	UpdatedAt string           `json:"updated_at"`
	InLinks   []string         `json:"in_links,omitempty"`
	OutLinks  []string         `json:"out_links,omitempty"`
	Backlinks []*PortalPageRef `json:"backlinks,omitempty"`
}

// PortalPageRef 是反链/相关链接的一个引用。
type PortalPageRef struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

// PortalSearchHit 是门户站内检索的一条命中。
type PortalSearchHit struct {
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	Snippet  string `json:"snippet"`
	PageType string `json:"page_type"`
}

// PortalContext 是已通过门控的门户访问上下文。
type PortalContext struct {
	Portal *WikiPortal
	KB     *KnowledgeBase
	// CallerTenantID 是通过门控的调用者租户（scoped_token 时可能为 0）。
	CallerTenantID uint64
	// ViaToken 表示本次访问是 scoped_token 通过，而非登录态。
	ViaToken bool
}
