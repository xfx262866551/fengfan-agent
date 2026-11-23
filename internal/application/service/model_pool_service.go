package service

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 任务148/A74：把「同类多供应商容灾池」接进模型解析热路径。
//
// 解析顺序（设计 §4.2③「默认模型绑定无缝衔接」）：
//  1. 单模型 ID —— 完全保持原有行为，零迁移；
//  2. "pool:<pool_id>" —— 显式指定池（管理员把某个用途绑到具体池）；
//  3. 该类型存在默认池时 —— 即使调用方给的是单个模型 ID 也优先走默认池，
//     这样「把默认绑回单模型」就是最直接的回滚手段（设计 §6.3）。
//
// 池装配后是最外层：每个成员仍然是**自己独立构造的 chat 实例**（各自持有
// concurrency_wrapper），池本身不再加任何并发闸门（设计 §4.3 铁律 1）。

// chatPoolResolver 负责「给定一个模型引用 → 得到可用的 chat.Chat」。
//
// 与 modelService 分开是为了避免 model.go 里那批上游函数被大幅改动
// （上游同步成本），同时让池装配可以单独测试。
type chatPoolResolver struct {
	repo     repository.ModelPoolRepository
	models   interfaces.ModelRepository
	recorder pool.UsageRecorder
	ollama   *ollamaChatFactory

	// mu guards health so one process shares cooldown state across calls.
	mu     sync.Mutex
	health pool.HealthStore
	// alerter 在 401/402 长冷却时推 IM 告警（未配置时为 noop）。
	alerter pool.Alerter
}

// ollamaChatFactory 是构造单个成员实例所需的最小依赖。
type ollamaChatFactory struct {
	newChat func(cfg *chat.ChatConfig) (chat.Chat, error)
}

// newChatPoolResolver builds the resolver. models/ollama/factory may be nil in
// tests that only exercise selection order.
func newChatPoolResolver(
	repo repository.ModelPoolRepository,
	models interfaces.ModelRepository,
	recorder pool.UsageRecorder,
	newChat func(cfg *chat.ChatConfig) (chat.Chat, error),
	health pool.HealthStore,
	alerter pool.Alerter,
) *chatPoolResolver {
	if health == nil {
		health = pool.NewMemoryHealth()
	}
	if alerter == nil {
		alerter = pool.NoopAlerter{}
	}
	r := &chatPoolResolver{
		repo: repo, models: models, recorder: recorder,
		mu:      sync.Mutex{},
		health:  health,
		alerter: alerter,
	}
	if newChat != nil {
		r.ollama = &ollamaChatFactory{newChat: newChat}
	}
	return r
}

// healthStore returns the process-wide cooldown store (single replica: memory;
// Redis wiring is a follow-up so Lite keeps working without Redis).
func (r *chatPoolResolver) healthStore() pool.HealthStore {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.health == nil {
		r.health = pool.NewMemoryHealth()
	}
	return r.health
}

// poolFor resolves which pool (if any) should serve a chat request.
//
// Returns (nil, "") when the caller should use the concrete model directly.
func (r *chatPoolResolver) poolFor(
	ctx context.Context, tenantID uint64, ref string,
) (*types.ModelPool, error) {
	if r.repo == nil {
		return nil, nil
	}
	if poolID := types.PoolIDFromRef(ref); poolID != "" {
		p, err := r.repo.Get(ctx, tenantID, poolID)
		if err != nil {
			return nil, fmt.Errorf("%w: pool %s", ErrModelPoolNotFound, poolID)
		}
		if !p.Enabled {
			return nil, fmt.Errorf("%w: pool %s is disabled", ErrModelPoolNotFound, poolID)
		}
		return p, nil
	}
	// 单模型引用是否让位给默认池，由调用方决定（见 preferDefaultPool）。
	// 默认策略：既然管理员显式配了该类型的默认池，就应当生效——否则
	// `selectChatModelID` 总会返回某个具体模型 ID，默认池永远走不到，
	// 池等于配了不生效（真机实测抓到）。
	if !preferDefaultPool(ctx) {
		return nil, nil
	}
	p, err := r.repo.GetDefault(ctx, tenantID, types.ModelTypeKnowledgeQA)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// chatForRef returns a chat.Chat for one model reference, wrapped in a pool when
// the reference resolves to one.
func (r *chatPoolResolver) chatForRef(
	ctx context.Context, tenantID uint64, ref string,
) (chat.Chat, error) {
	p, err := r.poolFor(ctx, tenantID, ref)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, nil // caller falls back to the direct single-model path
	}
	return r.buildPool(ctx, p)
}

// buildPool constructs the outermost FailoverChat with one chat instance per
// enabled member. Each member instance is built independently, so each keeps its
// own concurrency wrapper — the pool never shares a limit key.
func (r *chatPoolResolver) buildPool(ctx context.Context, p *types.ModelPool) (chat.Chat, error) {
	members, err := r.repo.Members(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, fmt.Errorf("%w: pool %s has no members", ErrModelPoolNotFound, p.ID)
	}
	if r.ollama == nil || r.models == nil {
		return nil, errors.New("model pool: member factory is not configured")
	}

	poolMembers := make([]pool.Member, 0, len(members))
	instances := make([]chat.Chat, 0, len(members))
	for _, member := range members {
		if !member.Enabled {
			continue
		}
		model, err := r.models.GetByID(ctx, p.TenantID, member.ModelID)
		if err != nil || model == nil {
			// A dangling member (soft-deleted model) must not break the whole
			// pool: skip it and let the remaining channels serve.
			logger.Warnf(ctx, "model pool %s: skip member %s (model unavailable)", p.ID, member.ModelID)
			continue
		}
		instance, err := r.ollama.newChat(chat.ConfigFromModel(model, "", ""))
		if err != nil {
			logger.Warnf(ctx, "model pool %s: skip member %s (%v)", p.ID, member.ModelID, err)
			continue
		}
		instances = append(instances, instance)
		poolMembers = append(poolMembers, pool.Member{
			ID:            model.ID,
			Name:          model.Name,
			Provider:      model.Parameters.Provider,
			UpstreamModel: model.EffectiveUpstreamModel(),
			Priority:      member.Priority,
			Weight:        member.Weight,
		})
	}
	if len(instances) == 0 {
		return nil, fmt.Errorf("%w: pool %s has no usable member", ErrModelPoolNotFound, p.ID)
	}

	scheduler := pool.NewScheduler(pool.Config{
		PoolID:           p.ID,
		PoolName:         p.Name,
		Members:          poolMembers,
		FailureThreshold: p.FailureThreshold,
		CooldownSeconds:  p.CooldownSeconds,
		Health:           r.healthStore(),
		Alerter:          r.alerter,
	})
	return pool.NewFailoverChat(scheduler, instances, r.recorder)
}

// preferDefaultPool 判断本次调用是否应让默认池接管单模型引用。
//
// 默认 true：只要该类型存在启用的默认池，就用池调度。设置
// `types.WithDirectModelPinning(ctx)` 可临时钉住单个渠道（排障用）。
func preferDefaultPool(ctx context.Context) bool {
	return !types.DirectModelPinningFromContext(ctx)
}

// ErrModelPoolNotFound is returned when a pool reference cannot be served.
var ErrModelPoolNotFound = errors.New("model pool not found")
