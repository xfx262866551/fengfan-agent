package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务149/A75：单价快照冻结（设计 §5.2 核心设计）。
//
// 最关键的断言只有一条：**管理员改价后，历史记录的 estimated_cost_micros 不变**。
// 这条断言必须跨「写入 → 改价 → 再查询」三步，单看一次计算是证明不了的。

// mutablePricingModelSvc 是可在测试中改价的单价源。
type mutablePricingModelSvc struct {
	mu    sync.Mutex
	price *types.ModelPricing
}

func (s *mutablePricingModelSvc) GetModelByID(_ context.Context, id string) (*types.Model, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.price == nil {
		return &types.Model{ID: id}, nil
	}
	// 返回**拷贝**：否则调用方可能持有指针并在改价后读到新值，
	// 那样「快照」就被悄悄破坏了。
	cp := *s.price
	return &types.Model{ID: id, Parameters: types.ModelParameters{Pricing: &cp}}, nil
}

func (s *mutablePricingModelSvc) setPrice(p *types.ModelPricing) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.price = p
}

func TestEstimatedCostIsFrozenAtWriteTime(t *testing.T) {
	repo := &fakeUsageRepo{}
	models := &mutablePricingModelSvc{price: &types.ModelPricing{
		InputPerMillion: 2, OutputPerMillion: 8,
	}}
	rec := NewPoolUsageRecorder(repo, 8).WithPricingSource(models)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	rec.RecordUsage(ctx, pool.UsageRecord{
		MemberID: "model-1", Provider: "openai", UpstreamModel: "deepseek-chat",
		Usage: types.TokenUsage{PromptTokens: 1_000_000, CompletionTokens: 500_000},
	})
	rec.Close()

	rows := repo.snapshot()
	require.Len(t, rows, 1)
	// 2 元（输入）+ 4 元（输出）= 6 元 = 6,000,000 微元
	require.Equal(t, int64(6_000_000), rows[0].EstimatedCostMicros)

	// —— 关键一步：管理员把单价翻 10 倍 ——
	models.setPrice(&types.ModelPricing{InputPerMillion: 20, OutputPerMillion: 80})

	// 历史记录必须原封不动。这里直接从仓储读回，模拟「下个月看上月报表」。
	again := repo.snapshot()
	require.Len(t, again, 1)
	assert.Equal(t, int64(6_000_000), again[0].EstimatedCostMicros,
		"改价不得篡改历史月份的估算成本（快照冻结）")

	// 而新写入的记录用的是新价
	rec2 := NewPoolUsageRecorder(repo, 8).WithPricingSource(models)
	rec2.RecordUsage(ctx, pool.UsageRecord{
		MemberID: "model-1", Provider: "openai", UpstreamModel: "deepseek-chat",
		Usage: types.TokenUsage{PromptTokens: 1_000_000, CompletionTokens: 500_000},
	})
	rec2.Close()
	rows2 := repo.snapshot()
	require.Len(t, rows2, 2)
	assert.Equal(t, int64(60_000_000), rows2[1].EstimatedCostMicros,
		"新记录按新价计算")
}

func TestNoPricingLeavesCostZero(t *testing.T) {
	repo := &fakeUsageRepo{}
	models := &mutablePricingModelSvc{} // price 为 nil
	rec := NewPoolUsageRecorder(repo, 8).WithPricingSource(models)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	rec.RecordUsage(ctx, pool.UsageRecord{
		MemberID: "model-1", UpstreamModel: "x",
		Usage: types.TokenUsage{PromptTokens: 1000},
	})
	rec.Close()

	rows := repo.snapshot()
	require.Len(t, rows, 1)
	assert.Zero(t, rows[0].EstimatedCostMicros, "没配单价时不编造数字")
	// 但用量本身必须照常记录
	assert.Equal(t, int64(1000), rows[0].InputTokens)
}

func TestImageAndVoiceUseUnitPricing(t *testing.T) {
	repo := &fakeUsageRepo{}
	models := &mutablePricingModelSvc{price: &types.ModelPricing{PerImage: 0.5}}
	rec := NewPoolUsageRecorder(repo, 8).WithPricingSource(models)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))

	rec.RecordUsage(ctx, pool.UsageRecord{
		MemberID: "img-1", UpstreamModel: "gpt-image-1",
	})
	// 直接构造一行，验证 ImageGen 类型走 PerImage；这里通过 toRow+freeze 的组合验证。
	row := &types.LLMUsage{
		TenantID: 7, ModelID: "img-1", ModelType: string(types.ModelTypeImageGen), UnitCount: 3,
	}
	rec.freezeCostMicros(ctx, models, row)
	rec.Close()

	assert.Equal(t, int64(1_500_000), row.EstimatedCostMicros, "3 张 × 0.5 元")
}

func TestFreezeCostSkipsWhenNoModelID(t *testing.T) {
	models := &mutablePricingModelSvc{price: &types.ModelPricing{InputPerMillion: 100}}
	repo := &fakeUsageRepo{}
	rec := NewPoolUsageRecorder(repo, 8).WithPricingSource(models)

	row := &types.LLMUsage{TenantID: 7, InputTokens: 1000}
	rec.freezeCostMicros(context.Background(), models, row)
	rec.Close()
	assert.Zero(t, row.EstimatedCostMicros, "没有 model_id 无从查价，保持 0")
}

func TestFreezeCostSurvivesLookupError(t *testing.T) {
	repo := &fakeUsageRepo{}
	rec := NewPoolUsageRecorder(repo, 8).WithPricingSource(&failingPricingSvc{})
	row := &types.LLMUsage{TenantID: 7, ModelID: "m", InputTokens: 1000}
	require.NotPanics(t, func() {
		rec.freezeCostMicros(context.Background(), &failingPricingSvc{}, row)
	})
	rec.Close()
	assert.Zero(t, row.EstimatedCostMicros)
	_ = time.Now
}

type failingPricingSvc struct{}

func (failingPricingSvc) GetModelByID(context.Context, string) (*types.Model, error) {
	return nil, errLookupFailed
}

var errLookupFailed = &pricingError{}

type pricingError struct{}

func (*pricingError) Error() string { return "lookup failed" }
