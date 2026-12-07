package service

import (
	"context"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 任务148/A74 缺口①：池内下沉计量（设计 §4.3 铁律 2 的**主通道**）。
//
// 为什么必须由池自己上报：调用方事后只能拿到 `chat.GetModelID()`，而池的实现
// 只能回答 `pool:<id>`——把它写进 llm_usage 等于把「哪个池」记成「哪个模型」。
// 唯一知道真实成员的地方是池内部刚选定并完成调用的那一刻。
//
// 可靠性契约（与任务 149 共用）：
//   - 写入异步、有界：计量永远不阻塞对话首字，也不无限堆积；
//   - `context.WithoutCancel`：用户断开连接后账仍要记完，否则请求一断就丢账；
//   - 失败只打警告：统计是旁路，它的失败不能让用户看不到答案。

// cachedPricing holds a short-lived model pricing entry so RecordUsage stays non-blocking.
type cachedPricing struct {
	pricing   *types.ModelPricing
	expiresAt time.Time
}

// poolUsageRecorder 把池的调用记录写进 llm_usage。
type poolUsageRecorder struct {
	repo interfaces.LLMUsageRepository
	// mu 保护 closed / models / queue 并发收尾，杜绝 RecordUsage 与 Close() 并发 send on closed channel panic。
	mu     sync.RWMutex
	closed bool
	// queue 有界：满了就丢弃并计数，绝不阻塞调用方。
	queue chan *types.LLMUsage
	wg    sync.WaitGroup
	// dropped 记录因队列满而丢弃的条数，供运维观测。
	dropped syncAtomicInt64
	// closeOnce 让 Close 幂等：优雅停机与测试的 defer 可能都调一次。
	closeOnce sync.Once
	// models 用于异步写协程兜底查单价并冻结成本（任务149）。nil 时成本恒为 0。
	models pricingSource
	// priceMu / priceCache 为 30s TTL 单价缓存，热路径零 DB 阻塞。
	priceMu    sync.RWMutex
	priceCache map[string]cachedPricing
	priceTTL   time.Duration
	// onRecorded 落库成功后异步通知 FinOps 预算缓存递增。
	onRecordedMu sync.RWMutex
	onRecorded   func(*types.LLMUsage)
}

// syncAtomicInt64 避免额外依赖，同时保持字段可读。
type syncAtomicInt64 struct {
	mu sync.Mutex
	v  int64
}

func (s *syncAtomicInt64) Add(delta int64) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.v += delta
	return s.v
}

func (s *syncAtomicInt64) Load() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.v
}

// NewPoolUsageRecorder builds the recorder and starts its single writer.
//
// buffer 为 0 时用默认 1024：够吸收一次高峰，又不会让内存随故障膨胀。
func NewPoolUsageRecorder(repo interfaces.LLMUsageRepository, buffer int) *poolUsageRecorder {
	if buffer <= 0 {
		buffer = 1024
	}
	r := &poolUsageRecorder{
		repo:       repo,
		queue:      make(chan *types.LLMUsage, buffer),
		priceCache: make(map[string]cachedPricing),
		priceTTL:   30 * time.Second,
	}
	if repo != nil {
		r.wg.Add(1)
		go r.run()
	}
	return r
}

// RecordUsage implements pool.UsageRecorder.
func (r *poolUsageRecorder) RecordUsage(ctx context.Context, rec pool.UsageRecord) {
	if r == nil || r.repo == nil {
		return
	}
	row := r.toRow(ctx, rec)
	if row == nil {
		return
	}
	// 热路径只查内存价格缓存，绝不阻塞在同步 DB 查询；缓存未命中交由异步写协程查价冻结。
	r.freezeCostFromCache(row)

	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return
	}
	select {
	case r.queue <- row:
	default:
		// 队列满 = 数据库跟不上；丢弃并计数，绝不阻塞对话。
		if n := r.dropped.Add(1); n == 1 || n%100 == 0 {
			logger.Warnf(ctx, "pool usage: queue full, dropped %d record(s) so far", n)
		}
	}
}

// toRow 把一次池调用转换成一行为 llm_usage。
//
// 失败尝试也记（Err != nil）：只有成功调用才计数会让「主渠道一直 429」在报表上
// 完全隐身——而这正是管理员最需要看到的信号。
func (r *poolUsageRecorder) toRow(ctx context.Context, rec pool.UsageRecord) *types.LLMUsage {
	tenantID, _ := types.TenantIDFromContext(ctx)
	if tenantID == 0 {
		return nil
	}
	userID, _ := types.UserIDFromContext(ctx)
	// 场景优先取上下文标注（Agent 多轮 / 出图 / 入库等各自标注），
	// 未标注时按「普通问答」处理。这是新记录唯一写 scene 的地方，
	// 保证枚举值只会是 types.AllScenes 里的标准值。
	scene := types.SceneFromContext(ctx)
	if scene == "" {
		scene = types.SceneChatRAG
	}
	sessionID, _ := types.SessionIDFromContext(ctx)
	reqID, _ := types.RequestIDFromContext(ctx)
	// 任务149：模型类型与单位数由上报方给出。聊天池不填 → KnowledgeQA + 0，
	// 与改动前完全一致；Embedding/Rerank/VLM/ASR 各填自己的类型与非 Token 单位。
	modelType := rec.ModelType
	if modelType == "" {
		modelType = types.ModelTypeKnowledgeQA
	}
	row := &types.LLMUsage{
		TenantID: tenantID,
		UserID:   truncateUsageBytes(userID, 64),
		// Provider / Model 是**真实成员**的值：渠道名不是上游模型名，
		// 所以 Model 用 UpstreamModel 而不是 MemberName。
		Provider:            rec.Provider,
		Model:               rec.UpstreamModel,
		InputTokens:         int64(rec.Usage.PromptTokens),
		OutputTokens:        int64(rec.Usage.CompletionTokens),
		CacheReadTokens:     int64(rec.Usage.CacheReadTokens),
		CacheCreationTokens: int64(rec.Usage.CacheWriteTokens),
		Scene:               scene,
		SessionID:           sessionID,
		RequestID:           truncateUsageBytes(reqID, 128),
		CreatedAt:           time.Now(),
		// 任务148 新增：真实成员归因（绝不含 pool:<id>）。
		ModelID:             rec.MemberID,
		ModelType:           string(modelType),
		PoolID:              rec.PoolID,
		FailoverFromModelID: rec.FailoverFrom,
		DurationMS:          rec.Duration.Milliseconds(),
		UnitCount:           rec.UnitCount,
		AgentID:             types.AgentIDFromContext(ctx),
		AgentName:           types.AgentNameFromContext(ctx),
		ReasoningEffort:     types.ReasoningEffortFromContext(ctx),
		ToolsUsed:           types.ToolsUsedFromContext(ctx),
	}
	if rec.Err != nil {
		// 失败尝试 tokens/cache/unit 均清零，但仍保留一行让故障率统计可见。
		row.OutputTokens = 0
		row.InputTokens = 0
		row.CacheReadTokens = 0
		row.CacheCreationTokens = 0
		row.UnitCount = 0
	}
	return row
}

// run 是唯一的写协程：串行写入避免并发灌库。
func (r *poolUsageRecorder) run() {
	defer r.wg.Done()
	for row := range r.queue {
		// 每行独立设置超时，单行慢写不拖住后续。
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		// CacheReadTokens/CacheCreationTokens 是 PromptTokens 的子集；在 InputTokens == 0
		// 时 EstimateCostMicros 的 clampCachedTokens 会将子集封顶归零，因此仅在
		// 存在可计费的基础用量（输入/输出/按量单位）时触发查价。
		if row.EstimatedCostMicros == 0 && (row.InputTokens > 0 || row.OutputTokens > 0 || row.UnitCount > 0) {
			lookupCtx := ctx
			if row.TenantID != 0 {
				lookupCtx = context.WithValue(ctx, types.TenantIDContextKey, row.TenantID)
			}
			r.freezeCostMicros(lookupCtx, r.pricingSource(), row)
		}
		row.UserID = truncateUsageBytes(row.UserID, 64)
		row.RequestID = truncateUsageBytes(row.RequestID, 128)
		if err := r.repo.Create(ctx, row); err != nil {
			logger.Warnf(ctx, "pool usage: write failed (member=%s): %v", row.ModelID, err)
		}
		r.onRecordedMu.RLock()
		cb := r.onRecorded
		r.onRecordedMu.RUnlock()
		if cb != nil {
			cb(row)
		}
		cancel()
	}
}

// SetOnRecorded attaches a callback invoked after a usage row is committed to DB.
func (r *poolUsageRecorder) SetOnRecorded(fn func(*types.LLMUsage)) {
	if r == nil {
		return
	}
	r.onRecordedMu.Lock()
	r.onRecorded = fn
	r.onRecordedMu.Unlock()
}

// Close 停止写协程并等待队列排空（测试与优雅停机用）。
func (r *poolUsageRecorder) Close() {
	if r == nil {
		return
	}
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		close(r.queue)
		r.mu.Unlock()
		r.wg.Wait()
	})
}

// Dropped reports how many rows were dropped because the queue was full.
func (r *poolUsageRecorder) Dropped() int64 {
	if r == nil {
		return 0
	}
	return r.dropped.Load()
}
