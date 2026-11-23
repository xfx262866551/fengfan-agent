package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务148/A74 缺口①：池内下沉计量（设计 §4.3 铁律 2 主通道）。
//
// 这组用例盯三件事：
//  1. 落库的是**真实成员**，不是 pool:<id>；
//  2. 写失败不影响调用方（统计是旁路，不能让用户看不到答案）；
//  3. 队列满时丢弃并计数，绝不阻塞。

type fakeUsageRepo struct {
	mu    sync.Mutex
	rows  []*types.LLMUsage
	err   error
	delay time.Duration
}

func (f *fakeUsageRepo) Create(_ context.Context, usage *types.LLMUsage) error {
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.rows = append(f.rows, usage)
	return nil
}

func (f *fakeUsageRepo) ListByTenant(context.Context, uint64, time.Time, time.Time, int) ([]*types.LLMUsage, error) {
	return nil, nil
}

func (f *fakeUsageRepo) AggregateByTenant(
	context.Context, uint64, time.Time, time.Time,
) (int64, int64, int64, error) {
	return 0, 0, 0, nil
}

func (f *fakeUsageRepo) AggregateByTenants(
	context.Context, []uint64, time.Time, time.Time,
) ([]interfaces.DepartmentUsage, error) {
	return nil, nil
}

func (f *fakeUsageRepo) snapshot() []*types.LLMUsage {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*types.LLMUsage, len(f.rows))
	copy(out, f.rows)
	return out
}

func usageCtx() context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "user-1")
	ctx = types.WithUsageScene(ctx, types.SceneChatRAG)
	return types.WithUsageAgent(ctx, "agent-1", "智能推理")
}

func TestPoolUsageRecorderWritesRealMemberNotPoolID(t *testing.T) {
	repo := &fakeUsageRepo{}
	rec := NewPoolUsageRecorder(repo, 8)
	defer rec.Close()

	rec.RecordUsage(usageCtx(), pool.UsageRecord{
		MemberID: "member-abc", MemberName: "火山-DS", Provider: "openai",
		UpstreamModel: "deepseek-chat", PoolID: "pool-1",
		FailoverFrom: "member-dead", Duration: 1200 * time.Millisecond,
		Usage: types.TokenUsage{PromptTokens: 11, CompletionTokens: 7},
	})
	// Close 会排空队列，因此这里能确定写入已完成。
	rec.Close()

	rows := repo.snapshot()
	require.Len(t, rows, 1)
	row := rows[0]
	assert.Equal(t, "member-abc", row.ModelID, "必须记真实成员 models.id")
	assert.NotContains(t, row.ModelID, "pool:", "严禁把池标识当模型")
	assert.Equal(t, "deepseek-chat", row.Model, "Model 是上游型号，不是渠道名")
	assert.Equal(t, "pool-1", row.PoolID)
	assert.Equal(t, "member-dead", row.FailoverFromModelID, "切备要能统计")
	assert.Equal(t, int64(11), row.InputTokens)
	assert.Equal(t, int64(7), row.OutputTokens)
	assert.Equal(t, int64(1200), row.DurationMS)
	assert.Equal(t, uint64(7), row.TenantID)
	assert.Equal(t, "user-1", row.UserID)
	assert.Equal(t, types.SceneChatRAG, row.Scene)
	assert.Equal(t, "agent-1", row.AgentID)
	assert.Equal(t, "智能推理", row.AgentName)
	assert.Equal(t, string(types.ModelTypeKnowledgeQA), row.ModelType)
}

func TestPoolUsageRecorderRecordsFailedAttemptsForVisibility(t *testing.T) {
	repo := &fakeUsageRepo{}
	rec := NewPoolUsageRecorder(repo, 8)

	// 主渠道 429 失败：虽然 tokens=0，仍要留一行，否则「主渠道一直限流」
	// 在报表上完全隐身。
	rec.RecordUsage(usageCtx(), pool.UsageRecord{
		MemberID: "member-dead", Provider: "openai", UpstreamModel: "deepseek-chat",
		PoolID: "pool-1", Err: errors.New("429 too many requests"),
	})
	rec.Close()

	rows := repo.snapshot()
	require.Len(t, rows, 1, "失败尝试也必须留痕")
	assert.Equal(t, "member-dead", rows[0].ModelID)
	assert.Zero(t, rows[0].InputTokens)
}

func TestPoolUsageRecorderNeverBlocksWhenRepoIsSlow(t *testing.T) {
	// 每次写 200ms；若 recorder 同步写，10 条就会阻塞 2 秒。
	repo := &fakeUsageRepo{delay: 200 * time.Millisecond}
	rec := NewPoolUsageRecorder(repo, 64)

	start := time.Now()
	for i := 0; i < 10; i++ {
		rec.RecordUsage(usageCtx(), pool.UsageRecord{
			MemberID: "m", Provider: "openai", UpstreamModel: "x",
			Usage: types.TokenUsage{TotalTokens: 1},
		})
	}
	elapsed := time.Since(start)
	assert.Less(t, elapsed, 100*time.Millisecond,
		"计量必须异步，不能拖慢对话首字（实测 %v）", elapsed)

	rec.Close()
	assert.Len(t, repo.snapshot(), 10, "异步不等于丢数据：关闭时应排空")
}

func TestPoolUsageRecorderDropsAndCountsWhenQueueFull(t *testing.T) {
	repo := &fakeUsageRepo{delay: 50 * time.Millisecond}
	rec := NewPoolUsageRecorder(repo, 2) // 极小队列，强制溢出

	for i := 0; i < 20; i++ {
		rec.RecordUsage(usageCtx(), pool.UsageRecord{
			MemberID: "m", Provider: "openai", UpstreamModel: "x",
			Usage: types.TokenUsage{TotalTokens: 1},
		})
	}
	assert.Greater(t, rec.Dropped(), int64(0), "队列满时必须丢弃并计数，而不是阻塞")
	rec.Close()
}

func TestPoolUsageRecorderSwallowsRepoErrors(t *testing.T) {
	repo := &fakeUsageRepo{err: errors.New("db is down")}
	rec := NewPoolUsageRecorder(repo, 4)

	// 不应 panic，也不应向调用方返回任何东西——统计失败不能影响回答。
	rec.RecordUsage(usageCtx(), pool.UsageRecord{
		MemberID: "m", Provider: "openai", UpstreamModel: "x",
		Usage: types.TokenUsage{TotalTokens: 1},
	})
	rec.Close()
	assert.Empty(t, repo.snapshot())
}

func TestPoolUsageRecorderSkipsWithoutTenant(t *testing.T) {
	repo := &fakeUsageRepo{}
	rec := NewPoolUsageRecorder(repo, 4)

	// 无租户 = 无法归属，写进去只会污染报表。
	rec.RecordUsage(context.Background(), pool.UsageRecord{MemberID: "m"})
	rec.Close()
	assert.Empty(t, repo.snapshot(), "缺少 tenant 的记录必须跳过")
}

func TestPoolUsageRecorderNilRepoIsSafe(t *testing.T) {
	rec := NewPoolUsageRecorder(nil, 4)
	rec.RecordUsage(usageCtx(), pool.UsageRecord{MemberID: "m"})
	rec.Close()
	assert.Zero(t, rec.Dropped())
}

type slowTenantCheckedPricing struct {
	mu       sync.Mutex
	calls    int
	tenantID uint64
	delay    time.Duration
	price    *types.ModelPricing
}

func (s *slowTenantCheckedPricing) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	if s.delay > 0 {
		time.Sleep(s.delay)
	}
	s.mu.Lock()
	s.calls++
	if tid, ok := types.TenantIDFromContext(ctx); ok {
		s.tenantID = tid
	}
	cp := *s.price
	s.mu.Unlock()
	return &types.Model{ID: id, Parameters: types.ModelParameters{Pricing: &cp}}, nil
}

func TestPoolUsageRecorderAsyncPricingDoesNotBlockAndCaches(t *testing.T) {
	repo := &fakeUsageRepo{}
	pricing := &slowTenantCheckedPricing{
		delay: 120 * time.Millisecond,
		price: &types.ModelPricing{InputPerMillion: 10, OutputPerMillion: 20},
	}
	rec := NewPoolUsageRecorder(repo, 16).WithPricingSource(pricing)

	start := time.Now()
	rec.RecordUsage(usageCtx(), pool.UsageRecord{
		MemberID: "m-slow", Provider: "openai", UpstreamModel: "gpt-4o",
		Usage: types.TokenUsage{PromptTokens: 1_000_000, CompletionTokens: 500_000},
	})
	assert.Less(t, time.Since(start), 50*time.Millisecond, "cache miss pricing lookup must happen in worker goroutine")

	// Wait for first row to be written so cache is warmed.
	require.Eventually(t, func() bool { return len(repo.snapshot()) == 1 }, 2*time.Second, 10*time.Millisecond)
	pricing.mu.Lock()
	assert.Equal(t, uint64(7), pricing.tenantID, "worker must propagate TenantIDContextKey for model lookup")
	assert.Equal(t, 1, pricing.calls)
	pricing.mu.Unlock()

	// Second call hits 30s TTL cache: PricingSource must not be hit again.
	rec.RecordUsage(usageCtx(), pool.UsageRecord{
		MemberID: "m-slow", Provider: "openai", UpstreamModel: "gpt-4o",
		Usage: types.TokenUsage{PromptTokens: 1_000_000, CompletionTokens: 500_000},
	})
	// Invalidate forces re-fetch on next call.
	rec.InvalidatePriceCache("m-slow")
	rec.RecordUsage(usageCtx(), pool.UsageRecord{
		MemberID: "m-slow", Provider: "openai", UpstreamModel: "gpt-4o",
		Usage: types.TokenUsage{PromptTokens: 1_000_000, CompletionTokens: 500_000},
	})
	rec.Close()

	rows := repo.snapshot()
	require.Len(t, rows, 3)
	for _, r := range rows {
		assert.Equal(t, int64(20_000_000), r.EstimatedCostMicros)
	}
	pricing.mu.Lock()
	assert.Equal(t, 2, pricing.calls)
	pricing.mu.Unlock()
}

func TestPoolUsageRecorderConcurrentCloseAndRecordUsageRaceFree(t *testing.T) {
	repo := &fakeUsageRepo{}
	pricing := &slowTenantCheckedPricing{price: &types.ModelPricing{InputPerMillion: 1}}
	rec := NewPoolUsageRecorder(repo, 32).WithPricingSource(pricing)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 30; j++ {
				rec.RecordUsage(usageCtx(), pool.UsageRecord{
					MemberID: "m-race", Provider: "openai", UpstreamModel: "x",
					Usage: types.TokenUsage{PromptTokens: 100},
				})
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(2 * time.Millisecond)
		rec.Close()
	}()
	wg.Wait()
}

func TestPoolUsageRecorderZerosCacheTokensOnError(t *testing.T) {
	repo := &fakeUsageRepo{}
	rec := NewPoolUsageRecorder(repo, 4)
	rec.RecordUsage(usageCtx(), pool.UsageRecord{
		MemberID: "m-err",
		Usage: types.TokenUsage{
			PromptTokens: 10, CompletionTokens: 5, CacheReadTokens: 20, CacheWriteTokens: 8,
		},
		Err: errors.New("upstream 429"),
	})
	rec.Close()

	rows := repo.snapshot()
	require.Len(t, rows, 1)
	assert.Zero(t, rows[0].InputTokens)
	assert.Zero(t, rows[0].OutputTokens)
	assert.Zero(t, rows[0].CacheReadTokens)
	assert.Zero(t, rows[0].CacheCreationTokens)
	assert.Zero(t, rows[0].EstimatedCostMicros)
}
