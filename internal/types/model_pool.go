package types

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 任务148（PRD 7.2-59 / A74）：同类多供应商容灾模型池。
//
// 两层结构：
//   ModelPool        逻辑池 —— 一个「用途槽位」，如「企业默认对话池」；
//   ModelPoolMember  池成员 —— 把具体的 models 行按 priority/weight 编进池。
//
// 归属口径与模型配置一致（任务72/A64）：池挂在公司根租户下，部门租户不各自持有。

// ModelPoolStrategy 是池的选路策略。目前只实现 priority_weighted；
// 保留字段是为了将来加策略不改表。
type ModelPoolStrategy string

const (
	// ModelPoolStrategyPriorityWeighted：priority 降序分组，组内按 weight 加权。
	ModelPoolStrategyPriorityWeighted ModelPoolStrategy = "priority_weighted"
)

// Valid reports whether the strategy is one this build implements.
func (s ModelPoolStrategy) Valid() bool {
	return s == ModelPoolStrategyPriorityWeighted
}

// ModelPool 是一组同类型模型的容灾编排。
type ModelPool struct {
	ID       string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"tenant_id" gorm:"index"`
	Name     string `json:"name" gorm:"type:varchar(128)"`
	// ModelType 限定池内成员类型，禁止跨类型混池（Embedding 尤其致命）。
	ModelType ModelType `json:"model_type" gorm:"type:varchar(24);index"`
	// IsDefault 表示同类型下的全公司默认池；服务层保证每类型最多一个。
	IsDefault bool `json:"is_default"`
	// DefaultFor 是默认池的用途槽位（与 models.default_for 同一套字符串）。
	DefaultFor string            `json:"default_for,omitempty" gorm:"type:varchar(64)"`
	Strategy   ModelPoolStrategy `json:"strategy" gorm:"type:varchar(32);default:'priority_weighted'"`
	// FailureThreshold 连续失败多少次进入冷却。
	FailureThreshold int `json:"failure_threshold" gorm:"default:2"`
	// CooldownSeconds 基础冷却秒数（429 短冷却 / 5xx 退避 / 401·402 长冷却在此基础上放大）。
	CooldownSeconds int            `json:"cooldown_seconds" gorm:"default:60"`
	Enabled         bool           `json:"enabled" gorm:"not null"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	DeletedAt       gorm.DeletedAt `json:"deleted_at,omitempty" gorm:"index"`
}

// TableName pins the table name (GORM would otherwise pluralize to model_pools,
// which happens to be right — pinning it keeps the migration and the model from
// drifting apart if the type is ever renamed).
func (ModelPool) TableName() string { return "model_pools" }

// ModelPoolMember 是池内一个具体模型渠道。
type ModelPoolMember struct {
	ID     string `json:"id" gorm:"type:varchar(36);primaryKey"`
	PoolID string `json:"pool_id" gorm:"type:varchar(36);index"`
	// ModelID 指向 models.id —— 真实成员，也是 llm_usage.model_id 要写的值。
	ModelID string `json:"model_id" gorm:"type:varchar(64)"`
	// Priority 降序分组：10 = 主力渠道组，1 = 备用渠道组。
	Priority int `json:"priority" gorm:"default:10"`
	// Weight 同 priority 组内的加权（按比例分摊负载）。
	Weight    int            `json:"weight" gorm:"default:1"`
	Enabled   bool           `json:"enabled" gorm:"not null"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"deleted_at,omitempty" gorm:"index"`
}

func (ModelPoolMember) TableName() string { return "model_pool_members" }

// PoolRefPrefix is the routing marker a single model reference may carry
// instead of a bare model id: "pool:<pool_id>" (任务148，设计 §4.2③).
//
// 它只用于「这个用途绑定了哪个池」这层寻址，绝不作为 llm_usage.model_id
// 或 limiter 的并发 Key —— 那两处必须是真实 member.ID。
const PoolRefPrefix = "pool:"

// IsPoolRef reports whether the given model reference points at a pool.
func IsPoolRef(id string) bool {
	return len(id) > len(PoolRefPrefix) && id[:len(PoolRefPrefix)] == PoolRefPrefix
}

// PoolIDFromRef extracts the pool id from a "pool:<id>" reference.
// Returns "" when the reference is not a pool reference.
func PoolIDFromRef(id string) string {
	if !IsPoolRef(id) {
		return ""
	}
	return id[len(PoolRefPrefix):]
}

// preferModelContextKey carries the HITL-resume soft-affinity preference
// (last turn's real member id) down to the pool scheduler without changing
// GetChatModel's signature (任务148 铁律 3).
type preferModelContextKeyType struct{}

var preferModelContextKey = preferModelContextKeyType{}

// WithPreferModelID records the member that answered the previous turn so the
// resumed run tries that channel first (设计 §4.3：preferModelID → 同家族 → 备用).
//
// The value must come from the SERVER-side run snapshot, never from the client:
// a client-supplied preference would let a caller pin a channel it has no
// relationship with.
func WithPreferModelID(ctx context.Context, modelID string) context.Context {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return ctx
	}
	return context.WithValue(ctx, preferModelContextKey, modelID)
}

// directModelPinningKey marks a context that must bypass the default pool.
type directModelPinningKeyType struct{}

var directModelPinningKey = directModelPinningKeyType{}

// WithDirectModelPinning pins the caller to the concrete model id it resolved
// instead of letting the default pool take over. Used by the admin model
// debug drawer and by single-channel verification: those callers must reach
// exactly the row they asked for.
func WithDirectModelPinning(ctx context.Context) context.Context {
	return context.WithValue(ctx, directModelPinningKey, true)
}

// DirectModelPinningFromContext reports whether the default pool must be
// bypassed for this call.
func DirectModelPinningFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(directModelPinningKey).(bool)
	return v
}

// PreferModelIDFromContext returns the soft-affinity preference, or "".
func PreferModelIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(preferModelContextKey).(string); ok {
		return v
	}
	return ""
}
