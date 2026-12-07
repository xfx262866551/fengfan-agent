package pool

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

// UsageRecorder receives one record per model call, from inside the pool.
//
// This is the PRIMARY attribution channel (设计 §4.3 铁律 2): the pool knows
// exactly which member served the call, so it reports that instead of letting
// the caller ask chat.GetModelID() afterwards (which can only answer
// "pool:<id>"). Implementations must be non-blocking and must never fail the
// caller — see the async writer in 任务149.
type UsageRecorder interface {
	// RecordUsage is called after every attempt that reached a model, whether
	// it succeeded or failed. failoverFrom is "" when this was the first
	// attempt of the call.
	RecordUsage(ctx context.Context, rec UsageRecord)
}

// UsageRecord is one attributable model call.
//
// 任务149：这个结构不只服务聊天池。Embedding / Rerank / VLM / ASR 四类模型在
// 构造处套了计量装饰器（internal/models/metering），复用同一个 Sink，避免每类
// 模型各写一套异步落库。因此 ModelType / UnitCount 由上报方填写：聊天池永远是
// KnowledgeQA + 0；非 Token 计量（ASR 秒数、重排片数、出图张数）走 UnitCount，
// 成本按对应单价折算。
type UsageRecord struct {
	MemberID      string
	MemberName    string
	Provider      string
	UpstreamModel string
	PoolID        string
	// FailoverFrom is the first member that failed in this call, or "".
	FailoverFrom string
	// Duration is the wall-clock time of this single attempt.
	Duration time.Duration
	Usage    types.TokenUsage
	// ModelType 归因用；零值按 KnowledgeQA（聊天）处理。
	ModelType types.ModelType
	// UnitCount 是非 Token 计量：ASR 秒数 / 重排片数 / 出图张数。
	UnitCount int64
	// Err is nil on success.
	Err error
}

// FailoverChat is a chat.Chat implementation that schedules across members.
//
// Layer order (设计 §4.3 铁律 1 / 风险 R10):
//
//	FailoverChat (this)  →  member models, each already wrapped by its own
//	                        concurrency_wrapper → langfuse → debug → remote
//
// Never wrap this in a concurrency_wrapper: that would give every vendor one
// shared in-flight budget, which is exactly what a pool exists to avoid.
type FailoverChat struct {
	scheduler  *Scheduler
	members    []chat.Chat
	recorder   UsageRecorder
	tenantGate *TenantGate
}

// WithTenantGate 装配跨调用共享的租户公平调度令牌桶（#10）。
func (p *FailoverChat) WithTenantGate(g *TenantGate) *FailoverChat {
	if p != nil {
		p.tenantGate = g
	}
	return p
}

// NewFailoverChat builds the pool. members must be index-aligned with
// scheduler.Members() (same order), and each must already be fully wrapped
// with its own concurrency limiter.
func NewFailoverChat(scheduler *Scheduler, members []chat.Chat, recorder UsageRecorder) (*FailoverChat, error) {
	if scheduler == nil {
		return nil, errors.New("model pool: scheduler is nil")
	}
	configured := scheduler.Members()
	if len(configured) != len(members) {
		return nil, fmt.Errorf(
			"model pool: %d configured members but %d chat instances", len(configured), len(members))
	}
	for i, m := range members {
		if m == nil {
			return nil, fmt.Errorf("model pool: member %q has no chat instance", configured[i].ID)
		}
	}
	return &FailoverChat{scheduler: scheduler, members: members, recorder: recorder}, nil
}

// GetModelID returns the ROUTING marker, never a real model id.
//
// 任务148 铁律 2：这个值只回答「这一轮走的是哪个池」，严禁作为
// llm_usage.model_id 或 limiter 的并发 Key 使用。真实成员见
// ChatResponse.ResolvedModelID 与 UsageRecord.MemberID。
func (p *FailoverChat) GetModelID() string { return types.PoolRefPrefix + p.scheduler.PoolID() }

// GetModelName returns the pool's display name (not a model name).
func (p *FailoverChat) GetModelName() string { return p.scheduler.PoolName() }

// modelsByID indexes the chat instances by their member id so ordering can be
// computed on Member values (pure data) and applied here.
func (p *FailoverChat) modelsByID() map[string]chat.Chat {
	out := make(map[string]chat.Chat, len(p.members))
	for i, m := range p.scheduler.Members() {
		out[m.Key()] = p.members[i]
	}
	return out
}

const maxSingleflightProbeTimeout = 30 * time.Second

func (p *FailoverChat) probeTimeout() time.Duration {
	t := p.scheduler.cfg.failoverTimeout()
	if t <= 0 || t > maxSingleflightProbeTimeout {
		return maxSingleflightProbeTimeout
	}
	return t
}

// Chat serves a non-streaming call with failover.
func (p *FailoverChat) Chat(
	ctx context.Context, messages []chat.Message, opts *chat.ChatOptions,
) (*types.ChatResponse, error) {
	if tid := resolvePoolTenantID(ctx); tid > 0 && p.tenantGate != nil && !p.tenantGate.Allow(tid) {
		return nil, ErrTenantRateLimited
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.scheduler.cfg.failoverTimeout())
		defer cancel()
	}

	byID := p.modelsByID()
	order, allCooling := p.scheduler.OrderWithCoolingState(ctx, types.PreferModelIDFromContext(ctx))
	if len(order) == 0 {
		return nil, ErrNoMember
	}

	if allCooling {
		flight, key := p.scheduler.probeFlight()
		member := order[0]
		var isLeader atomic.Bool
		ch := flight.DoChan(key, func() (any, error) {
			isLeader.Store(true)
			probeCtx, probeCancel := context.WithTimeout(context.WithoutCancel(ctx), p.probeTimeout())
			defer probeCancel()
			resp, err := p.tryMemberChat(probeCtx, byID[member.Key()], member, messages, opts, "")
			if err != nil {
				return nil, err
			}
			return resp, nil
		})
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case res := <-ch:
			if res.Err != nil {
				return nil, res.Err
			}
			if isLeader.Load() {
				if resp, ok := res.Val.(*types.ChatResponse); ok {
					return resp, nil
				}
			}
			order = p.scheduler.Order(ctx, types.PreferModelIDFromContext(ctx))
			if len(order) == 0 {
				return nil, ErrNoMember
			}
		}
	}

	var firstFailure string
	var lastErr error

	for _, member := range order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		resp, err := p.tryMemberChat(ctx, byID[member.Key()], member, messages, opts, firstFailure)
		if err == nil {
			return resp, nil
		}
		if errors.Is(err, ErrFatal) {
			return nil, err
		}
		if firstFailure == "" {
			firstFailure = member.ID
		}
		lastErr = err
	}
	return nil, lastErr
}

func (p *FailoverChat) tryMemberChat(
	ctx context.Context, instance chat.Chat, member Member,
	messages []chat.Message, opts *chat.ChatOptions, firstFailure string,
) (*types.ChatResponse, error) {
	started := time.Now()
	resp, err := instance.Chat(ctx, messages, opts)
	elapsed := time.Since(started)

	if err == nil {
		p.scheduler.RecordSuccess(ctx, member.Key())
		recCtx := enrichUsageContext(context.WithoutCancel(ctx), opts, respToolNames(resp), nil)
		p.record(recCtx, member, firstFailure, elapsed, usageOf(resp), nil)
		if resp != nil {
			resp.ResolvedModelID = member.ID
			resp.ResolvedModelName = member.Name
			resp.PoolID = p.scheduler.PoolID()
			resp.FailoverFromModelID = firstFailure
		}
		return resp, nil
	}

	outcome := ClassifyError(err)
	p.record(enrichUsageContext(context.WithoutCancel(ctx), opts, nil, nil),
		member, firstFailure, elapsed, types.TokenUsage{}, err)
	if outcome == OutcomeFatal {
		// The request itself is wrong: another vendor would fail the same way.
		return nil, fmt.Errorf("%w: %v", ErrFatal, err)
	}
	p.scheduler.RecordFailure(ctx, member.Key(), outcome, err.Error())
	logger.Warnf(ctx, "model pool %s: member %s failed (%s), trying next",
		p.scheduler.PoolID(), member.ID, err.Error())
	return nil, err
}

// ChatStream serves a streaming call with failover limited to BEFORE the first
// byte (任务148 铁律 3).
//
// Once any content/tool-call chunk has been forwarded, the model is locked for
// the rest of the stream: splicing a second vendor's answer onto the first
// would produce incoherent output that looks like a model bug. If the stream
// breaks after that point, the error is returned and the next user turn
// naturally avoids the cooling member.
func (p *FailoverChat) ChatStream(
	ctx context.Context, messages []chat.Message, opts *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	if tid := resolvePoolTenantID(ctx); tid > 0 && p.tenantGate != nil && !p.tenantGate.Allow(tid) {
		return nil, ErrTenantRateLimited
	}
	// #9：调用方未设 deadline 时补 90s 兜底；注意绝不能在 ChatStream 顶层直接 defer cancel()，
	// 否则首包返回 out 后会立刻中断后台 relayStream——仅在未提交错误返回时提前释放，
	// 已提交的流将 streamCancel 移交 relayStream 结束时释放。
	streamCancel := func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		ctx, streamCancel = context.WithTimeout(ctx, p.scheduler.cfg.failoverTimeout())
	}
	committed := false
	defer func() {
		if !committed {
			streamCancel()
		}
	}()

	byID := p.modelsByID()
	// 任务148 铁律 3：HITL resume 走 B+ 软亲和——偏好值由服务端快照经 context
	// 传入（types.WithPreferModelID），绝不接受客户端指定。
	order, allCooling := p.scheduler.OrderWithCoolingState(ctx, types.PreferModelIDFromContext(ctx))
	if len(order) == 0 {
		return nil, ErrNoMember
	}

	if allCooling {
		flight, key := p.scheduler.probeFlight()
		member := order[0]
		var isLeader atomic.Bool
		var leaderDisconnected atomic.Bool
		ch := flight.DoChan(key, func() (any, error) {
			isLeader.Store(true)
			probeCtx, probeCancel := context.WithTimeout(context.WithoutCancel(ctx), p.scheduler.cfg.failoverTimeout())
			out, err := p.tryMemberStream(probeCtx, byID[member.Key()], member, messages, opts, "", probeCancel)
			if err != nil {
				probeCancel()
				return nil, err
			}
			return struct {
				out    <-chan types.StreamResponse
				cancel context.CancelFunc
			}{out: out, cancel: probeCancel}, nil
		})
		select {
		case <-ctx.Done():
			leaderDisconnected.Store(true)
			if isLeader.Load() {
				go func() {
					if res := <-ch; res.Err == nil {
						if val, ok := res.Val.(struct {
							out    <-chan types.StreamResponse
							cancel context.CancelFunc
						}); ok {
							val.cancel()
							for range val.out {
							}
						}
					}
				}()
			}
			return nil, ctx.Err()
		case res := <-ch:
			if res.Err != nil {
				return nil, res.Err
			}
			if isLeader.Load() && !leaderDisconnected.Load() {
				if val, ok := res.Val.(struct {
					out    <-chan types.StreamResponse
					cancel context.CancelFunc
				}); ok {
					committed = true
					return val.out, nil
				}
			}
			order = p.scheduler.Order(ctx, types.PreferModelIDFromContext(ctx))
			if len(order) == 0 {
				return nil, ErrNoMember
			}
		}
	}

	var firstFailure string
	var lastErr error

	for _, member := range order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		out, err := p.tryMemberStream(ctx, byID[member.Key()], member, messages, opts, firstFailure, streamCancel)
		if err == nil {
			committed = true
			return out, nil
		}
		if errors.Is(err, ErrFatal) {
			return nil, err
		}
		if firstFailure == "" {
			firstFailure = member.ID
		}
		lastErr = err
	}
	return nil, lastErr
}

func (p *FailoverChat) tryMemberStream(
	ctx context.Context, instance chat.Chat, member Member,
	messages []chat.Message, opts *chat.ChatOptions, firstFailure string,
	onStreamDone context.CancelFunc,
) (<-chan types.StreamResponse, error) {
	started := time.Now()
	src, err := instance.ChatStream(ctx, messages, opts)
	if err != nil {
		outcome := ClassifyError(err)
		p.record(enrichUsageContext(context.WithoutCancel(ctx), opts, nil, nil),
			member, firstFailure, time.Since(started), types.TokenUsage{}, err)
		if outcome == OutcomeFatal {
			return nil, fmt.Errorf("%w: %v", ErrFatal, err)
		}
		p.scheduler.RecordFailure(ctx, member.Key(), outcome, err.Error())
		logger.Warnf(ctx, "model pool %s: member %s stream start failed (%s), trying next",
			p.scheduler.PoolID(), member.ID, err.Error())
		return nil, err
	}

	// The first chunk decides. If the member errors before emitting
	// anything, its first response carries the error and we switch.
	out := make(chan types.StreamResponse)
	first, ok, broke := p.awaitFirstChunk(ctx, src)
	if broke != nil {
		outcome := ClassifyError(broke)
		p.record(enrichUsageContext(context.WithoutCancel(ctx), opts, nil, nil),
			member, firstFailure, time.Since(started), types.TokenUsage{}, broke)
		if outcome == OutcomeFatal {
			return nil, fmt.Errorf("%w: %v", ErrFatal, broke)
		}
		p.scheduler.RecordFailure(ctx, member.Key(), outcome, broke.Error())
		logger.Warnf(ctx, "model pool %s: member %s failed before first byte (%s), trying next",
			p.scheduler.PoolID(), member.ID, broke.Error())
		return nil, broke
	}

	// Committed: this member serves the rest of the stream.
	p.scheduler.RecordSuccess(ctx, member.Key())
	go p.relayStream(ctx, member, firstFailure, opts, src, out, ok, first, started, onStreamDone)
	return out, nil
}

// awaitFirstChunk reads up to the first usable response, distinguishing
// "member failed before producing output" (switchable) from "stream started".
func (p *FailoverChat) awaitFirstChunk(
	ctx context.Context, src <-chan types.StreamResponse,
) (types.StreamResponse, bool, error) {
	select {
	case <-ctx.Done():
		go drainStream(src)
		return types.StreamResponse{}, false, ctx.Err()
	case resp, ok := <-src:
		if !ok {
			return types.StreamResponse{}, false, errors.New("model pool: stream closed before first chunk")
		}
		if resp.ResponseType == types.ResponseTypeError {
			go drainStream(src)
			return types.StreamResponse{}, false, errorFromErrorFrame(resp)
		}
		return resp, true, nil
	}
}

// relayStream forwards the rest of a committed stream and stamps attribution on
// the terminal frame. It never switches members.
func (p *FailoverChat) relayStream(
	ctx context.Context,
	member Member,
	failoverFrom string,
	opts *chat.ChatOptions,
	src <-chan types.StreamResponse,
	out chan<- types.StreamResponse,
	hasFirst bool,
	first types.StreamResponse,
	started time.Time,
	onDone context.CancelFunc,
) {
	var usage types.TokenUsage
	var streamErr error
	var toolNames []string

	defer func() {
		emitCtx := enrichUsageContext(context.WithoutCancel(ctx), opts, toolNames, nil)
		p.record(emitCtx, member, failoverFrom, time.Since(started), usage, streamErr)
		if streamErr != nil {
			// After the first byte there is no switch: cool the member down so the
			// NEXT turn avoids it, and surface the error to the caller.
			p.scheduler.RecordFailure(emitCtx, member.Key(), ClassifyError(streamErr), streamErr.Error())
		}
		close(out)
		if onDone != nil {
			onDone()
		}
	}()

	if hasFirst {
		if first.Usage != nil {
			usage = *first.Usage
		}
		toolNames = appendStreamToolNames(toolNames, first)
		if !p.forward(ctx, out, stamp(p, member, failoverFrom, first, first.Done)) {
			go drainStream(src)
			return
		}
	}
	for {
		select {
		case <-ctx.Done():
			go drainStream(src)
			return
		case resp, ok := <-src:
			if !ok {
				return
			}
			if resp.Usage != nil {
				usage = *resp.Usage
			}
			toolNames = appendStreamToolNames(toolNames, resp)
			if resp.ResponseType == types.ResponseTypeError {
				streamErr = errorFromErrorFrame(resp)
			}
			if !p.forward(ctx, out, stamp(p, member, failoverFrom, resp, resp.Done)) {
				go drainStream(src)
				return
			}
		}
	}
}

func drainStream(src <-chan types.StreamResponse) {
	if src == nil {
		return
	}
	for range src {
	}
}

var httpStatusRe = regexp.MustCompile(`\b(400|401|402|403|404|408|422|425|429|500|502|503|504)\b`)

func errorFromErrorFrame(resp types.StreamResponse) error {
	msg := strings.TrimSpace(resp.Content)
	if msg == "" {
		msg = "model pool: upstream returned error frame"
	}
	for _, key := range []string{"status_code", "status", "code"} {
		if v, ok := resp.Data[key]; ok {
			var code int
			switch n := v.(type) {
			case int:
				code = n
			case int64:
				code = int(n)
			case float64:
				code = int(n)
			case string:
				code, _ = strconv.Atoi(strings.TrimSpace(n))
			}
			if code >= 400 && code <= 599 {
				return &api.HTTPError{StatusCode: code, Body: msg}
			}
		}
	}
	if m := httpStatusRe.FindString(msg); m != "" {
		if code, err := strconv.Atoi(m); err == nil && code >= 400 && code <= 599 {
			return &api.HTTPError{StatusCode: code, Body: msg}
		}
	}
	return errors.New(msg)
}

func respToolNames(resp *types.ChatResponse) []string {
	if resp == nil || len(resp.ToolCalls) == 0 {
		return nil
	}
	out := make([]string, 0, len(resp.ToolCalls))
	for _, tc := range resp.ToolCalls {
		if name := strings.TrimSpace(tc.Function.Name); name != "" {
			out = append(out, name)
		}
	}
	return dedupeToolNames(out)
}

func appendStreamToolNames(dst []string, resp types.StreamResponse) []string {
	for _, tc := range resp.ToolCalls {
		if name := strings.TrimSpace(tc.Function.Name); name != "" {
			dst = append(dst, name)
		}
	}
	if resp.Data != nil {
		if name, ok := resp.Data["tool_name"].(string); ok && strings.TrimSpace(name) != "" {
			dst = append(dst, strings.TrimSpace(name))
		}
	}
	return dedupeToolNames(dst)
}

func dedupeToolNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n == "" {
			continue
		}
		if _, exists := seen[n]; exists {
			continue
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	return out
}

func enrichUsageContext(
	ctx context.Context, opts *chat.ChatOptions, toolNames []string, _ *types.TokenUsage,
) context.Context {
	if types.ReasoningEffortFromContext(ctx) == "" && opts != nil {
		if level, ok := opts.Reasoning(); ok && level != "" {
			ctx = types.WithUsageReasoningEffort(ctx, string(level))
		}
	}
	if types.ToolsUsedFromContext(ctx) == "" && len(toolNames) > 0 {
		ctx = types.WithUsageTools(ctx, toolNames)
	}
	return ctx
}

func (p *FailoverChat) forward(
	ctx context.Context, out chan<- types.StreamResponse, resp types.StreamResponse,
) bool {
	select {
	case <-ctx.Done():
		return false
	case out <- resp:
		return true
	}
}

// stamp puts the attribution fields on the frame the caller persists. Only the
// terminal frame carries them to keep the wire small, but every frame is
// stamped here and consumers read the last non-empty value.
func stamp(
	p *FailoverChat, member Member, failoverFrom string, resp types.StreamResponse, terminal bool,
) types.StreamResponse {
	if !terminal {
		return resp
	}
	resp.ResolvedModelID = member.ID
	resp.ResolvedModelName = member.Name
	resp.PoolID = p.scheduler.PoolID()
	resp.FailoverFromModelID = failoverFrom
	return resp
}

func (p *FailoverChat) record(
	ctx context.Context, member Member, failoverFrom string,
	elapsed time.Duration, usage types.TokenUsage, err error,
) {
	if p.recorder == nil {
		return
	}
	p.recorder.RecordUsage(ctx, UsageRecord{
		MemberID:      member.ID,
		MemberName:    member.Name,
		Provider:      member.Provider,
		UpstreamModel: member.UpstreamModel,
		PoolID:        p.scheduler.PoolID(),
		FailoverFrom:  failoverFrom,
		Duration:      elapsed,
		Usage:         usage,
		Err:           err,
	})
}

func usageOf(resp *types.ChatResponse) types.TokenUsage {
	if resp == nil {
		return types.TokenUsage{}
	}
	return resp.Usage
}

// EffectivePoolRef returns the routing marker for a pool id, or "" when the id
// is empty. Kept here so callers do not hand-build "pool:" strings.
func EffectivePoolRef(poolID string) string {
	poolID = strings.TrimSpace(poolID)
	if poolID == "" {
		return ""
	}
	return types.PoolRefPrefix + poolID
}
