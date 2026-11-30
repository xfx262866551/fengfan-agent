package types

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 任务176/A87：企业实体别名归一词表（design D1）。
//
// 定位：把「同一个东西的多个叫法」收敛成一个标准实体名，让用户用简称提问
// 时也能命中标准实体关联的文档。词表本身**不含**任何文档内容，只是一层
// 别名 → 标准名的映射；图谱检索与向量/关键词召回仍走既有 SearchTargets
// 鉴权交集与 (tenant_id, kb_id, knowledge_id) 三连校验。
//
// 作用域与权限分离是本表的核心设计：
//   - 表里只存 scope_type（company / department / kb）+ tenant_id + kb_id；
//   - 谁能改，由既有层级写门 CheckWritableForKB 决定（公司库仅公司管理员、
//     部门库仅该部门管理员、个人库仅本人）；
//   - 谁能读，由检索期只加载 SearchTargets 交集内词条决定。
//
// 因此词表永远不可能成为绕过库权限的侧信道——即使有人写进一条指向他人库的
// 别名，读端也加载不到。
type EntityAlias struct {
	// ID 是行主键（UUID）。
	ID string `gorm:"type:varchar(36);primaryKey"`
	// TenantID 是词表归属租户：company 作用域为公司根租户，department 为部门
	// 租户，kb 作用域为该库所属租户。
	TenantID uint64 `gorm:"not null;index"`
	// KBID 非空表示该别名只在本库内生效；company/department 作用域为空串。
	KBID string `gorm:"type:varchar(36);not null;default:''"`
	// ScopeType 取值 company / department / kb。
	ScopeType string `gorm:"type:varchar(16);not null"`
	// CanonicalName 标准实体名（扩展时用它做检索词）。
	CanonicalName string `gorm:"type:varchar(128);not null"`
	// AliasName 别名/简称/旧称（用户可能这样问）。
	AliasName string `gorm:"type:varchar(128);not null"`
	// Enabled 只影响检索期是否参与归一扩展，不删除数据。
	//
	// 刻意**不带** `default:true` gorm tag：GORM 对带 default 标签的零值字段
	// 会改写为默认值，导致显式写入 enabled=false 被静默存成 true（本任务单测
	// 实测踩到）。建表默认值由迁移文件的 `DEFAULT TRUE` 负责，代码路径始终
	// 显式赋值，因此去掉标签是安全的。
	Enabled bool `gorm:"not null"`
	// CreatedBy 记录最后写入者，便于审计追踪（正式审计另写 audit_logs）。
	CreatedBy string `gorm:"type:varchar(36);not null;default:''"`

	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"`
}

// TableName binds EntityAlias to the kb_entity_aliases table.
func (EntityAlias) TableName() string {
	return "kb_entity_aliases"
}

// 别名作用域取值，与迁移 000175/000081 的 scope_type 同源。
const (
	EntityAliasScopeCompany    = "company"
	EntityAliasScopeDepartment = "department"
	EntityAliasScopeKB         = "kb"
)

// 别名与标准名的长度上限（镜像列定义 varchar(128)）。
const (
	MaxEntityAliasNameLen = 128
	// MinEntityAliasLen 是别名的最短长度：单字别名（如「人」「会」）几乎必然
	// 误命中，把无关文档拉进 Top-K。design D1 的风险应对明确要求最小长度约束。
	MinEntityAliasLen = 2
)

var (
	// ErrEntityAliasInvalid 表示字段校验失败（400）。
	ErrEntityAliasInvalid = errors.New("invalid entity alias")
	// ErrEntityAliasConflict 表示同一作用域内别名已绑定其他标准实体（409）。
	ErrEntityAliasConflict = errors.New("entity alias already bound to another canonical name")
	// ErrEntityAliasForbidden 表示调用者对该作用域无写权限（403）。
	ErrEntityAliasForbidden = errors.New("no permission to modify this entity alias scope")
	// ErrEntityAliasNotFound 表示行不存在（404）。
	ErrEntityAliasNotFound = errors.New("entity alias not found")
)

// entityAliasWhitespaceRe 把连续空白压成单个空格，避免「华为  云」与「华为 云」
// 被当成两个别名（归一比较见 NormalizeEntityAliasName）。
var entityAliasWhitespaceRe = regexp.MustCompile(`\s+`)

// NormalizeEntityAliasName 归一化别名/标准名：去首尾空白、压连续空白、
// 转小写。比较与唯一性都用这个形态，保证「Huawei Cloud」与「huawei cloud」
// 不会各存一条。
func NormalizeEntityAliasName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return strings.ToLower(entityAliasWhitespaceRe.ReplaceAllString(trimmed, " "))
}

// ValidateEntityAliasName 校验归一化后的名称。返回归一化结果与错误。
//
// 规则：非空、长度在 [MinEntityAliasLen, MaxEntityAliasNameLen]（按 rune 计，
// 中文一字算一个）、不含控制字符。
func ValidateEntityAliasName(raw string) (string, error) {
	normalized := NormalizeEntityAliasName(raw)
	if normalized == "" {
		return "", ErrEntityAliasInvalid
	}
	runeLen := len([]rune(normalized))
	if runeLen < MinEntityAliasLen || runeLen > MaxEntityAliasNameLen {
		return "", ErrEntityAliasInvalid
	}
	for _, r := range normalized {
		if r < 0x20 || r == 0x7f {
			return "", ErrEntityAliasInvalid
		}
	}
	return normalized, nil
}

// IsValidEntityAliasScope reports whether scope is one of the three known
// values. An unknown scope must never be persisted: the read path switches on
// it, and a typo would silently produce a词条 that never matches.
func IsValidEntityAliasScope(scope string) bool {
	switch scope {
	case EntityAliasScopeCompany, EntityAliasScopeDepartment, EntityAliasScopeKB:
		return true
	default:
		return false
	}
}

// EntityAliasSearchScope 是检索期加载词表的授权范围，由调用者 Service 依据
// 当前查询的 SearchTargets 交集构造。仓储用它把读取面收死：
//   - KBIDs    授权库集合（scope_type = kb 的词条只在这个集合里生效）；
//   - TenantIDs 授权库所属租户集合（department / company 词条只在这些租户里生效）。
//
// 两者都为空时仓储直接返回空集，绝不退化成全表扫描——这是「词表不能成为
// 跨库侧信道」的最后一道闸。
type EntityAliasSearchScope struct {
	KBIDs     []string
	TenantIDs []uint64
}

// GraphHybridRetrievalSettingKey 是图谱混合检索的总开关（design D1）。
// 默认关闭：关闭时检索行为与任务 175 基线完全一致，可作为安全回滚点。
const (
	GraphHybridRetrievalSettingKey = "enterprise.graph_hybrid_retrieval"
	GraphHybridRetrievalEnvName    = "ENTERPRISE_GRAPH_HYBRID_RETRIEVAL"
)

// EntityAliasExpansion 是从查询中识别出的一处别名命中及其标准名。
// 检索扩展只用它构造补充查询词，不含任何文档内容。
type EntityAliasExpansion struct {
	// MatchedAlias 查询里实际出现的别名（归一化后）。
	MatchedAlias string
	// CanonicalName 该别名指向的标准实体名。
	CanonicalName string
	// AliasID 命中的词条 ID，便于审计与排障。
	AliasID string
}
