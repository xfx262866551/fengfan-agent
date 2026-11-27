package service

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// 任务149/A75：单价快照冻结（设计 §5.2「关键设计：单价快照冻结」）。
//
// 为什么必须在**落库瞬间**算好存下：管理员以后调整模型单价时，历史月份的
// 报表不能跟着变。如果把「token 数 × 当前单价」放在查询时算，一次调价就会把
// 过去所有月份的估算成本全部改写——那样的报表无法用于任何环比/审计。
//
// 单位：微元（1 元 = 1,000,000 微元），用 int64 存整数，避免浮点累积误差。

// microsPerUnit 是 1 元对应的微元数。
const microsPerUnit = 1_000_000

// PricingSource 是计价所需的模型单价查询能力。
//
// 用窄接口而不是依赖整个 ModelService：这个函数在写入热路径上，只需要单价。
// 导出是为了让容器能在 ModelService 构造完成后再回填（避免 DI 图成环）。
type PricingSource interface {
	GetModelByID(ctx context.Context, id string) (*types.Model, error)
}

// pricingSource 是包内别名，保持既有调用点可读。
type pricingSource = PricingSource

// EstimateCostMicros 按落库瞬间的模型单价计算一次调用的估算成本（微元）。
//
// 规则：
//   - 模型没有配 price 或价格全为 0 时返回 0，**不编造数字**；
//   - token 类按每百万 token 单价折算，缓存读单独计价（通常更便宜）；
//   - 非 Token 计量（画图张数 / ASR 分钟）走 PerImage / PerMinute；
//   - 任何中间结果为负或溢出时返回 0（宁可没数字，也不给错数字）。
func EstimateCostMicros(
	price *types.ModelPricing, usage types.TokenUsage, unitCount int64, modelType types.ModelType,
) int64 {
	if price == nil {
		return 0
	}
	var total float64
	switch modelType {
	case types.ModelTypeImageGen:
		total = price.PerImage * float64(unitCount)
	case types.ModelTypeASR:
		// unitCount 对 ASR 是**秒数**，单价按分钟。
		total = price.PerMinute * float64(unitCount) / 60.0
	default:
		// usage.PromptTokens is normalized to total input tokens (including cached
		// read and cache write tokens), so subtract cached subsets before billing
		// uncached input tokens. Unset cache prices fall back to InputPerMillion.
		cachedRead := max(0, usage.CacheReadTokens)
		cachedWrite := max(0, usage.CacheWriteTokens)
		cachedRead, cachedWrite = clampCachedTokens(usage.PromptTokens, cachedRead, cachedWrite)
		uncached := max(0, usage.PromptTokens-cachedRead-cachedWrite)
		readPrice := price.CacheReadPerMillion
		if readPrice <= 0 {
			readPrice = price.InputPerMillion
		}
		writePrice := price.CacheWritePerMillion
		if writePrice <= 0 {
			writePrice = price.InputPerMillion
		}
		total = price.InputPerMillion*float64(uncached)/1e6 +
			readPrice*float64(cachedRead)/1e6 +
			writePrice*float64(cachedWrite)/1e6 +
			price.OutputPerMillion*float64(usage.CompletionTokens)/1e6
	}
	if total <= 0 {
		return 0
	}
	micros := int64(total * microsPerUnit)
	if micros < 0 {
		return 0
	}
	return micros
}

// clampCachedTokens 封顶保护：正常上游的 PromptTokens 已包含缓存读/写子集，
// 但异常上游可能把子集报得比总量还大（CacheRead+CacheWrite > PromptTokens）。
// 若照单全收，缓存价（往往高于缓存读、且 uncached 侧被挤成 0）会放大成本。
// 这里按缓存占比等比压缩两个子集，使它们的和恰好等于 PromptTokens；总量
// 缺失（PromptTokens <= 0）时子集一律归 0——宁可没数字，也不给错数字。
func clampCachedTokens(promptTokens, cachedRead, cachedWrite int) (int, int) {
	sum := cachedRead + cachedWrite
	if sum <= promptTokens {
		return cachedRead, cachedWrite
	}
	if promptTokens <= 0 {
		return 0, 0
	}
	scaledRead := cachedRead * promptTokens / sum
	return scaledRead, promptTokens - scaledRead
}

func cloneModelPricing(p *types.ModelPricing) *types.ModelPricing {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

func (r *poolUsageRecorder) cachedPricing(modelID string) (*types.ModelPricing, bool) {
	if r == nil || modelID == "" {
		return nil, false
	}
	now := time.Now()
	r.priceMu.RLock()
	entry, ok := r.priceCache[modelID]
	r.priceMu.RUnlock()
	if !ok || now.After(entry.expiresAt) {
		return nil, false
	}
	return cloneModelPricing(entry.pricing), true
}

func (r *poolUsageRecorder) setCachedPricing(modelID string, p *types.ModelPricing) {
	if r == nil || modelID == "" {
		return
	}
	ttl := r.priceTTL
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	r.priceMu.Lock()
	if r.priceCache == nil {
		r.priceCache = make(map[string]cachedPricing)
	}
	r.priceCache[modelID] = cachedPricing{
		pricing:   cloneModelPricing(p),
		expiresAt: time.Now().Add(ttl),
	}
	r.priceMu.Unlock()
}

// InvalidatePriceCache drops cached pricing for one model (or all when modelID == "").
func (r *poolUsageRecorder) InvalidatePriceCache(modelID string) {
	if r == nil {
		return
	}
	r.priceMu.Lock()
	if modelID == "" {
		clear(r.priceCache)
	} else {
		delete(r.priceCache, modelID)
	}
	r.priceMu.Unlock()
}

func (r *poolUsageRecorder) freezeCostFromCache(row *types.LLMUsage) {
	if r == nil || row == nil || row.ModelID == "" {
		return
	}
	if row.InputTokens == 0 && row.OutputTokens == 0 && row.CacheReadTokens == 0 && row.CacheCreationTokens == 0 && row.UnitCount == 0 {
		return
	}
	pricing, ok := r.cachedPricing(row.ModelID)
	if !ok || pricing == nil {
		return
	}
	usage := types.TokenUsage{
		PromptTokens:     int(row.InputTokens),
		CompletionTokens: int(row.OutputTokens),
		CacheReadTokens:  int(row.CacheReadTokens),
		CacheWriteTokens: int(row.CacheCreationTokens),
	}
	row.EstimatedCostMicros = EstimateCostMicros(pricing, usage, row.UnitCount, types.ModelType(row.ModelType))
}

// freezeCostMicros 查模型单价并把成本冻结进行内（先读缓存，未命中再查 PricingSource）。
//
// 查不到模型 / 没有单价时保持 0——这一行仍然是有效的用量记录，只是没有金额。
func (r *poolUsageRecorder) freezeCostMicros(ctx context.Context, models pricingSource, row *types.LLMUsage) {
	if row == nil || row.ModelID == "" {
		return
	}
	pricing, hit := r.cachedPricing(row.ModelID)
	if !hit {
		if models == nil {
			return
		}
		model, err := models.GetModelByID(ctx, row.ModelID)
		if err != nil || model == nil {
			return
		}
		pricing = model.Parameters.Pricing
		r.setCachedPricing(row.ModelID, pricing)
	}
	if pricing == nil {
		return
	}
	usage := types.TokenUsage{
		PromptTokens:     int(row.InputTokens),
		CompletionTokens: int(row.OutputTokens),
		CacheReadTokens:  int(row.CacheReadTokens),
		CacheWriteTokens: int(row.CacheCreationTokens),
	}
	row.EstimatedCostMicros = EstimateCostMicros(
		pricing, usage, row.UnitCount, types.ModelType(row.ModelType))
}

// WithPricingSource 注入单价查询能力（容器装配时调用）。
func (r *poolUsageRecorder) WithPricingSource(models pricingSource) *poolUsageRecorder {
	if r == nil {
		return r
	}
	r.mu.Lock()
	r.models = models
	r.mu.Unlock()
	return r
}

func (r *poolUsageRecorder) pricingSource() pricingSource {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.models
}
