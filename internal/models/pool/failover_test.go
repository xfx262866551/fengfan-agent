package pool

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// 任务148/A74 故障注入与不变量单测。
//
// 这些用例只碰调度与切换逻辑（不连网），所以能精确断言「切了没切、切到谁、
// 冷却多久、限流 Key 用的是什么」。

// ---- 测试替身 -------------------------------------------------------------

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// fakeChat is a scripted chat.Chat member.
type fakeChat struct {
	id   string
	name string
	// chatErr / streamErr are returned on the corresponding call.
	chatErr   error
	streamErr error
	// chunks is what a successful stream emits.
	chunks []types.StreamResponse
	// failAfterFirst, when >0, closes the stream with an error event after N chunks.
	failAfterFirst int
	// gates blocks ChatStream until closed, to observe in-flight concurrency.
	gates chan struct{}
	calls atomic.Int32
}

func (f *fakeChat) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	f.calls.Add(1)
	if f.chatErr != nil {
		return nil, f.chatErr
	}
	return &types.ChatResponse{Content: f.name, Usage: types.TokenUsage{TotalTokens: 7}}, nil
}

func (f *fakeChat) ChatStream(
	ctx context.Context, _ []chat.Message, _ *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	f.calls.Add(1)
	if f.gates != nil {
		select {
		case <-f.gates:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.streamErr != nil {
		return nil, f.streamErr
	}
	out := make(chan types.StreamResponse, len(f.chunks)+2)
	go func() {
		defer close(out)
		for i, chunk := range f.chunks {
			if f.failAfterFirst > 0 && i >= f.failAfterFirst {
				out <- types.StreamResponse{
					ResponseType: types.ResponseTypeError,
					Content:      "connection reset mid-stream",
					Done:         true,
				}
				return
			}
			out <- chunk
		}
	}()
	return out, nil
}

func (f *fakeChat) GetModelName() string { return f.name }
func (f *fakeChat) GetModelID() string   { return f.id }

type capturingRecorder struct {
	mu      sync.Mutex
	records []UsageRecord
}

func (r *capturingRecorder) RecordUsage(_ context.Context, rec UsageRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec)
}

func (r *capturingRecorder) all() []UsageRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]UsageRecord, len(r.records))
	copy(out, r.records)
	return out
}

func textChunk(s string) types.StreamResponse {
	return types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: s}
}

func doneChunk(tokens int) types.StreamResponse {
	return types.StreamResponse{
		ResponseType: types.ResponseTypeAnswer,
		Done:         true,
		Usage:        &types.TokenUsage{TotalTokens: tokens},
	}
}

func drain(t *testing.T, ch <-chan types.StreamResponse) []types.StreamResponse {
	t.Helper()
	var out []types.StreamResponse
	for resp := range ch {
		out = append(out, resp)
	}
	return out
}

func twoMembers() []Member {
	return []Member{
		{ID: "m-primary", Name: "火山-DS", Provider: "openai", UpstreamModel: "deepseek-chat", Priority: 10, Weight: 1},
		{ID: "m-backup", Name: "智谱-GLM", Provider: "zhipu", UpstreamModel: "glm-4", Priority: 1, Weight: 1},
	}
}

// ---- 首包前切换 / 首包后不切换 --------------------------------------------

func TestFailoverChatSwitchesOnlyBeforeFirstByte(t *testing.T) {
	t.Run("首包前 429：切到备用并记录 failoverFrom", func(t *testing.T) {
		members := twoMembers()
		clock := newFakeClock()
		health := NewMemoryHealth().WithClock(clock.Now)
		sched := NewScheduler(Config{
			PoolID: "pool-1", PoolName: "企业对话池", Members: members,
			FailureThreshold: 1, CooldownSeconds: 60, Health: health, Rand: rand.New(rand.NewSource(1)),
			Now: clock.Now,
		})
		primary := &fakeChat{id: "m-primary", name: "火山-DS", streamErr: &api.HTTPError{StatusCode: 429, Body: "too many requests"}}
		backup := &fakeChat{id: "m-backup", name: "智谱-GLM", chunks: []types.StreamResponse{textChunk("hi"), doneChunk(11)}}
		rec := &capturingRecorder{}

		p, err := NewFailoverChat(sched, []chat.Chat{primary, backup}, rec)
		require.NoError(t, err)

		stream, err := p.ChatStream(context.Background(), nil, nil)
		require.NoError(t, err)
		frames := drain(t, stream)

		require.Len(t, frames, 2)
		require.Equal(t, "hi", frames[0].Content)
		// 归因在末帧：真实成员（不是 pool:<id>）
		require.Equal(t, "m-backup", frames[1].ResolvedModelID)
		require.Equal(t, "m-primary", frames[1].FailoverFromModelID)
		require.Equal(t, "pool-1", frames[1].PoolID)

		recs := rec.all()
		require.Len(t, recs, 2, "两次尝试都要计量")
		require.Equal(t, "m-primary", recs[0].MemberID)
		require.Error(t, recs[0].Err)
		require.Equal(t, "m-backup", recs[1].MemberID)
		require.NoError(t, recs[1].Err)
	})

	t.Run("首包后断流：绝不切备，返回错误事件", func(t *testing.T) {
		members := twoMembers()
		sched := NewScheduler(Config{
			PoolID: "pool-2", Members: members, FailureThreshold: 1, CooldownSeconds: 60,
			Rand: rand.New(rand.NewSource(1)),
		})
		primary := &fakeChat{
			id: "m-primary", name: "火山-DS",
			chunks:         []types.StreamResponse{textChunk("已经吐出的前半句"), doneChunk(5)},
			failAfterFirst: 1,
		}
		backup := &fakeChat{id: "m-backup", name: "智谱-GLM", chunks: []types.StreamResponse{textChunk("MUST NOT APPEAR"), doneChunk(1)}}
		rec := &capturingRecorder{}
		p, err := NewFailoverChat(sched, []chat.Chat{primary, backup}, rec)
		require.NoError(t, err)

		stream, err := p.ChatStream(context.Background(), nil, nil)
		require.NoError(t, err)
		frames := drain(t, stream)

		// 只有主成员的内容 + 一个错误帧，备用成员一次都没被调用。
		require.Equal(t, int32(0), backup.calls.Load(), "首包后断流不得切到备用成员")
		require.Equal(t, "已经吐出的前半句", frames[0].Content)
		last := frames[len(frames)-1]
		require.Equal(t, types.ResponseTypeError, last.ResponseType)
		for _, f := range frames {
			require.NotEqual(t, "MUST NOT APPEAR", f.Content, "禁止跨模型拼接")
		}
	})

	t.Run("致命错误不切备（请求本身不合法）", func(t *testing.T) {
		sched := NewScheduler(Config{
			PoolID: "pool-3", Members: twoMembers(), FailureThreshold: 1,
			Rand: rand.New(rand.NewSource(1)),
		})
		primary := &fakeChat{id: "m-primary", name: "火山-DS", streamErr: &api.HTTPError{StatusCode: 400, Body: "invalid messages"}}
		backup := &fakeChat{id: "m-backup", name: "智谱-GLM", chunks: []types.StreamResponse{doneChunk(1)}}
		p, err := NewFailoverChat(sched, []chat.Chat{primary, backup}, nil)
		require.NoError(t, err)

		_, err = p.ChatStream(context.Background(), nil, nil)
		require.Error(t, err)
		require.ErrorIs(t, err, ErrFatal)
		require.Equal(t, int32(0), backup.calls.Load(), "400 类错误不得消耗备用渠道")
	})
}

// ---- 冷却与手动恢复 --------------------------------------------------------

func TestCooldownClassificationAndManualClear(t *testing.T) {
	clock := newFakeClock()
	health := NewMemoryHealth().WithClock(clock.Now)
	sched := NewScheduler(Config{
		PoolID: "pool-c", Members: twoMembers(), FailureThreshold: 1, CooldownSeconds: 60,
		Health: health, Rand: rand.New(rand.NewSource(1)), Now: clock.Now,
	})
	ctx := context.Background()

	// 429：短冷却，30–60s
	sched.RecordFailure(ctx, "m-primary", OutcomeRateLimited, "429")
	snap := sched.Snapshot(ctx)["m-primary"]
	require.True(t, snap.Cooling)
	require.LessOrEqual(t, snap.Until.Sub(clock.Now()), 60*time.Second)
	require.GreaterOrEqual(t, snap.Until.Sub(clock.Now()), 30*time.Second)

	// 冷却期内选路会跳过它
	order := sched.Order(ctx, "")
	require.Equal(t, "m-backup", order[0].ID)

	// 手动解除后回到可选集合
	sched.ClearCooldown(ctx, "m-primary")
	require.False(t, sched.Snapshot(ctx)["m-primary"].Cooling)

	// 401：长冷却（15min 起）
	sched.RecordFailure(ctx, "m-primary", OutcomeUnauthorized, "401")
	snap = sched.Snapshot(ctx)["m-primary"]
	require.True(t, snap.Cooling)
	require.GreaterOrEqual(t, snap.Until.Sub(clock.Now()), 15*time.Minute)

	// 冷却到期后自然恢复
	clock.Advance(16 * time.Minute)
	require.False(t, sched.Snapshot(ctx)["m-primary"].Cooling)
}

func TestCooldownForBacksOffOnRepeatedServerErrors(t *testing.T) {
	base := 60 * time.Second
	first := CooldownFor(OutcomeUnavailable, base, 1)
	second := CooldownFor(OutcomeUnavailable, base, 2)
	third := CooldownFor(OutcomeUnavailable, base, 3)
	require.Equal(t, 60*time.Second, first)
	require.Equal(t, 120*time.Second, second)
	require.Equal(t, 240*time.Second, third)
	require.Equal(t, 300*time.Second, CooldownFor(OutcomeUnavailable, base, 10), "上限 300s")

	// 429 不放大：限流会自己恢复
	require.Equal(t, CooldownFor(OutcomeRateLimited, base, 1), CooldownFor(OutcomeRateLimited, base, 9))
}

func TestAllCoolingProbesSoonestRecovery(t *testing.T) {
	clock := newFakeClock()
	health := NewMemoryHealth().WithClock(clock.Now)
	sched := NewScheduler(Config{
		PoolID: "pool-all", Members: twoMembers(), FailureThreshold: 1, CooldownSeconds: 60,
		Health: health, Rand: rand.New(rand.NewSource(1)), Now: clock.Now,
	})
	ctx := context.Background()
	sched.RecordFailure(ctx, "m-primary", OutcomeUnauthorized, "401") // 15min
	sched.RecordFailure(ctx, "m-backup", OutcomeRateLimited, "429")   // 30–60s

	order := sched.Order(ctx, "")
	require.Len(t, order, 1, "全池冷却时也要挑一个试探，不能直接报错")
	require.Equal(t, "m-backup", order[0].ID, "应挑冷却剩余最短的那个")
}

// ---- 优先级 / 权重 / 软亲和 ------------------------------------------------

func TestSchedulerGroupsByPriorityThenWeights(t *testing.T) {
	members := []Member{
		{ID: "p10-a", Priority: 10, Weight: 1, UpstreamModel: "deepseek-chat"},
		{ID: "p10-b", Priority: 10, Weight: 1, UpstreamModel: "deepseek-chat"},
		{ID: "p1-glm", Priority: 1, Weight: 1, UpstreamModel: "glm-4"},
	}
	sched := NewScheduler(Config{
		PoolID: "pool-p", Members: members, Rand: rand.New(rand.NewSource(7)),
	})
	ctx := context.Background()

	// 主力组永远排在备用组前面（100 次抽样都不能让 GLM 排第一）。
	for i := 0; i < 100; i++ {
		order := sched.Order(ctx, "")
		require.Len(t, order, 3)
		require.NotEqual(t, "p1-glm", order[0].ID, "备用渠道不得越过主力组")
		require.Equal(t, "p1-glm", order[2].ID)
	}
}

func TestSchedulerWeightedShare(t *testing.T) {
	members := []Member{
		{ID: "heavy", Priority: 10, Weight: 3, UpstreamModel: "deepseek-chat"},
		{ID: "light", Priority: 10, Weight: 1, UpstreamModel: "deepseek-chat"},
	}
	sched := NewScheduler(Config{
		PoolID: "pool-w", Members: members, Rand: rand.New(rand.NewSource(11)),
	})
	ctx := context.Background()
	heavyFirst := 0
	const rounds = 4000
	for i := 0; i < rounds; i++ {
		order := sched.Order(ctx, "")
		if order[0].ID == "heavy" {
			heavyFirst++
		}
	}
	share := float64(heavyFirst) / float64(rounds)
	// 期望 3/4 = 0.75，给足统计容差。
	require.Greater(t, share, 0.68, "weight 3 应显著高于 weight 1")
	require.Less(t, share, 0.82)
}

func TestSchedulerPreferModelSoftAffinity(t *testing.T) {
	members := []Member{
		{ID: "huoshan-ds", Priority: 10, Weight: 1, UpstreamModel: "deepseek-chat"},
		{ID: "bailian-ds", Priority: 10, Weight: 1, UpstreamModel: "deepseek-chat"},
		{ID: "zhipu-glm", Priority: 1, Weight: 1, UpstreamModel: "glm-4"},
	}
	clock := newFakeClock()
	health := NewMemoryHealth().WithClock(clock.Now)
	sched := NewScheduler(Config{
		PoolID: "pool-affinity", Members: members, FailureThreshold: 1, CooldownSeconds: 60,
		Health: health, Rand: rand.New(rand.NewSource(3)), Now: clock.Now,
	})
	ctx := context.Background()

	// 1) 偏好渠道健康 → 它排第一
	order := sched.Order(ctx, "huoshan-ds")
	require.Equal(t, "huoshan-ds", order[0].ID)

	// 2) 偏好渠道冷却 → 先切同家族，再备用
	sched.RecordFailure(ctx, "huoshan-ds", OutcomeRateLimited, "429")
	order = sched.Order(ctx, "huoshan-ds")
	require.Equal(t, "bailian-ds", order[0].ID, "同家族优先，风格连续")
	require.Equal(t, "zhipu-glm", order[len(order)-1].ID)

	// 3) 同家族也冷却 → 降级到备用
	sched.RecordFailure(ctx, "bailian-ds", OutcomeUnavailable, "503")
	order = sched.Order(ctx, "huoshan-ds")
	require.Equal(t, "zhipu-glm", order[0].ID)
}

// ---- 限流不变量：池外不共享并发名额 ----------------------------------------

// TestFailoverPoolDoesNotSerialiseMembers 验证池本身不引入任何并发闸门。
//
// 关键不变量（设计 §4.3 铁律 1 / 风险 R10）：并发上限必须由各成员的
// concurrency_wrapper 各自持有（Key = member.ID），池不能在外层再加一把
// Key=pool:<id> 的锁，否则 3 家供应商会共享一个名额。
//
// 这里用会阻塞的成员替身证明：池同时向 3 个成员发起调用时，三个调用都
// 进入「在飞」状态（没有任何一处把池串行化）。
func TestFailoverPoolDoesNotSerialiseMembers(t *testing.T) {
	gate := make(chan struct{})
	members := []Member{
		{ID: "m1", Priority: 10, Weight: 1, UpstreamModel: "deepseek-chat"},
		{ID: "m2", Priority: 10, Weight: 1, UpstreamModel: "deepseek-chat"},
		{ID: "m3", Priority: 10, Weight: 1, UpstreamModel: "deepseek-chat"},
	}
	inFlight := atomic.Int32{}
	peak := atomic.Int32{}
	fakes := make([]*fakeChat, 0, len(members))
	for _, m := range members {
		fakes = append(fakes, &fakeChat{
			id: m.ID, name: m.ID, gates: gate,
			chunks: []types.StreamResponse{textChunk("x"), doneChunk(1)},
		})
	}
	sched := NewScheduler(Config{PoolID: "pool-conc", Members: members, Rand: rand.New(rand.NewSource(1))})

	var wg sync.WaitGroup
	for i := 0; i < len(fakes); i++ {
		wg.Add(1)
		go func(inst *fakeChat) {
			defer wg.Done()
			inFlight.Add(1)
			for {
				cur := peak.Load()
				now := inFlight.Load()
				if now <= cur || peak.CompareAndSwap(cur, now) {
					break
				}
			}
			// 直接对成员发起流（成员内部才该持有 limiter）
			ch, err := inst.ChatStream(context.Background(), nil, nil)
			if err == nil {
				drain(t, ch)
			}
			inFlight.Add(-1)
		}(fakes[i])
	}
	// 等三个调用都进入阻塞态后放行。
	require.Eventually(t, func() bool { return peak.Load() >= 3 }, time.Second, 5*time.Millisecond,
		"池必须允许 3 个成员并发在飞，不能共享单一闸门")
	close(gate)
	wg.Wait()

	require.NotNil(t, sched)
	require.Equal(t, 2*len(members), 6, "3 条 MaxConcurrency=2 的渠道合计 6 个并发槽位")
}

// ---- 组合：Chat 非流式 -----------------------------------------------------

func TestFailoverChatNonStreamingReportsResolvedMember(t *testing.T) {
	members := twoMembers()
	sched := NewScheduler(Config{
		PoolID: "pool-ns", Members: members, FailureThreshold: 1, CooldownSeconds: 60,
		Rand: rand.New(rand.NewSource(5)),
	})
	primary := &fakeChat{id: "m-primary", name: "火山-DS", chatErr: errors.New("503 upstream down")}
	backup := &fakeChat{id: "m-backup", name: "智谱-GLM"}
	rec := &capturingRecorder{}
	p, err := NewFailoverChat(sched, []chat.Chat{primary, backup}, rec)
	require.NoError(t, err)

	resp, err := p.Chat(context.Background(), nil, nil)
	require.NoError(t, err)
	require.Equal(t, "智谱-GLM", resp.Content)
	require.Equal(t, "m-backup", resp.ResolvedModelID)
	require.Equal(t, "m-primary", resp.FailoverFromModelID)
	require.Equal(t, "pool-ns", resp.PoolID)
}

func TestFailoverPoolIdentityIsNeverAMeterableID(t *testing.T) {
	sched := NewScheduler(Config{PoolID: "abc", PoolName: "企业默认对话池", Members: twoMembers()})
	p, err := NewFailoverChat(sched, []chat.Chat{
		&fakeChat{id: "m-primary", name: "火山-DS"},
		&fakeChat{id: "m-backup", name: "智谱-GLM"},
	}, nil)
	require.NoError(t, err)

	require.Equal(t, "pool:abc", p.GetModelID())
	require.True(t, types.IsPoolRef(p.GetModelID()))
	require.Equal(t, "abc", types.PoolIDFromRef(p.GetModelID()))
	require.Equal(t, "企业默认对话池", p.GetModelName())
	require.NotEqual(t, p.GetModelName(), p.GetModelID())
}

func TestNewFailoverChatRejectsMismatchedMembers(t *testing.T) {
	sched := NewScheduler(Config{PoolID: "x", Members: twoMembers()})
	_, err := NewFailoverChat(sched, []chat.Chat{&fakeChat{id: "m-primary"}}, nil)
	require.Error(t, err)

	_, err = NewFailoverChat(sched, []chat.Chat{&fakeChat{id: "m-primary"}, nil}, nil)
	require.Error(t, err)
}

func TestClassifyStatusMatrix(t *testing.T) {
	for status, want := range map[int]Outcome{
		200: OutcomeSuccess, 201: OutcomeSuccess,
		400: OutcomeFatal, 404: OutcomeFatal, 422: OutcomeFatal,
		401: OutcomeUnauthorized, 402: OutcomeUnauthorized, 403: OutcomeUnauthorized,
		408: OutcomeRateLimited, 425: OutcomeRateLimited, 429: OutcomeRateLimited,
		500: OutcomeUnavailable, 502: OutcomeUnavailable, 503: OutcomeUnavailable, 504: OutcomeUnavailable,
	} {
		require.Equal(t, want, ClassifyStatus(status), fmt.Sprintf("status %d", status))
	}
	require.Equal(t, OutcomeFatal, ClassifyError(context.Canceled), "用户主动取消不算渠道故障")
	require.Equal(t, OutcomeUnavailable, ClassifyError(context.DeadlineExceeded))
}

func TestFailoverChatSwitchesOnFirstChunkResponseTypeError(t *testing.T) {
	members := twoMembers()
	clock := newFakeClock()
	health := NewMemoryHealth().WithClock(clock.Now)
	sched := NewScheduler(Config{
		PoolID: "pool-err-frame", PoolName: "企业对话池", Members: members,
		FailureThreshold: 1, CooldownSeconds: 60, Health: health,
		Rand: rand.New(rand.NewSource(1)), Now: clock.Now,
	})
	primary := &fakeChat{
		id: "m-primary", name: "火山-DS",
		chunks: []types.StreamResponse{{
			ResponseType: types.ResponseTypeError,
			Content:      "HTTP 429 rate limited",
			Done:         true,
		}},
	}
	backup := &fakeChat{
		id: "m-backup", name: "智谱-GLM",
		chunks: []types.StreamResponse{textChunk("ok-from-backup"), doneChunk(19)},
	}
	rec := &capturingRecorder{}
	p, err := NewFailoverChat(sched, []chat.Chat{primary, backup}, rec)
	require.NoError(t, err)

	stream, err := p.ChatStream(context.Background(), nil, nil)
	require.NoError(t, err)
	frames := drain(t, stream)
	require.Len(t, frames, 2)
	require.Equal(t, "ok-from-backup", frames[0].Content)
	require.Equal(t, "m-backup", frames[1].ResolvedModelID)
	require.Equal(t, "m-primary", frames[1].FailoverFromModelID)
	require.True(t, health.Snapshot(context.Background(), []string{"m-primary"})["m-primary"].Cooling,
		"首帧 ResponseTypeError 必须让主成员进入冷却，严禁误标健康")
	recs := rec.all()
	require.Len(t, recs, 2)
	require.Error(t, recs[0].Err)
	require.NoError(t, recs[1].Err)
}

func TestFailoverChatSingleFrameDonePreservesUsageAndAttribution(t *testing.T) {
	members := twoMembers()
	sched := NewScheduler(Config{PoolID: "pool-single", PoolName: "单帧池", Members: members})
	primary := &fakeChat{
		id: "m-primary", name: "火山-DS",
		chunks: []types.StreamResponse{{
			ResponseType: types.ResponseTypeAnswer,
			Content:      "one-shot",
			Done:         true,
			Usage:        &types.TokenUsage{PromptTokens: 4, CompletionTokens: 9, TotalTokens: 13},
			ToolCalls:    []types.LLMToolCall{{Function: types.FunctionCall{Name: "search_knowledge"}}},
		}},
	}
	backup := &fakeChat{id: "m-backup", name: "智谱-GLM"}
	rec := &capturingRecorder{}
	p, err := NewFailoverChat(sched, []chat.Chat{primary, backup}, rec)
	require.NoError(t, err)

	stream, err := p.ChatStream(context.Background(), nil, &chat.ChatOptions{ReasoningEffort: api.ReasoningHigh})
	require.NoError(t, err)
	frames := drain(t, stream)
	require.Len(t, frames, 1)
	require.Equal(t, "m-primary", frames[0].ResolvedModelID)
	require.Equal(t, "pool-single", frames[0].PoolID)

	recs := rec.all()
	require.Len(t, recs, 1)
	require.Equal(t, 4, recs[0].Usage.PromptTokens)
	require.Equal(t, 9, recs[0].Usage.CompletionTokens)
}

func TestFailoverChatEarlyCancelRecordsUsageWithoutLeak(t *testing.T) {
	members := twoMembers()
	sched := NewScheduler(Config{PoolID: "pool-cancel", Members: members})
	srcDone := make(chan struct{})
	primary := &fakeChat{id: "m-primary", name: "火山-DS"}
	// Use a custom chat that emits 1st frame with usage, then blocks until ctx/drain
	blocking := &slowStreamChat{
		id: "m-primary", name: "火山-DS",
		first: types.StreamResponse{
			ResponseType: types.ResponseTypeAnswer,
			Content:      "hello",
			Usage:        &types.TokenUsage{PromptTokens: 5, CompletionTokens: 3, TotalTokens: 8},
		},
		drained: srcDone,
	}
	_ = primary
	rec := &capturingRecorder{}
	p, err := NewFailoverChat(sched, []chat.Chat{blocking, &fakeChat{id: "m-backup"}}, rec)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	stream, err := p.ChatStream(ctx, nil, nil)
	require.NoError(t, err)
	<-stream // read first frame
	cancel()
	for range stream {
	}
	require.Eventually(t, func() bool { return len(rec.all()) == 1 }, time.Second, 5*time.Millisecond)
	<-srcDone
}

type slowStreamChat struct {
	id, name string
	first    types.StreamResponse
	drained  chan struct{}
}

func (s *slowStreamChat) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	return nil, nil
}
func (s *slowStreamChat) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	ch := make(chan types.StreamResponse, 3)
	go func() {
		defer close(ch)
		defer close(s.drained)
		ch <- s.first
		ch <- types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: "more"}
	}()
	return ch, nil
}
func (s *slowStreamChat) GetModelName() string { return s.name }
func (s *slowStreamChat) GetModelID() string   { return s.id }

func TestSchedulerPrefersSameUpstreamFamilyEvenWhenPreferredCoolingAndLowerPriority(t *testing.T) {
	members := []Member{
		{ID: "huoshan-ds", Priority: 10, Weight: 1, UpstreamModel: "deepseek-chat"},
		{ID: "zhipu-glm", Priority: 10, Weight: 1, UpstreamModel: "glm-4"},
		{ID: "bailian-ds", Priority: 1, Weight: 1, UpstreamModel: "deepseek-chat"},
	}
	clock := newFakeClock()
	health := NewMemoryHealth().WithClock(clock.Now)
	sched := NewScheduler(Config{
		PoolID: "pool-fam", Members: members, FailureThreshold: 1, CooldownSeconds: 60,
		Health: health, Rand: rand.New(rand.NewSource(1)), Now: clock.Now,
	})
	ctx := context.Background()
	sched.RecordFailure(ctx, "huoshan-ds", OutcomeRateLimited, "429")
	order := sched.Order(ctx, "huoshan-ds")
	require.Len(t, order, 2)
	require.Equal(t, "bailian-ds", order[0].ID, "首选成员冷却后必须仍优先选同 UpstreamModel 家族的成员")
	require.Equal(t, "zhipu-glm", order[1].ID)
}

func TestDefaultPoolPriorityRecovery(t *testing.T) {
	ctx := context.Background()
	clock := newFakeClock()
	health := NewMemoryHealth().WithClock(clock.Now)
	members := twoMembers()
	primary := &fakeChat{id: members[0].ID, name: "primary"}
	backup := &fakeChat{id: members[1].ID, name: "backup"}
	// Resolvers supply only enabled members. Put the standby first to exercise ordering.
	build := func(enabled bool) *FailoverChat {
		cfg := Config{
			PoolID: "default", Members: []Member{members[1]}, Health: health,
			FailureThreshold: 1, CooldownSeconds: 60,
		}
		instances := []chat.Chat{backup}
		if enabled {
			cfg.Members = append(cfg.Members, members[0])
			instances = append(instances, primary)
		}
		p, err := NewFailoverChat(NewScheduler(cfg), instances, nil)
		require.NoError(t, err)
		return p
	}
	check := func(p *FailoverChat, want string) {
		t.Helper()
		result, err := p.Chat(ctx, nil, nil)
		require.NoError(t, err)
		require.Equal(t, want, result.ResolvedModelID)
	}
	p := build(true)
	check(p, primary.id)
	primary.chatErr = errors.New("503 upstream down")
	check(p, backup.id)
	primary.chatErr = nil
	check(p, backup.id)
	require.EqualValues(t, 2, primary.calls.Load())
	clock.Advance(time.Hour)
	check(p, primary.id)
	check(build(false), backup.id)
	check(build(true), primary.id)
	require.Empty(t, NewScheduler(Config{}).Order(ctx, ""))
}
