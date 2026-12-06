// Package pool implements the built-in multi-vendor failover layer for one
// logical model slot (任务148 / A74, 设计方案 §4.3).
//
// # Positioning
//
// A pool wraps several already-constructed member models of the SAME type and
// picks one per call. It sits at the OUTERMOST layer:
//
//	FailoverPool → [Member1(Concurrency→Langfuse→Debug→Remote), Member2(...)]
//
// The concurrency wrapper must stay INSIDE, around each concrete member, so
// each vendor keeps its own in-flight budget. Wrapping the pool instead would
// make three vendors share one lock — the opposite of why a pool exists
// (设计 §4.3 铁律 1 / 风险 R10).
//
// # What this file deliberately does NOT do
//
//   - It never calls GetModelID()-based metering. Attribution travels through
//     UsageRecorder and the ResolvedModelID response fields, because
//     GetModelID() can only answer "I am pool:<id>" (设计 §4.3 铁律 2).
//   - It never retries after the first byte. Once a streaming call produced
//     output, switching models would splice two different answers together
//     (设计 §4.3 铁律 3).
package pool

import (
	"context"
	"errors"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/observability"
)

// Member is one concrete model channel inside a pool.
//
// ID and Name are the real models row values — never the pool id. They are the
// keys used for health tracking and for llm_usage attribution.
type Member struct {
	// ID is models.id of this channel.
	ID string
	// Name is the channel display name (models.name).
	Name string
	// Provider is the vendor identifier stored on the row.
	Provider string
	// UpstreamModel is what the vendor expects on the wire
	// (types.Model.EffectiveUpstreamModel).
	UpstreamModel string
	// Priority groups members: higher runs first (10 = primary, 1 = standby).
	Priority int
	// Weight shares load inside one priority group.
	Weight int
}

// Key is the stable identity used by health tracking and dedup.
func (m Member) Key() string { return m.ID }

// EffectiveWeight treats a non-positive weight as 1 so a half-filled row still
// participates instead of silently taking zero share.
func (m Member) EffectiveWeight() int {
	if m.Weight <= 0 {
		return 1
	}
	return m.Weight
}

// Config is everything the pool needs to schedule one request.
type Config struct {
	// PoolID is the pool's own id; it only ever appears as the routing marker
	// "pool:<id>" and in the PoolID field of usage records.
	PoolID string
	// PoolName is shown in logs and health dashboards.
	PoolName string
	// Members is the enabled member set at wiring time.
	Members []Member
	// FailureThreshold is how many consecutive failures put a member into
	// cooldown. <= 0 means 2.
	FailureThreshold int
	// CooldownSeconds is the base cooldown. <= 0 means 60.
	CooldownSeconds int
	// Health shares cooldown state across the process (and, when backed by
	// Redis, across replicas).
	Health HealthStore
	// Alerter receives long-cooldown (credential) failures. nil = 只记日志。
	Alerter Alerter
	// FailoverTimeout 整个 failover 链路兜底超时（#9）；<= 0 默认 90s，仅调用方未设 deadline 时生效。
	FailoverTimeout time.Duration
	// Rand is injectable for deterministic weighted selection in tests.
	Rand *rand.Rand
	// Now is injectable for cooldown tests.
	Now func() time.Time
}

const defaultPoolFailoverBudget = 90 * time.Second

func (c Config) failoverTimeout() time.Duration {
	if c.FailoverTimeout <= 0 {
		return defaultPoolFailoverBudget
	}
	return c.FailoverTimeout
}

func (c Config) failureThreshold() int {
	if c.FailureThreshold <= 0 {
		return 2
	}
	return c.FailureThreshold
}

func (c Config) cooldown() time.Duration {
	if c.CooldownSeconds <= 0 {
		return 60 * time.Second
	}
	return time.Duration(c.CooldownSeconds) * time.Second
}

func (c Config) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Outcome is how one attempt ended. It decides both failover and cooldown.
type Outcome int

const (
	// OutcomeSuccess: the member produced a usable first byte (or a complete
	// non-streaming response).
	OutcomeSuccess Outcome = iota
	// OutcomeRateLimited: HTTP 429 — short cooldown, switch immediately.
	OutcomeRateLimited
	// OutcomeUnavailable: 5xx, connect timeout, TCP reset, TLS error —
	// exponential backoff cooldown.
	OutcomeUnavailable
	// OutcomeUnauthorized: 401/402/403 — key invalid or account in arrears.
	// Long cooldown plus an alert; retrying the same member is pointless.
	OutcomeUnauthorized
	// OutcomeFatal: the caller's request is wrong (400, context cancelled,
	// invalid parameters). Switching members cannot help, so the pool stops
	// and returns the error.
	OutcomeFatal
)

// ClassifyStatus maps an HTTP status code to an Outcome.
//
// 408/425/429 are all "try again elsewhere". 5xx (incl. 502/503/504) is a
// vendor-side failure. 401/402/403 is a credential/billing problem. Everything
// else in 4xx is the caller's fault and must not trigger a switch — otherwise a
// malformed request would burn through every vendor and return a confusing
// error from whichever happened to answer last.
func ClassifyStatus(status int) Outcome {
	switch {
	case status == 429, status == 408, status == 425:
		return OutcomeRateLimited
	case status == 401, status == 402, status == 403:
		return OutcomeUnauthorized
	case status >= 500 && status <= 599:
		return OutcomeUnavailable
	case status >= 400 && status <= 499:
		return OutcomeFatal
	}
	return OutcomeSuccess
}

// ClassifyError maps a transport-level error to an Outcome.
//
// Typed API errors carry the HTTP status, which is authoritative: a 400 means
// the request is malformed and every other vendor would reject it too, so it
// must NOT burn through the pool. Untyped transport errors (dial timeout, reset,
// TLS) are all "this channel is broken right now".
func ClassifyError(err error) Outcome {
	if err == nil {
		return OutcomeSuccess
	}
	// The user hung up; do not mark the vendor unhealthy for our own cancel.
	if errors.Is(err, context.Canceled) {
		return OutcomeFatal
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return OutcomeUnavailable
	}
	var httpErr *api.HTTPError
	if errors.As(err, &httpErr) && httpErr != nil && httpErr.StatusCode > 0 {
		return ClassifyStatus(httpErr.StatusCode)
	}
	return OutcomeUnavailable
}

// ErrNoMember is returned when a pool has no enabled member at all.
var ErrNoMember = errors.New("model pool: no enabled member")

// ErrFatal is wrapped around an error that must not be retried elsewhere.
var ErrFatal = errors.New("model pool: request cannot be served by another member")

// Health reports one member's cooldown state.
type Health struct {
	// MemberID is the concrete channel.
	MemberID string
	// Cooling reports whether the member is currently in cooldown.
	Cooling bool
	// Until is when the cooldown ends (zero when not cooling).
	Until time.Time
	// ConsecutiveFailures is the current failure streak.
	ConsecutiveFailures int
	// LastError is the last failure message, for the admin dashboard.
	LastError string
}

// HealthStore tracks per-member cooldown state.
//
// Two implementations: in-process (Lite / single replica) and Redis-backed
// (production, so a 429 seen by one replica is avoided by all). The interface
// stays deliberately tiny so both are easy to audit.
type HealthStore interface {
	// Snapshot returns the current state for the given member ids.
	Snapshot(ctx context.Context, memberIDs []string) map[string]Health
	// RecordSuccess clears the failure streak and any cooldown.
	RecordSuccess(ctx context.Context, memberID string)
	// RecordFailure bumps the streak, and puts the member into cooldown once
	// the threshold is reached. Returns the resulting state.
	RecordFailure(ctx context.Context, memberID string, outcome Outcome, message string, threshold int, base time.Duration) Health
	// ClearCooldown is the admin "手动解除冷却" action.
	ClearCooldown(ctx context.Context, memberID string)
}

// MemoryHealth is the single-process HealthStore (Lite mode / tests).
type MemoryHealth struct {
	mu    sync.Mutex
	state map[string]*memberHealth
	now   func() time.Time
}

type memberHealth struct {
	failures int
	until    time.Time
	lastErr  string
}

// NewMemoryHealth builds an in-process health store.
func NewMemoryHealth() *MemoryHealth {
	return &MemoryHealth{state: map[string]*memberHealth{}, now: time.Now}
}

// WithClock overrides the clock (tests).
func (m *MemoryHealth) WithClock(now func() time.Time) *MemoryHealth {
	m.now = now
	return m
}

func (m *MemoryHealth) Snapshot(_ context.Context, memberIDs []string) map[string]Health {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]Health, len(memberIDs))
	now := m.now()
	for _, id := range memberIDs {
		st := m.state[id]
		if st == nil {
			out[id] = Health{MemberID: id}
			continue
		}
		out[id] = Health{
			MemberID:            id,
			Cooling:             st.until.After(now),
			Until:               st.until,
			ConsecutiveFailures: st.failures,
			LastError:           st.lastErr,
		}
	}
	return out
}

func (m *MemoryHealth) RecordSuccess(_ context.Context, memberID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.state[memberID]; st != nil {
		st.failures = 0
		st.until = time.Time{}
		st.lastErr = ""
	}
}

func (m *MemoryHealth) RecordFailure(
	_ context.Context, memberID string, outcome Outcome, message string, threshold int, base time.Duration,
) Health {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.state[memberID]
	if st == nil {
		st = &memberHealth{}
		m.state[memberID] = st
	}
	st.failures++
	st.lastErr = message
	if outcome == OutcomeUnauthorized || st.failures >= threshold {
		st.until = m.now().Add(CooldownFor(outcome, base, st.failures))
	}
	return Health{
		MemberID:            memberID,
		Cooling:             st.until.After(m.now()),
		Until:               st.until,
		ConsecutiveFailures: st.failures,
		LastError:           st.lastErr,
	}
}

func (m *MemoryHealth) ClearCooldown(_ context.Context, memberID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.state[memberID]; st != nil {
		st.failures = 0
		st.until = time.Time{}
	}
}

// CooldownFor turns an outcome into a cooldown duration (设计 §4.3):
//
//	429 rate limited      → base (30–60s): the vendor will recover shortly
//	5xx / timeout         → exponential up to 300s: repeated hits make it worse
//	401/402/403           → 15min: a bad key or an empty account needs a human
//
// streak is the consecutive-failure count, so the backoff grows with each
// successive failure instead of pinning at the base value.
func CooldownFor(outcome Outcome, base time.Duration, streak int) time.Duration {
	switch outcome {
	case OutcomeUnauthorized:
		const long = 15 * time.Minute
		if long > base {
			return long
		}
		return base
	case OutcomeRateLimited:
		// Keep one short window: rate limits clear on their own.
		if base < 30*time.Second {
			return 30 * time.Second
		}
		if base > 60*time.Second {
			return 60 * time.Second
		}
		return base
	case OutcomeUnavailable:
		if streak < 1 {
			streak = 1
		}
		// 1st failure → base, then double per extra failure, capped at 300s.
		d := base
		for i := 1; i < streak; i++ {
			d *= 2
			if d >= 300*time.Second {
				return 300 * time.Second
			}
		}
		if d > 300*time.Second {
			return 300 * time.Second
		}
		return d
	default:
		return base
	}
}

// Candidate picks one member to try and reports the healthy set it considered.
type Candidate struct {
	Member Member
	// FailoverFrom is the first member that failed in this call, or "" when
	// this is the first attempt. It is what llm_usage.failover_from_model_id
	// records.
	FailoverFrom string
}

// globalProbeFlight 按 poolID 跨单次 GetChatModel 实例去重全池冷却探测（#3）。
// 匿名测试池（PoolID == ""）回退到 Scheduler 实例私有的 localProbeFlight，避免不同单测互串。
var globalProbeFlight singleflight.Group

// Scheduler owns member ordering, weighted selection and cooldown filtering.
// It is pure data + randomness: no network, so it unit-tests deterministically.
type Scheduler struct {
	cfg              Config
	health           HealthStore
	rand             *rand.Rand
	mu               sync.Mutex
	alertSem         chan struct{}
	localProbeFlight singleflight.Group
}

func (s *Scheduler) probeFlight() (*singleflight.Group, string) {
	if id := strings.TrimSpace(s.cfg.PoolID); id != "" {
		return &globalProbeFlight, id
	}
	return &s.localProbeFlight, "__local__"
}

// NewScheduler builds a scheduler for one pool.
func NewScheduler(cfg Config) *Scheduler {
	health := cfg.Health
	if health == nil {
		health = NewMemoryHealth()
	}
	r := cfg.Rand
	if r == nil {
		r = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	return &Scheduler{cfg: cfg, health: health, rand: r, alertSem: make(chan struct{}, 16)}
}

// PoolID is the routing marker value (without the "pool:" prefix).
func (s *Scheduler) PoolID() string { return s.cfg.PoolID }

// PoolName is what GetModelName should report.
func (s *Scheduler) PoolName() string { return s.cfg.PoolName }

// Members returns the configured member list.
func (s *Scheduler) Members() []Member { return s.cfg.Members }

// Order returns members in the order they should be tried for this call.
//
// Rules (设计 §4.3):
//  1. Group by priority, descending.
//  2. Drop members currently in cooldown.
//  3. Inside a group, order by weight (weighted shuffle so the heavier member
//     is likely first but a light member still gets its share).
//  4. If EVERY member is cooling, fall back to the one whose cooldown ends
//     soonest — otherwise a fleet-wide rate limit would deadlock the pool.
//
// preferModelID implements the HITL resume soft affinity (设计 §4.3 铁律 3):
// the member that answered the previous turn is tried first when healthy, then
// members sharing its upstream model (so 火山 DS → 百炼 DS keeps the same
// behaviour), then the normal pool order.
func (s *Scheduler) Order(ctx context.Context, preferModelID string) []Member {
	ordered, _ := s.OrderWithCoolingState(ctx, preferModelID)
	return ordered
}

// OrderWithCoolingState 返回本次尝试顺序，以及当前是否处于「全池冷却」探测态（#3）。
func (s *Scheduler) OrderWithCoolingState(ctx context.Context, preferModelID string) ([]Member, bool) {
	if len(s.cfg.Members) == 0 {
		return nil, false
	}
	ids := make([]string, 0, len(s.cfg.Members))
	for _, m := range s.cfg.Members {
		ids = append(ids, m.ID)
	}
	states := s.health.Snapshot(ctx, ids)

	healthy := make([]Member, 0, len(s.cfg.Members))
	cooling := make([]Member, 0, len(s.cfg.Members))
	for _, m := range s.cfg.Members {
		if st, ok := states[m.ID]; ok && st.Cooling {
			cooling = append(cooling, m)
			continue
		}
		healthy = append(healthy, m)
	}

	ordered := s.orderedByPriority(healthy)
	if len(ordered) == 0 {
		// Everything is cooling: probe the member that recovers first.
		soonest := cooling[0]
		soonestUntil := states[soonest.ID].Until
		for _, m := range cooling[1:] {
			if until := states[m.ID].Until; until.Before(soonestUntil) {
				soonest, soonestUntil = m, until
			}
		}
		return []Member{soonest}, true
	}
	return applyPreference(ordered, s.cfg.Members, preferModelID), false
}

// orderedByPriority groups by priority desc and weight-shuffles inside a group.
func (s *Scheduler) orderedByPriority(members []Member) []Member {
	if len(members) == 0 {
		return nil
	}
	sorted := make([]Member, len(members))
	copy(sorted, members)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Priority != sorted[j].Priority {
			return sorted[i].Priority > sorted[j].Priority
		}
		return sorted[i].ID < sorted[j].ID
	})

	out := make([]Member, 0, len(sorted))
	for start := 0; start < len(sorted); {
		end := start + 1
		for end < len(sorted) && sorted[end].Priority == sorted[start].Priority {
			end++
		}
		out = append(out, s.weightedShuffle(sorted[start:end])...)
		start = end
	}
	return out
}

// weightedShuffle returns the group ordered by repeated weighted sampling:
// a member with weight 3 is three times as likely to come first as weight 1.
// This keeps the "3–4 家 DS 按比例分摊负载" semantics without a cursor/state.
//
// NOTE ON RANDOMNESS: math/rand here is load balancing only — the selection is
// not a security boundary, and nothing derived from it protects data. Do not
// copy this generator into credential/key/ID generation; use crypto/rand there.
func (s *Scheduler) weightedShuffle(group []Member) []Member {
	remaining := make([]Member, len(group))
	copy(remaining, group)
	out := make([]Member, 0, len(remaining))
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(remaining) > 0 {
		total := 0
		for _, m := range remaining {
			total += m.EffectiveWeight()
		}
		pick := s.rand.Intn(total)
		idx := 0
		for i, m := range remaining {
			pick -= m.EffectiveWeight()
			if pick < 0 {
				idx = i
				break
			}
		}
		out = append(out, remaining[idx])
		remaining = append(remaining[:idx], remaining[idx+1:]...)
	}
	return out
}

// applyPreference implements the B+ soft affinity: exact member first, then
// same upstream model (even when the preferred member itself is cooling), then
// the given order.
func applyPreference(ordered []Member, allMembers []Member, preferModelID string) []Member {
	preferModelID = strings.TrimSpace(preferModelID)
	if preferModelID == "" || len(ordered) <= 1 {
		return ordered
	}
	var preferredUpstream string
	for _, m := range allMembers {
		if m.ID == preferModelID {
			preferredUpstream = strings.TrimSpace(m.UpstreamModel)
			break
		}
	}
	if preferredUpstream == "" {
		for _, m := range ordered {
			if m.ID == preferModelID {
				preferredUpstream = strings.TrimSpace(m.UpstreamModel)
				break
			}
		}
	}
	var exact *Member
	for i := range ordered {
		if ordered[i].ID == preferModelID {
			exact = &ordered[i]
			break
		}
	}
	if exact == nil && preferredUpstream == "" {
		return ordered
	}

	out := make([]Member, 0, len(ordered))
	if exact != nil {
		out = append(out, *exact)
	}
	// Same family (same upstream model) keeps the answer style identical even
	// when the exact preferred channel is cooling.
	if preferredUpstream != "" {
		for _, m := range ordered {
			if m.ID != preferModelID && strings.EqualFold(strings.TrimSpace(m.UpstreamModel), preferredUpstream) {
				out = append(out, m)
			}
		}
	}
	for _, m := range ordered {
		if m.ID == preferModelID || (preferredUpstream != "" && strings.EqualFold(strings.TrimSpace(m.UpstreamModel), preferredUpstream)) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// RecordSuccess marks a member healthy and clears its cooldown.
func (s *Scheduler) RecordSuccess(ctx context.Context, memberID string) {
	s.health.RecordSuccess(ctx, memberID)
}

// RecordFailure applies the classified cooldown for one failed attempt.
func (s *Scheduler) RecordFailure(
	ctx context.Context, memberID string, outcome Outcome, message string,
) Health {
	observability.DefaultCollector.RecordLLMCall(0, 0, true)
	h := s.health.RecordFailure(ctx, memberID, outcome, message, s.cfg.failureThreshold(), s.cfg.cooldown())
	if outcome == OutcomeUnauthorized && h.Cooling {
		// 401/402/403 不会自愈（Key 失效 / 欠费），首次即进入长冷却，异步推 IM 告警
		// 绝不阻塞切备热路径（同一渠道在 Alerter 内有去重窗口）。
		logger.Errorf(ctx,
			"model pool %s: member %s unauthorized (%s); put into long cooldown and alert",
			s.cfg.PoolID, memberID, message)
		if s.cfg.Alerter != nil {
			for _, m := range s.cfg.Members {
				if m.ID == memberID {
					s.dispatchAlert(ctx, m, message)
					break
				}
			}
		}
	}
	return h
}

func (s *Scheduler) dispatchAlert(ctx context.Context, member Member, message string) {
	alerter := s.cfg.Alerter
	if alerter == nil {
		return
	}
	if _, ok := alerter.(NoopAlerter); ok {
		return
	}
	poolID, poolName := s.cfg.PoolID, s.cfg.PoolName
	run := func() {
		alertCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		alerter.AlertMemberUnusable(alertCtx, poolID, poolName, member, message)
	}
	if s.alertSem == nil {
		go run()
		return
	}
	select {
	case s.alertSem <- struct{}{}:
		go func() {
			defer func() { <-s.alertSem }()
			run()
		}()
	default:
		logger.Warnf(ctx, "model pool %s: alert queue full, skipped alert for member %s", poolID, member.ID)
	}
}

// Snapshot exposes health for the admin dashboard.
func (s *Scheduler) Snapshot(ctx context.Context) map[string]Health {
	ids := make([]string, 0, len(s.cfg.Members))
	for _, m := range s.cfg.Members {
		ids = append(ids, m.ID)
	}
	return s.health.Snapshot(ctx, ids)
}

// ClearCooldown is the admin "手动解除冷却" action.
func (s *Scheduler) ClearCooldown(ctx context.Context, memberID string) {
	s.health.ClearCooldown(ctx, memberID)
}
