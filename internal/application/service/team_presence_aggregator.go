package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/agent"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// 任务180/A91：团队实时工作态势聚合器（design D5）。
//
// 职责边界刻意收得很窄：
//   - **只**接收「谁 + 什么类型 + 脱敏主题」，类型层就没有原文入口；
//   - 维护每个员工的一条轻量状态（7 种标准态 + 看板短标题 + 脱敏主题 + since）；
//   - TTL 到期自动回落 idle（避免「人走了看板还停在起草中」）；
//   - 变更时向订阅者扇出（进程内通道；多实例可用 Redis Pub/Sub 扩展，
//     本任务先落进程内，接口留好）。
//
// 时间轴独立维护一份有界环形缓冲（每员工最近 N 条），供 /timeline 聚合。

const (
	// presenceTTL 是状态自动回落 idle 的时限。一次检索/起草通常几十秒到几分钟，
	// 5 分钟没有新事件即认为该员工已离开该任务。
	presenceTTL = 5 * time.Minute
	// presenceTimelineCap 是每个员工保留的时间轴事件条数上限。
	presenceTimelineCap = 200
	// presenceTimelineRetention 是时间轴保留窗口（近 7 日）。
	presenceTimelineRetention = 7 * 24 * time.Hour
	// maxPresenceStreamsPerUser 是单用户并行 SSE 连接上限（design D5）。
	maxPresenceStreamsPerUser = 3
	// officeOnlineWindow 是人类员工「在线空闲」的活跃窗口（任务184/A95）。
	officeOnlineWindow = 10 * time.Minute
	// officeActivityTouchInterval 是 lastSeen 写入节流，避免认证热路径写 Map。
	officeActivityTouchInterval = 60 * time.Second
)

// presenceEntry 是聚合器内部状态（不直接出网，出网前转成 PresenceItem）。
type presenceEntry struct {
	userID     string
	tenantID   uint64
	status     types.OfficePresenceStatus
	topicLabel string
	since      time.Time
	updatedAt  time.Time
}

// presenceTimelineEvent 是内部时间轴事件（含 tenantID 供裁剪）。
type presenceTimelineEvent struct {
	id         string
	userID     string
	tenantID   uint64
	kind       string
	topicLabel string
	outcome    string
	at         time.Time
}

// PresenceSubscriber 是一个 SSE 订阅者（单用户连接）。
type PresenceSubscriber struct {
	// Ch 收到的是「需要刷新」的信号（合并后的增量由订阅者自己取快照）。
	Ch chan struct{}
	// TenantID / UserID 是该订阅者可见范围的标识。
	TenantID uint64
	UserID   string
	// closed 保护 Ch 的关闭与发送：fanout 在锁外发送时，若订阅者恰好被
	// Unsubscribe 注销，直接写已关闭的 channel 会 panic。
	// 用独立的互斥 + 标志位，而不是复用聚合器的大锁——发送不该被全局锁阻塞。
	closedMu sync.Mutex
	closed   bool
}

// trySignal 尝试向订阅者发一次「有变化」信号。
//
// 返回 false 表示该订阅者已关闭（调用方应跳过）。非阻塞：已有待处理信号时
// 合并成一次，不排队——看板只看最新状态，积压的中间态没有价值。
func (s *PresenceSubscriber) trySignal() bool {
	if s == nil {
		return false
	}
	s.closedMu.Lock()
	defer s.closedMu.Unlock()
	if s.closed {
		return false
	}
	select {
	case s.Ch <- struct{}{}:
	default:
	}
	return true
}

// closeOnce 关闭 channel 并置位（幂等）。
func (s *PresenceSubscriber) closeOnce() {
	if s == nil {
		return
	}
	s.closedMu.Lock()
	defer s.closedMu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.Ch)
}

const (
	presencePubSubChannel       = "weknora:office:presence:v1"
	presenceRedisStateKeyPrefix = "weknora:office:presence:state:"
	presenceRedisSeenKeyPrefix  = "weknora:office:presence:lastseen:"
	presenceRedisFocusKey       = "weknora:office:presence:focus"
	presenceRedisStateTTL       = 15 * time.Minute
	presenceRedisFocusTTL       = 24 * time.Hour
)

type presenceRedisRecord struct {
	Status     types.OfficePresenceStatus `json:"status"`
	TopicLabel string                     `json:"topic_label,omitempty"`
	SinceNS    int64                      `json:"since_ns"`
	UpdatedNS  int64                      `json:"updated_ns"`
}

type presenceClusterMessage struct {
	Origin     string                        `json:"origin"`
	Kind       string                        `json:"kind"` // report | touch | notify | org_changed
	TenantID   uint64                        `json:"tenant_id,omitempty"`
	UserID     string                        `json:"user_id,omitempty"`
	Status     types.OfficePresenceStatus    `json:"status,omitempty"`
	EventKind  types.OfficePresenceEventKind `json:"event_kind,omitempty"`
	TopicLabel string                        `json:"topic_label,omitempty"`
	Outcome    string                        `json:"outcome,omitempty"`
	FocusMode  bool                          `json:"focus_mode,omitempty"`
	OrgVersion uint64                        `json:"org_version,omitempty"`
	AtUnixNano int64                         `json:"at_ns,omitempty"`
}

// TeamPresenceAggregator 聚合团队实时态势与脱敏时间轴（任务215/A121：支持 Redis Pub/Sub 多副本同步）。
type TeamPresenceAggregator struct {
	mu        sync.RWMutex
	entries   map[string]*presenceEntry
	timelines map[string][]*presenceTimelineEvent
	// subscribers 是 SSE 订阅集合；按 key 计数用于「单用户 ≤3 路」限制。
	subscribers     map[*PresenceSubscriber]struct{}
	subscriberCount map[string]int
	// now 可注入，便于 TTL 单测。
	now func() time.Time
	// orgVersion 单调递增，组织/成员变更时推进（任务184/A95）。
	orgVersion atomic.Uint64
	// stateSeq 单调递增，任何工作态/在线活跃度/订阅/通知变更时推进，供快照合并缓存精准失效。
	stateSeq atomic.Uint64
	// lastSeen 记录人类员工最近活跃请求时间；每用户 60s 最多写一次。
	lastSeen        map[string]time.Time
	focusByUser     map[string]bool
	hydratedTenants map[uint64]bool
	focusHydrated   bool
	seq             uint64
	instanceID      string
	redis           *redis.Client
	bridgeOnce      sync.Once
}

// NewTeamPresenceAggregatorForContainer 构造聚合器（容器用；无外部依赖）。
func NewTeamPresenceAggregatorForContainer() *TeamPresenceAggregator {
	a := &TeamPresenceAggregator{
		entries:         make(map[string]*presenceEntry),
		timelines:       make(map[string][]*presenceTimelineEvent),
		subscribers:     make(map[*PresenceSubscriber]struct{}),
		subscriberCount: make(map[string]int),
		lastSeen:        make(map[string]time.Time),
		focusByUser:     make(map[string]bool),
		hydratedTenants: make(map[uint64]bool),
		now:             time.Now,
		instanceID:      uuid.NewString(),
	}
	a.stateSeq.Store(1)
	return a
}

// SetRedisClient 注入可选 Redis 客户端以启用多副本实时态势同步（Lite 模式下 nil 无损退化为单机）。
func (a *TeamPresenceAggregator) SetRedisClient(rdb *redis.Client) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.redis = rdb
	a.hydratedTenants = make(map[uint64]bool)
	a.focusHydrated = false
	if a.instanceID == "" {
		a.instanceID = uuid.NewString()
	}
	a.mu.Unlock()
}

func (a *TeamPresenceAggregator) persistEntryToRedis(tenantID uint64, userID string, entry presenceEntry) {
	a.mu.RLock()
	rdb := a.redis
	a.mu.RUnlock()
	if rdb == nil || tenantID == 0 || userID == "" {
		return
	}
	raw, err := json.Marshal(presenceRedisRecord{
		Status:     entry.status,
		TopicLabel: entry.topicLabel,
		SinceNS:    entry.since.UnixNano(),
		UpdatedNS:  entry.updatedAt.UnixNano(),
	})
	if err != nil {
		return
	}
	rctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	stateKey := presenceRedisStateKeyPrefix + strconvUint(tenantID)
	seenKey := presenceRedisSeenKeyPrefix + strconvUint(tenantID)
	pipe := rdb.Pipeline()
	pipe.HSet(rctx, stateKey, userID, raw)
	pipe.Expire(rctx, stateKey, presenceRedisStateTTL)
	pipe.HSet(rctx, seenKey, userID, strconvUint(uint64(entry.updatedAt.UnixNano())))
	pipe.Expire(rctx, seenKey, presenceRedisStateTTL)
	_, _ = pipe.Exec(rctx)
}

func (a *TeamPresenceAggregator) persistLastSeenToRedis(tenantID uint64, userID string, at time.Time) {
	a.mu.RLock()
	rdb := a.redis
	a.mu.RUnlock()
	if rdb == nil || tenantID == 0 || userID == "" {
		return
	}
	rctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	seenKey := presenceRedisSeenKeyPrefix + strconvUint(tenantID)
	pipe := rdb.Pipeline()
	pipe.HSet(rctx, seenKey, userID, strconvUint(uint64(at.UnixNano())))
	pipe.Expire(rctx, seenKey, presenceRedisStateTTL)
	_, _ = pipe.Exec(rctx)
}

func (a *TeamPresenceAggregator) persistFocusToRedis(userID string, focus bool) {
	a.mu.RLock()
	rdb := a.redis
	a.mu.RUnlock()
	if rdb == nil || userID == "" {
		return
	}
	rctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	if focus {
		pipe := rdb.Pipeline()
		pipe.HSet(rctx, presenceRedisFocusKey, userID, "1")
		pipe.Expire(rctx, presenceRedisFocusKey, presenceRedisFocusTTL)
		_, _ = pipe.Exec(rctx)
	} else {
		_ = rdb.HDel(rctx, presenceRedisFocusKey, userID).Err()
	}
}

func (a *TeamPresenceAggregator) ensureTenantHydrated(tenantID uint64) {
	if a == nil || tenantID == 0 {
		return
	}
	a.mu.RLock()
	rdb := a.redis
	done := a.hydratedTenants != nil && a.hydratedTenants[tenantID]
	a.mu.RUnlock()
	if rdb == nil || done {
		return
	}

	rctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	stateMap, errState := rdb.HGetAll(rctx, presenceRedisStateKeyPrefix+strconvUint(tenantID)).Result()
	seenMap, errSeen := rdb.HGetAll(rctx, presenceRedisSeenKeyPrefix+strconvUint(tenantID)).Result()
	if errState != nil && errSeen != nil {
		return
	}

	a.mu.Lock()
	if a.hydratedTenants == nil {
		a.hydratedTenants = make(map[uint64]bool)
	}
	if !a.hydratedTenants[tenantID] {
		for uid, raw := range stateMap {
			var rec presenceRedisRecord
			if json.Unmarshal([]byte(raw), &rec) != nil || rec.UpdatedNS <= 0 {
				continue
			}
			key := presenceKey(tenantID, uid)
			updated := time.Unix(0, rec.UpdatedNS)
			if cur := a.entries[key]; cur == nil || updated.After(cur.updatedAt) {
				since := updated
				if rec.SinceNS > 0 {
					since = time.Unix(0, rec.SinceNS)
				}
				a.entries[key] = &presenceEntry{
					userID:     uid,
					tenantID:   tenantID,
					status:     rec.Status,
					topicLabel: rec.TopicLabel,
					since:      since,
					updatedAt:  updated,
				}
			}
		}
		for uid, rawNS := range seenMap {
			var ns uint64
			for i := 0; i < len(rawNS); i++ {
				if rawNS[i] < '0' || rawNS[i] > '9' {
					ns = 0
					break
				}
				ns = ns*10 + uint64(rawNS[i]-'0')
			}
			if ns == 0 {
				continue
			}
			key := presenceKey(tenantID, uid)
			seen := time.Unix(0, int64(ns))
			if cur, ok := a.lastSeen[key]; !ok || seen.After(cur) {
				a.lastSeen[key] = seen
			}
		}
		a.hydratedTenants[tenantID] = true
	}
	a.mu.Unlock()
}

func (a *TeamPresenceAggregator) ensureFocusHydrated() {
	if a == nil {
		return
	}
	a.mu.RLock()
	rdb := a.redis
	done := a.focusHydrated
	a.mu.RUnlock()
	if rdb == nil || done {
		return
	}

	rctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	focusMap, err := rdb.HGetAll(rctx, presenceRedisFocusKey).Result()
	if err != nil {
		return
	}
	a.mu.Lock()
	if !a.focusHydrated {
		if a.focusByUser == nil {
			a.focusByUser = make(map[string]bool)
		}
		for uid, val := range focusMap {
			if val == "1" {
				a.focusByUser[uid] = true
			}
		}
		a.focusHydrated = true
	}
	a.mu.Unlock()
}

// StartRedisBridge 启动跨副本 Pub/Sub 监听协程，直到 ctx 取消自动退出。
func (a *TeamPresenceAggregator) StartRedisBridge(ctx context.Context) {
	if a == nil {
		return
	}
	a.mu.RLock()
	rdb := a.redis
	a.mu.RUnlock()
	if rdb == nil {
		return
	}
	a.bridgeOnce.Do(func() {
		pubsub := rdb.Subscribe(ctx, presencePubSubChannel)
		// Wait briefly for subscription confirmation so immediate tests observe zero race.
		_, _ = pubsub.ReceiveTimeout(ctx, 200*time.Millisecond)
		ch := pubsub.Channel()
		go func() {
			defer func() { _ = pubsub.Close() }()
			for {
				select {
				case <-ctx.Done():
					return
				case msg, ok := <-ch:
					if !ok {
						return
					}
					a.applyClusterMessage(msg.Payload)
				}
			}
		}()
	})
}

func (a *TeamPresenceAggregator) publishCluster(msg presenceClusterMessage) {
	a.mu.RLock()
	rdb := a.redis
	origin := a.instanceID
	a.mu.RUnlock()
	if rdb == nil {
		return
	}
	msg.Origin = origin
	raw, err := json.Marshal(msg)
	if err != nil {
		return
	}
	pctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	_ = rdb.Publish(pctx, presencePubSubChannel, raw).Err()
}

func (a *TeamPresenceAggregator) applyClusterMessage(payload string) {
	var msg presenceClusterMessage
	if err := json.Unmarshal([]byte(payload), &msg); err != nil {
		return
	}
	a.mu.RLock()
	selfID := a.instanceID
	a.mu.RUnlock()
	if msg.Origin == "" || msg.Origin == selfID {
		return
	}
	at := a.now()
	if msg.AtUnixNano > 0 {
		at = time.Unix(0, msg.AtUnixNano)
	}

	switch msg.Kind {
	case "report":
		if msg.UserID == "" {
			return
		}
		key := presenceKey(msg.TenantID, msg.UserID)
		a.mu.Lock()
		a.lastSeen[key] = at
		prev, ok := a.entries[key]
		if ok && prev.status == msg.Status && msg.Status != types.OfficeStatusIdle {
			prev.updatedAt = at
			if msg.TopicLabel != "" {
				prev.topicLabel = msg.TopicLabel
			}
		} else {
			a.entries[key] = &presenceEntry{
				userID:     msg.UserID,
				tenantID:   msg.TenantID,
				status:     msg.Status,
				topicLabel: msg.TopicLabel,
				since:      at,
				updatedAt:  at,
			}
		}
		if msg.Status != types.OfficeStatusIdle || msg.EventKind != "" {
			a.appendTimelineLocked(types.OfficePresenceReport{
				TenantID: msg.TenantID,
				UserID:   msg.UserID,
				Kind:     msg.EventKind,
				Outcome:  msg.Outcome,
				At:       at,
			}, msg.TopicLabel, at)
		}
		a.mu.Unlock()
		a.stateSeq.Add(1)
		a.fanout()
	case "touch":
		if msg.TenantID != 0 && msg.UserID != "" {
			a.mu.Lock()
			a.lastSeen[presenceKey(msg.TenantID, msg.UserID)] = at
			a.mu.Unlock()
			a.stateSeq.Add(1)
		}
	case "org_changed":
		for {
			cur := a.orgVersion.Load()
			target := msg.OrgVersion
			if target <= cur {
				target = cur + 1
			}
			if a.orgVersion.CompareAndSwap(cur, target) {
				break
			}
		}
		a.stateSeq.Add(1)
		a.fanout()
	case "notify":
		a.stateSeq.Add(1)
		a.fanout()
	case "focus":
		if msg.UserID != "" {
			a.mu.Lock()
			if a.focusByUser == nil {
				a.focusByUser = make(map[string]bool)
			}
			if msg.FocusMode {
				a.focusByUser[msg.UserID] = true
			} else {
				delete(a.focusByUser, msg.UserID)
			}
			if msg.TenantID != 0 {
				a.lastSeen[presenceKey(msg.TenantID, msg.UserID)] = at
			}
			a.mu.Unlock()
			a.stateSeq.Add(1)
			a.fanout()
		}
	}
}

// presenceKey 用租户 + 用户唯一定位一条状态。
func presenceKey(tenantID uint64, userID string) string {
	return strconvUint(tenantID) + ":" + userID
}

// Report 接收一次业务活动并更新状态与时间轴。
//
// 这是业务侧唯一入口：只收 userID / tenantID / kind / 原始主题，
// **原文在进入本函数后立即脱敏**，原件不保留。
func (a *TeamPresenceAggregator) Report(ctx context.Context, report types.OfficePresenceReport) {
	if a == nil || report.UserID == "" {
		return
	}
	a.TouchUserActivity(report.TenantID, report.UserID)
	at := report.At
	if at.IsZero() {
		at = a.now()
	}
	status := types.OfficeStatusFromKind(report.Kind)
	topic := sanitizePresenceTopic(report.Topic)
	key := presenceKey(report.TenantID, report.UserID)

	a.mu.Lock()
	prev, ok := a.entries[key]
	// 同一状态重复上报时保留原 since（避免看板「刚变过」的抖动）。
	if ok && prev.status == status && status != types.OfficeStatusIdle {
		prev.updatedAt = at
		if topic != "" {
			prev.topicLabel = topic
		}
	} else {
		a.entries[key] = &presenceEntry{
			userID:     report.UserID,
			tenantID:   report.TenantID,
			status:     status,
			topicLabel: topic,
			since:      at,
			updatedAt:  at,
		}
	}
	// 时间轴只记「有产出含义」的事件：结束类事件与错误也记（失败也要能追溯），
	// 但 idle 回落本身不写事件（否则每次 TTL 都刷一条噪声）。
	if status != types.OfficeStatusIdle || report.Kind != "" {
		a.appendTimelineLocked(report, topic, at)
	}
	savedEntry := *a.entries[key]
	a.mu.Unlock()
	a.stateSeq.Add(1)

	a.persistEntryToRedis(report.TenantID, report.UserID, savedEntry)
	a.fanout()
	a.publishCluster(presenceClusterMessage{
		Kind:       "report",
		TenantID:   report.TenantID,
		UserID:     report.UserID,
		Status:     status,
		EventKind:  report.Kind,
		TopicLabel: topic,
		Outcome:    report.Outcome,
		AtUnixNano: at.UnixNano(),
	})
}

// appendTimelineLocked 追加一条时间轴事件并修剪（调用方持锁）。
func (a *TeamPresenceAggregator) appendTimelineLocked(
	report types.OfficePresenceReport, topic string, at time.Time,
) {
	key := presenceKey(report.TenantID, report.UserID)
	kind := types.TimelineKindFor(report.Kind)
	outcome := report.Outcome
	if outcome == "" {
		if report.Kind == types.PresenceEventError {
			outcome = "failed"
		} else if strings.HasSuffix(string(report.Kind), "_end") {
			outcome = "success"
		} else {
			outcome = "pending"
		}
	}
	a.seq++
	event := &presenceTimelineEvent{
		id:         "tl-" + strconvUint(a.seq),
		userID:     report.UserID,
		tenantID:   report.TenantID,
		kind:       kind,
		topicLabel: topic,
		outcome:    outcome,
		at:         at,
	}
	events := append(a.timelines[key], event)
	// 修剪：先按保留窗口，再按条数上限。
	cutoff := at.Add(-presenceTimelineRetention)
	trimmed := events[:0]
	for _, ev := range events {
		if ev.at.After(cutoff) {
			trimmed = append(trimmed, ev)
		}
	}
	if len(trimmed) > presenceTimelineCap {
		trimmed = trimmed[len(trimmed)-presenceTimelineCap:]
	}
	a.timelines[key] = trimmed
}

// sanitizePresenceTopic 把原始主题脱敏成可出网的摘要。
//
// 规则（保守到「宁可信息更少」）：
//   - 去控制字符、压空白；
//   - 截断到 48 rune；
//   - 去掉引号包裹的整句（引用原文最常见形态）；
//   - 命中「密级」类词时整体替换为固定占位，不保留任何片段。
//
// 注意这里**不**做「保留前 N 字」式的部分脱敏——半句话同样可能泄露。
// SanitizePresenceTopic 把原始主题脱敏成可出网的摘要（≤48 rune）。
func SanitizePresenceTopic(raw string) string {
	return sanitizePresenceTopic(raw)
}

// SanitizeAIOutputSummary 对 AI 工位最新步骤/产出摘要执行双重脱敏：
//  1. ApplyAgentOutputGuardrail 拦截/打码手机号、身份证、银行卡、密钥等敏感实体；
//  2. 剥离引号包裹的原始提问/引用片段、密级敏感词以及个人库名/复合标识符（MyPrivateVault、snake_case、kebab-case）；
//  3. 按 UTF-8 rune 截断至 ≤80 字符。
func SanitizeAIOutputSummary(
	ctx context.Context, settings interfaces.SystemSettingService, raw string,
) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	guarded, _ := ApplyAgentOutputGuardrail(ctx, settings, nil, trimmed, "", "")
	// R15-P1-04: Cross-colleague presence summaries broadcast to all department/company peers,
	// so PII/secrets (11-digit phone numbers, ID cards, API keys, DSNs) must ALWAYS be masked
	// unconditionally even when settings == nil or ENTERPRISE_AGENT_OUTPUT_GUARD env is unset.
	guarded = agent.MaskSensitiveOutput(guarded)
	cleaned := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 {
			return -1
		}
		return r
	}, guarded)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	for _, pair := range [][2]string{{"“", "”"}, {"\"", "\""}, {"「", "」"}, {"『", "』"}} {
		for {
			i := strings.Index(cleaned, pair[0])
			if i < 0 {
				break
			}
			rest := cleaned[i+len(pair[0]):]
			j := strings.Index(rest, pair[1])
			if j < 0 {
				break
			}
			cleaned = strings.TrimSpace(cleaned[:i] + " " + rest[j+len(pair[1]):])
		}
	}
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if cleaned == "" {
		return ""
	}
	if containsSensitiveTopicWord(cleaned) {
		return "涉密内容（已脱敏）"
	}
	if looksLikeIdentifier(cleaned) {
		return "涉密内容（已脱敏）"
	}
	tokens := strings.Fields(cleaned)
	if len(tokens) > 1 {
		kept := make([]string, 0, len(tokens))
		for _, tok := range tokens {
			// Preserve guardrail redaction placeholders such as [REDACTED] / 138****5678, redact identifier tokens.
			if strings.Contains(tok, "****") || strings.HasPrefix(tok, "[") {
				kept = append(kept, tok)
				continue
			}
			if looksLikeIdentifier(tok) {
				kept = append(kept, "[已脱敏]")
				continue
			}
			kept = append(kept, tok)
		}
		cleaned = strings.Join(kept, " ")
	}
	return truncatePresenceRunes(cleaned, types.OfficeAIOutputSummaryMaxRunes)
}

func sanitizePresenceTopic(raw string) string {
	topic := strings.TrimSpace(raw)
	if topic == "" {
		return ""
	}
	// 去掉换行/制表/控制字符，压成单行。
	topic = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 {
			return -1
		}
		return r
	}, topic)
	topic = strings.Join(strings.Fields(topic), " ")
	// 去掉引号包裹的整句（原文引用的典型形态）。
	for _, pair := range [][2]string{{"“", "”"}, {"\"", "\""}, {"「", "」"}, {"『", "』"}} {
		if i := strings.Index(topic, pair[0]); i >= 0 {
			if j := strings.LastIndex(topic, pair[1]); j > i {
				topic = strings.TrimSpace(topic[:i] + topic[j+len(pair[1]):])
			}
		}
	}
	if topic == "" {
		return ""
	}
	if containsSensitiveTopicWord(topic) {
		return "涉密内容（已脱敏）"
	}
	// 任务180/A91 隐私铁律：**驼峰/下划线/连字符拼接的复合标识符**一律打码。
	// 这类形态几乎必然是个人库名、项目代号或实体键（如 MyPrivateVault、
	// my_private_vault、private-vault），而不是人类可读的任务主题。
	// 宁可少展示一条主题，也不能把标识符送上别人的看板。
	if looksLikeIdentifier(topic) {
		return "涉密内容（已脱敏）"
	}
	return truncatePresenceRunes(topic, types.OfficePresenceTopicMaxRunes)
}

// sensitiveTopicWords 是主题里一旦出现就整体打码的词。
var sensitiveTopicWords = []string{
	"密码", "口令", "密钥", "身份证", "银行卡", "工资条",
	"password", "secret", "token", "api key", "apikey",
}

// looksLikeIdentifier 判断主题是否形如「复合标识符」而非自然语言。
//
// 判据（任一成立即视为标识符）：
//   - 含下划线或连字符（自然中文主题几乎不会出现）；
//   - 内部含大写字母且不是全大写（MyPrivateVault / camelCase 项目代号）；
//   - 无空格且长度 ≥ 12 的纯 ASCII（长串英文标识符）。
func looksLikeIdentifier(topic string) bool {
	if topic == "" {
		return false
	}
	if strings.ContainsAny(topic, "_-") {
		return true
	}
	hasUpper, hasLower, onlyASCII, hasSpace := false, false, true, false
	for _, r := range topic {
		switch {
		case r == ' ':
			hasSpace = true
		case r >= 'A' && r <= 'Z':
			hasUpper = true
		case r >= 'a' && r <= 'z':
			hasLower = true
		case r > 127:
			onlyASCII = false
		}
	}
	// 驼峰：同时有大写与小写（自然英文句子也能命中，但这些通常是标识符；
	// 保守起见仍打码——主题只是看板摘要，丢了不影响任务本身）。
	if hasUpper && hasLower && onlyASCII {
		return true
	}
	if onlyASCII && !hasSpace && len(topic) >= 12 {
		return true
	}
	return false
}

func containsSensitiveTopicWord(topic string) bool {
	lower := strings.ToLower(topic)
	for _, w := range sensitiveTopicWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

// truncateRunes 按 rune 截断并加省略号（不会切碎多字节字符）。
func truncatePresenceRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "…"
}

// snapshotLocked 把内部状态转成白名单 DTO（调用方持锁）。
func (a *TeamPresenceAggregator) snapshotLocked(
	tenantID uint64, userID string, now time.Time,
) *types.PresenceItem {
	key := presenceKey(tenantID, userID)
	entry, ok := a.entries[key]
	status := types.OfficeStatusIdle
	var sinceText, updatedText, topic string
	if ok && entry != nil {
		// TTL：超过时限自动回落 idle（读时判定，无需后台清理线程）。
		if now.Sub(entry.updatedAt) > presenceTTL && entry.status != types.OfficeStatusIdle {
			status = types.OfficeStatusIdle
			sinceText = now.Format(time.RFC3339)
			updatedText = sinceText
		} else {
			status = entry.status
			sinceText = entry.since.Format(time.RFC3339)
			updatedText = entry.updatedAt.Format(time.RFC3339)
			topic = entry.topicLabel
			// 回落后不再展示上一个任务的脱敏主题。
			if status == types.OfficeStatusIdle {
				topic = ""
			}
		}
	} else {
		sinceText = now.Format(time.RFC3339)
		updatedText = sinceText
	}
	item := &types.PresenceItem{
		UserID:      userID,
		Status:      status,
		ScreenBadge: types.OfficeBadgeFor(status),
		TopicLabel:  topic,
		Since:       sinceText,
		UpdatedAt:   updatedText,
		SeatKind:    types.OfficeSeatKindHuman,
		JobCategory: types.JobCategoryGeneral,
	}
	online := now.Sub(a.lastSeen[key]) <= officeOnlineWindow || a.subscriberCount[key] > 0
	switch {
	case status != types.OfficeStatusIdle:
		item.OnlineState = types.OfficeOnlineWorking
	case online:
		item.OnlineState = types.OfficeOnlineIdle
	default:
		item.OnlineState = types.OfficeOnlineOffline
	}
	if status == types.OfficeStatusIdle {
		item.ScreenBadge = types.OfficeBadgeFor(types.OfficeStatusIdle)
	}
	if a.focusByUser != nil && a.focusByUser[userID] {
		item.FocusMode = true
		if status == types.OfficeStatusIdle {
			item.ScreenBadge = "专注勿扰"
		}
	}
	return item
}

// SnapshotFor 返回指定 (tenant,user) 的白名单态势项。
func (a *TeamPresenceAggregator) SnapshotFor(
	tenantID uint64, userID string, now time.Time,
) *types.PresenceItem {
	if a == nil {
		return nil
	}
	a.ensureTenantHydrated(tenantID)
	a.ensureFocusHydrated()
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.snapshotLocked(tenantID, userID, now)
}

// TimelineFor 返回指定 (tenant,user) 的脱敏时间轴与计数（近 7 日）。
func (a *TeamPresenceAggregator) TimelineFor(
	tenantID uint64, userID string, now time.Time,
) ([]*types.TimelineEvent, types.OfficeTimelineCounters) {
	if a == nil {
		return nil, types.OfficeTimelineCounters{}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()

	key := presenceKey(tenantID, userID)
	raw := a.timelines[key]
	todayStart := startOfDay(now)
	out := make([]*types.TimelineEvent, 0, len(raw))
	var counters types.OfficeTimelineCounters
	// 按**发生时间**倒序输出（最新在前）。不能按追加顺序倒排：
	// 业务侧可能乱序上报（补录/延迟事件），追加顺序不等于时间顺序。
	ordered := make([]*presenceTimelineEvent, 0, len(raw))
	for _, ev := range raw {
		if ev != nil {
			ordered = append(ordered, ev)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].at.After(ordered[j].at) })
	for _, ev := range ordered {
		out = append(out, &types.TimelineEvent{
			ID:         ev.id,
			Kind:       ev.kind,
			Label:      types.TimelineLabelFor(ev.kind),
			TopicLabel: ev.topicLabel,
			Outcome:    ev.outcome,
			At:         ev.at.Format(time.RFC3339),
		})
		isToday := !ev.at.Before(todayStart)
		counters.WeekEvents++
		if isToday {
			counters.TodayEvents++
		}
		switch ev.kind {
		case "search":
			counters.WeekSearches++
			if isToday {
				counters.TodaySearches++
			}
		case "draft":
			counters.WeekDrafts++
			if isToday {
				counters.TodayDrafts++
			}
		case "query":
			counters.WeekQueries++
			if isToday {
				counters.TodayQueries++
			}
		case "image":
			counters.WeekImages++
			if isToday {
				counters.TodayImages++
			}
		case "approval":
			counters.WeekApprovals++
			if isToday {
				counters.TodayApprovals++
			}
		}
	}
	return out, counters
}

// Subscribe 注册一个 SSE 订阅者；超过单用户上限时返回 nil（调用方回 429）。
//
// 单用户 ≤3 路：同一 (tenant,user) 的第 4 路被拒。多开标签页是常见误用，
// 无上限会让内存与推送量随标签页数线性增长。
func (a *TeamPresenceAggregator) Subscribe(tenantID uint64, userID string) *PresenceSubscriber {
	if a == nil {
		return nil
	}
	key := presenceKey(tenantID, userID)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.subscriberCount[key] >= maxPresenceStreamsPerUser {
		return nil
	}
	sub := &PresenceSubscriber{Ch: make(chan struct{}, 1), TenantID: tenantID, UserID: userID}
	a.subscribers[sub] = struct{}{}
	a.subscriberCount[key]++
	a.stateSeq.Add(1)
	return sub
}

// Unsubscribe 注销订阅者并释放计数（断线清理的入口）。
func (a *TeamPresenceAggregator) Unsubscribe(sub *PresenceSubscriber) {
	if a == nil || sub == nil {
		return
	}
	key := presenceKey(sub.TenantID, sub.UserID)
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.subscribers[sub]; !ok {
		return
	}
	delete(a.subscribers, sub)
	if a.subscriberCount[key] > 0 {
		a.subscriberCount[key]--
	}
	if a.subscriberCount[key] == 0 {
		delete(a.subscriberCount, key)
	}
	a.stateSeq.Add(1)
	// 用 closeOnce 而不是裸 close：fanout 可能正在锁外对同一个 sub 发送。
	sub.closeOnce()
}

// SubscriberCount 返回某 (tenant,user) 的当前连接数（测试与诊断用）。
func (a *TeamPresenceAggregator) SubscriberCount(tenantID uint64, userID string) int {
	if a == nil {
		return 0
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.subscriberCount[presenceKey(tenantID, userID)]
}

// SetFocusMode 更新指定员工的专注勿扰状态并触发单调序号递增与多实例广播（任务224/P1-12）。
func (a *TeamPresenceAggregator) SetFocusMode(tenantID uint64, userID string, focus bool) {
	if a == nil || strings.TrimSpace(userID) == "" {
		return
	}
	uid := strings.TrimSpace(userID)
	now := a.now()
	a.mu.Lock()
	if a.focusByUser == nil {
		a.focusByUser = make(map[string]bool)
	}
	if focus {
		a.focusByUser[uid] = true
	} else {
		delete(a.focusByUser, uid)
	}
	if tenantID != 0 {
		if a.lastSeen == nil {
			a.lastSeen = make(map[string]time.Time)
		}
		a.lastSeen[presenceKey(tenantID, uid)] = now
	}
	a.mu.Unlock()
	a.stateSeq.Add(1)
	a.persistFocusToRedis(uid, focus)
	if tenantID != 0 {
		a.persistLastSeenToRedis(tenantID, uid, now)
	}
	a.fanout()
	a.publishCluster(presenceClusterMessage{
		Kind:       "focus",
		TenantID:   tenantID,
		UserID:     uid,
		FocusMode:  focus,
		AtUnixNano: now.UnixNano(),
	})
}

// IsUserFocusing 返回员工当前是否处于专注勿扰模式。
func (a *TeamPresenceAggregator) IsUserFocusing(userID string) bool {
	if a == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	a.ensureFocusHydrated()
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.focusByUser != nil && a.focusByUser[strings.TrimSpace(userID)]
}

// NotifyChanged 让外部（如指令服务）显式触发一次 SSE 刷新。
//
// 用途：指令下发/已读/回复/完结都会改变 pending_directive_count 与角标，
// 但那不是「工作态」变化，不该写进 presence 状态机；这里只唤醒订阅者，
// 让它们重新拉快照即可。
func (a *TeamPresenceAggregator) NotifyChanged() {
	if a == nil {
		return
	}
	a.stateSeq.Add(1)
	a.fanout()
	a.publishCluster(presenceClusterMessage{Kind: "notify"})
}

// TouchUserActivity 记录人类员工最近活跃时间（任务184/A95）。
// 认证中间件每次已鉴权请求调用；60s 节流，零 DB 压力。
func (a *TeamPresenceAggregator) TouchUserActivity(tenantID uint64, userID string) {
	if a == nil || tenantID == 0 || userID == "" {
		return
	}
	key := presenceKey(tenantID, userID)
	now := a.now()
	a.mu.Lock()
	if previous, ok := a.lastSeen[key]; ok && now.Sub(previous) < officeActivityTouchInterval {
		a.mu.Unlock()
		return
	}
	a.lastSeen[key] = now
	a.mu.Unlock()
	a.stateSeq.Add(1)
	a.persistLastSeenToRedis(tenantID, userID, now)
	a.publishCluster(presenceClusterMessage{
		Kind:       "touch",
		TenantID:   tenantID,
		UserID:     userID,
		AtUnixNano: now.UnixNano(),
	})
}

// IsUserOnline 判断员工是否在线：最近活跃 10 分钟内或存在活跃 SSE 订阅。
func (a *TeamPresenceAggregator) IsUserOnline(tenantID uint64, userID string, now time.Time) bool {
	if a == nil {
		return false
	}
	a.ensureTenantHydrated(tenantID)
	key := presenceKey(tenantID, userID)
	a.mu.RLock()
	last, ok := a.lastSeen[key]
	onlineByStream := a.subscriberCount[key] > 0
	a.mu.RUnlock()
	return (ok && now.Sub(last) <= officeOnlineWindow) || onlineByStream
}

// NotifyOrgChanged 任务184/A95：组织/成员变更时推进 org_version 并广播。
func (a *TeamPresenceAggregator) NotifyOrgChanged(companyTenantID uint64, reason string) {
	if a == nil {
		return
	}
	ver := a.orgVersion.Add(1)
	a.stateSeq.Add(1)
	logger.Infof(context.Background(), "office org changed: company=%d version=%d reason=%s",
		companyTenantID, ver, reason)
	a.fanout()
	a.publishCluster(presenceClusterMessage{
		Kind:       "org_changed",
		TenantID:   companyTenantID,
		OrgVersion: ver,
	})
}

// OrgVersion 返回当前单调组织版本。
func (a *TeamPresenceAggregator) OrgVersion() uint64 {
	if a == nil {
		return 0
	}
	return a.orgVersion.Load()
}

// StateVersion 返回当前单调态势序列号（任意上报/活跃度/订阅/组织变化时递增）。
func (a *TeamPresenceAggregator) StateVersion() uint64 {
	if a == nil {
		return 0
	}
	return a.stateSeq.Load()
}

// Now 返回当前聚合器时钟时间（nil 接收者或未注入时钟时安全回退 time.Now）。
func (a *TeamPresenceAggregator) Now() time.Time {
	if a == nil || a.now == nil {
		return time.Now()
	}
	return a.now()
}

// fanout 通知所有订阅者「有变化」。非阻塞写：订阅者处理不过来时合并成一次。
func (a *TeamPresenceAggregator) fanout() {
	a.mu.RLock()
	subs := make([]*PresenceSubscriber, 0, len(a.subscribers))
	for sub := range a.subscribers {
		subs = append(subs, sub)
	}
	a.mu.RUnlock()
	for _, sub := range subs {
		// trySignal 内部持订阅者自己的锁：已注销的订阅者安全跳过，
		// 不会写已关闭的 channel。
		sub.trySignal()
	}
}

// startOfDay 返回当天 00:00（本地时区，与用户「今日」直觉一致）。
func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// strconvUint 是 strconv.FormatUint 的小包装（避免在导图里多引一个包名冲突）。
func strconvUint(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// logPresenceWarn 是聚合器的告警出口（保持 logger 引用的单一位置）。
func logPresenceWarn(ctx context.Context, format string, args ...interface{}) {
	logger.Warnf(ctx, format, args...)
}
