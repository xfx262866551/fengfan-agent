package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/asr"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/models/utils/ollama"
	"github.com/Tencent/WeKnora/internal/models/vlm"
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

	ollamaSvc *ollama.OllamaService
	pooler    embedding.EmbedderPooler
	credsFn   func(ctx context.Context, params *types.ModelParameters) (string, string)

	// mu guards health so one process shares cooldown state across calls.
	mu     sync.Mutex
	health pool.HealthStore
	// alerter 在 401/402/403 长冷却时推 IM 告警（未配置时为 noop）。
	alerter pool.Alerter
	// tenantGate 跨 GetChatModel 调用共享的租户公平调度令牌桶（#10）。
	tenantGate *pool.TenantGate
}

// ollamaChatFactory 是构造单个成员实例所需的最小依赖。
type ollamaChatFactory struct {
	newChat func(cfg *chat.ChatConfig) (chat.Chat, error)
}

func (r *chatPoolResolver) setFactories(
	ollamaSvc *ollama.OllamaService,
	pooler embedding.EmbedderPooler,
	credsFn func(ctx context.Context, params *types.ModelParameters) (string, string),
) {
	if r == nil {
		return
	}
	r.ollamaSvc = ollamaSvc
	r.pooler = pooler
	r.credsFn = credsFn
}

func (r *chatPoolResolver) creds(ctx context.Context, params *types.ModelParameters) (string, string) {
	if r != nil && r.credsFn != nil {
		return r.credsFn(ctx, params)
	}
	return "", ""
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
		mu:         sync.Mutex{},
		health:     health,
		alerter:    alerter,
		tenantGate: pool.NewTenantGateFromEnv(),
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

// poolFor resolves which pool (if any) should serve a KnowledgeQA request.
func (r *chatPoolResolver) poolFor(
	ctx context.Context, tenantID uint64, ref string,
) (*types.ModelPool, error) {
	return r.poolForType(ctx, tenantID, types.ModelTypeKnowledgeQA, ref)
}

// poolForType resolves which pool (if any) should serve a request of expectedType.
//
// Returns (nil, nil) when the caller should use the concrete single-model path.
func (r *chatPoolResolver) poolForType(
	ctx context.Context, tenantID uint64, expectedType types.ModelType, ref string,
) (*types.ModelPool, error) {
	if r == nil || r.repo == nil {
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
		if expectedType != "" && p.ModelType != expectedType {
			return nil, fmt.Errorf("%w: pool %s is type %s, want %s", ErrModelPoolNotFound, poolID, p.ModelType, expectedType)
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
	p, err := r.repo.GetDefault(ctx, tenantID, expectedType)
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
	p, err := r.poolForType(ctx, tenantID, types.ModelTypeKnowledgeQA, ref)
	if err != nil || p == nil {
		return nil, err
	}
	return r.buildPool(ctx, p)
}

func (r *chatPoolResolver) embedderForRef(
	ctx context.Context, scopeTenantID, altTenantID uint64, ref string,
) (embedding.Embedder, error) {
	p, err := r.poolForType(ctx, scopeTenantID, types.ModelTypeEmbedding, ref)
	if err != nil || p == nil {
		return nil, err
	}
	members, instances, modelsLoaded, err := buildPoolInstances(ctx, r, p, func(m *types.Model, appID, appSecret string) (embedding.Embedder, error) {
		return embedding.NewEmbedder(embedding.ConfigFromModel(m, appID, appSecret), r.pooler, r.ollamaSvc)
	})
	if err != nil {
		return nil, err
	}
	// 非 pool:<id> 引用仅当与默认向量池同家族/同维度时接管，避免不同 KB 向量空间错维。
	if !types.IsPoolRef(ref) && ref != "" && !r.embedderCompatibleWithPool(ctx, scopeTenantID, altTenantID, ref, modelsLoaded) {
		return nil, nil
	}
	return pool.NewFailoverEmbedder(r.newScheduler(p, members), instances, r.recorder, r.pooler)
}

func (r *chatPoolResolver) embedderCompatibleWithPool(
	ctx context.Context, scopeTenantID, altTenantID uint64, ref string, poolModels []*types.Model,
) bool {
	for _, pm := range poolModels {
		if pm != nil && pm.ID == ref {
			return true
		}
	}
	if r.models == nil {
		return true
	}
	target, err := r.models.GetByID(ctx, scopeTenantID, ref)
	if (err != nil || target == nil) && altTenantID != 0 && altTenantID != scopeTenantID {
		target, _ = r.models.GetByID(ctx, altTenantID, ref)
	}
	if target == nil {
		return true
	}
	targetUpstream := strings.TrimSpace(target.EffectiveUpstreamModel())
	targetDim := target.Parameters.EmbeddingParameters.Dimension
	for _, pm := range poolModels {
		if pm == nil {
			continue
		}
		if targetUpstream != "" && !strings.EqualFold(strings.TrimSpace(pm.EffectiveUpstreamModel()), targetUpstream) {
			continue
		}
		pmDim := pm.Parameters.EmbeddingParameters.Dimension
		if targetDim > 0 && pmDim > 0 && targetDim != pmDim {
			continue
		}
		return true
	}
	return false
}

func (r *chatPoolResolver) rerankerForRef(
	ctx context.Context, tenantID uint64, ref string,
) (rerank.Reranker, error) {
	p, err := r.poolForType(ctx, tenantID, types.ModelTypeRerank, ref)
	if err != nil || p == nil {
		return nil, err
	}
	members, instances, _, err := buildPoolInstances(ctx, r, p, func(m *types.Model, appID, appSecret string) (rerank.Reranker, error) {
		return rerank.NewReranker(rerank.ConfigFromModel(m, appID, appSecret))
	})
	if err != nil {
		return nil, err
	}
	return pool.NewFailoverReranker(r.newScheduler(p, members), instances, r.recorder)
}

func (r *chatPoolResolver) vlmForRef(
	ctx context.Context, tenantID uint64, ref string,
) (vlm.VLM, error) {
	p, err := r.poolForType(ctx, tenantID, types.ModelTypeVLLM, ref)
	if err != nil || p == nil {
		return nil, err
	}
	members, instances, _, err := buildPoolInstances(ctx, r, p, func(m *types.Model, appID, appSecret string) (vlm.VLM, error) {
		return vlm.NewVLM(vlm.ConfigFromModel(m, appID, appSecret), r.ollamaSvc)
	})
	if err != nil {
		return nil, err
	}
	return pool.NewFailoverVLM(r.newScheduler(p, members), instances, r.recorder)
}

func (r *chatPoolResolver) asrForRef(
	ctx context.Context, tenantID uint64, ref string,
) (asr.ASR, error) {
	p, err := r.poolForType(ctx, tenantID, types.ModelTypeASR, ref)
	if err != nil || p == nil {
		return nil, err
	}
	members, instances, _, err := buildPoolInstances(ctx, r, p, func(m *types.Model, _ string, _ string) (asr.ASR, error) {
		return asr.NewASR(asr.ConfigFromModel(m))
	})
	if err != nil {
		return nil, err
	}
	return pool.NewFailoverASR(r.newScheduler(p, members), instances, r.recorder)
}

func (r *chatPoolResolver) newScheduler(p *types.ModelPool, members []pool.Member) *pool.Scheduler {
	return pool.NewScheduler(pool.Config{
		PoolID:           p.ID,
		PoolName:         p.Name,
		Members:          members,
		FailureThreshold: p.FailureThreshold,
		CooldownSeconds:  p.CooldownSeconds,
		Health:           r.healthStore(),
		Alerter:          r.alerter,
	})
}

func buildPoolInstances[T any](
	ctx context.Context,
	r *chatPoolResolver,
	p *types.ModelPool,
	buildFn func(model *types.Model, appID, appSecret string) (T, error),
) ([]pool.Member, []T, []*types.Model, error) {
	members, err := r.repo.Members(ctx, p.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(members) == 0 {
		return nil, nil, nil, fmt.Errorf("%w: pool %s has no members", ErrModelPoolNotFound, p.ID)
	}
	if r.models == nil {
		return nil, nil, nil, errors.New("model pool: member factory is not configured")
	}

	poolMembers := make([]pool.Member, 0, len(members))
	instances := make([]T, 0, len(members))
	loadedModels := make([]*types.Model, 0, len(members))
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
		if p.ModelType != "" && model.Type != "" && model.Type != p.ModelType {
			logger.Warnf(ctx, "model pool %s: skip member %s (type %s != %s)", p.ID, member.ModelID, model.Type, p.ModelType)
			continue
		}
		appID, appSecret := r.creds(ctx, &model.Parameters)
		instance, err := buildFn(model, appID, appSecret)
		if err != nil {
			logger.Warnf(ctx, "model pool %s: skip member %s (%v)", p.ID, member.ModelID, err)
			continue
		}
		instances = append(instances, instance)
		loadedModels = append(loadedModels, model)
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
		return nil, nil, nil, fmt.Errorf("%w: pool %s has no usable member", ErrModelPoolNotFound, p.ID)
	}
	return poolMembers, instances, loadedModels, nil
}

// buildPool constructs the outermost FailoverChat with one chat instance per
// enabled member. Each member instance is built independently, so each keeps its
// own concurrency wrapper — the pool never shares a limit key.
func (r *chatPoolResolver) buildPool(ctx context.Context, p *types.ModelPool) (chat.Chat, error) {
	if r.ollama == nil && r.ollamaSvc == nil {
		return nil, errors.New("model pool: member factory is not configured")
	}
	poolMembers, instances, _, err := buildPoolInstances(ctx, r, p, func(model *types.Model, appID, appSecret string) (chat.Chat, error) {
		cfg := chat.ConfigFromModel(model, appID, appSecret)
		if r.ollama != nil && r.ollama.newChat != nil {
			return r.ollama.newChat(cfg)
		}
		return chat.NewChat(cfg, r.ollamaSvc)
	})
	if err != nil {
		return nil, err
	}
	fc, err := pool.NewFailoverChat(r.newScheduler(p, poolMembers), instances, r.recorder)
	if err != nil {
		return nil, err
	}
	return fc.WithTenantGate(r.tenantGate), nil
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
