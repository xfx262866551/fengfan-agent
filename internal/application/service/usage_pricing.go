package service

import (
	"context"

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
		total = price.InputPerMillion*float64(usage.PromptTokens)/1e6 +
			price.OutputPerMillion*float64(usage.CompletionTokens)/1e6 +
			price.CacheReadPerMillion*float64(usage.CacheReadTokens)/1e6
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

// freezeCostMicros 查模型单价并把成本冻结进行内。
//
// 查不到模型 / 没有单价时保持 0——这一行仍然是有效的用量记录，只是没有金额。
func (r *poolUsageRecorder) freezeCostMicros(ctx context.Context, models pricingSource, row *types.LLMUsage) {
	if models == nil || row == nil || row.ModelID == "" {
		return
	}
	model, err := models.GetModelByID(ctx, row.ModelID)
	if err != nil || model == nil || model.Parameters.Pricing == nil {
		return
	}
	usage := types.TokenUsage{
		PromptTokens:     int(row.InputTokens),
		CompletionTokens: int(row.OutputTokens),
		CacheReadTokens:  int(row.CacheReadTokens),
		CacheWriteTokens: int(row.CacheCreationTokens),
	}
	row.EstimatedCostMicros = EstimateCostMicros(
		model.Parameters.Pricing, usage, row.UnitCount, types.ModelType(row.ModelType))
}

// WithPricingSource 注入单价查询能力（容器装配时调用）。
func (r *poolUsageRecorder) WithPricingSource(models pricingSource) *poolUsageRecorder {
	if r == nil {
		return r
	}
	r.models = models
	return r
}
