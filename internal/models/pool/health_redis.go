package pool

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// 任务148/A74 缺口③：多副本共享冷却（设计 R6 / §4.3「多副本共享熔断态」）。
// 工单 #8 加固：RecordFailure 通过单条 Lua 脚本原子递增并写入冷却时间，消除
// HINCRBY 与 HSET 之间的竞态窗口；Redis 断连期间记入本地 dirty 集合，恢复时主动回推。

// RedisHealth 用 Redis 共享成员冷却状态。
type RedisHealth struct {
	client *redis.Client
	prefix string
	// fallback 在 Redis 出错时接管，保证对话不因统计/熔断组件故障而中断。
	fallback *MemoryHealth
	// dirty 仅记录 Redis 写入真正失败期间产生的本地状态，供 Redis 恢复后回推，
	// 不会把已被其他副本 ClearCooldown 的健康成员误复活。
	dirtyMu sync.Mutex
	dirty   map[string]Health
}

// NewRedisHealth builds a Redis-backed store. client 为 nil 时返回纯内存实现。
func NewRedisHealth(client *redis.Client, prefix string) HealthStore {
	if client == nil {
		return NewMemoryHealth()
	}
	return &RedisHealth{
		client:   client,
		prefix:   prefix,
		fallback: NewMemoryHealth(),
		dirty:    make(map[string]Health),
	}
}

const (
	redisFailuresField = "failures"
	redisUntilField    = "until"
	redisLastErrField  = "last_error"
	redisHealthTTLSec  = 24 * 3600
)

var recordFailureScript = redis.NewScript(`
local failures = redis.call('HINCRBY', KEYS[1], 'failures', 1)
redis.call('HSET', KEYS[1], 'last_error', ARGV[3])
local threshold = tonumber(ARGV[1])
local outcome = ARGV[2]
local nowUnix = tonumber(ARGV[4])
local baseSec = tonumber(ARGV[5])
local untilUnix = 0
if outcome == 'unauthorized' or failures >= threshold then
	local dur = baseSec
	if outcome == 'unauthorized' then
		if 900 > dur then dur = 900 end
	elseif outcome == 'rate_limited' then
		if dur < 30 then dur = 30 elseif dur > 60 then dur = 60 end
	elseif outcome == 'unavailable' then
		local streak = failures
		if streak < 1 then streak = 1 end
		local i = 1
		while i < streak do
			dur = dur * 2
			if dur >= 300 then dur = 300; break end
			i = i + 1
		end
		if dur > 300 then dur = 300 end
	end
	untilUnix = nowUnix + dur
	redis.call('HSET', KEYS[1], 'until', tostring(untilUnix))
end
redis.call('EXPIRE', KEYS[1], tonumber(ARGV[6]))
return {failures, untilUnix}
`)

func outcomeNameForScript(o Outcome) string {
	switch o {
	case OutcomeUnauthorized:
		return "unauthorized"
	case OutcomeRateLimited:
		return "rate_limited"
	case OutcomeUnavailable:
		return "unavailable"
	default:
		return "default"
	}
}

func (r *RedisHealth) key(memberID string) string {
	return fmt.Sprintf("%s:%s", r.prefix, memberID)
}

func (r *RedisHealth) markDirty(memberID string, h Health) {
	r.dirtyMu.Lock()
	r.dirty[memberID] = h
	r.dirtyMu.Unlock()
}

func (r *RedisHealth) clearDirty(memberID string) {
	r.dirtyMu.Lock()
	delete(r.dirty, memberID)
	r.dirtyMu.Unlock()
}

// syncDirtyOnRecovery 将 Redis 断连期间积压的本地失败状态回推到 Redis。
func (r *RedisHealth) syncDirtyOnRecovery(ctx context.Context, now time.Time) {
	r.dirtyMu.Lock()
	if len(r.dirty) == 0 {
		r.dirtyMu.Unlock()
		return
	}
	snapshot := make(map[string]Health, len(r.dirty))
	for id, h := range r.dirty {
		snapshot[id] = h
	}
	r.dirtyMu.Unlock()

	for id, h := range snapshot {
		if h.ConsecutiveFailures <= 0 && !h.Until.After(now) {
			r.clearDirty(id)
			continue
		}
		fields := map[string]any{
			redisFailuresField: strconv.Itoa(h.ConsecutiveFailures),
			redisLastErrField:  h.LastError,
		}
		if h.Until.After(now) {
			fields[redisUntilField] = strconv.FormatInt(h.Until.Unix(), 10)
		}
		pipe := r.client.TxPipeline()
		pipe.HSet(ctx, r.key(id), fields)
		pipe.Expire(ctx, r.key(id), 24*time.Hour)
		if _, err := pipe.Exec(ctx); err == nil {
			r.clearDirty(id)
		}
	}
}

// Snapshot 读取一批成员的状态；单个成员读失败时回落到内存值。
func (r *RedisHealth) Snapshot(ctx context.Context, memberIDs []string) map[string]Health {
	out := make(map[string]Health, len(memberIDs))
	if len(memberIDs) == 0 {
		return out
	}
	now := time.Now()
	// 若之前 Redis 曾断连且现已恢复，先把断连期积压的本地冷却状态回推，再读合并视图。
	r.syncDirtyOnRecovery(ctx, now)

	pipe := r.client.Pipeline()
	type pending struct {
		id  string
		cmd *redis.MapStringStringCmd
	}
	pendingCmds := make([]pending, 0, len(memberIDs))
	for _, id := range memberIDs {
		pendingCmds = append(pendingCmds, pending{id: id, cmd: pipe.HGetAll(ctx, r.key(id))})
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		// Redis 不可用：整体降级到内存，保持与单机一致的行为。
		return r.fallback.Snapshot(ctx, memberIDs)
	}

	now = time.Now()
	for _, p := range pendingCmds {
		values, err := p.cmd.Result()
		if err != nil || len(values) == 0 {
			out[p.id] = Health{MemberID: p.id}
			continue
		}
		failures, _ := strconv.Atoi(values[redisFailuresField])
		until := time.Time{}
		if raw := values[redisUntilField]; raw != "" {
			if unix, err := strconv.ParseInt(raw, 10, 64); err == nil {
				until = time.Unix(unix, 0)
			}
		}
		out[p.id] = Health{
			MemberID:            p.id,
			Cooling:             until.After(now),
			Until:               until,
			ConsecutiveFailures: failures,
			LastError:           values[redisLastErrField],
		}
	}
	return out
}

// RecordSuccess 清除失败计数与冷却。
func (r *RedisHealth) RecordSuccess(ctx context.Context, memberID string) {
	r.fallback.RecordSuccess(ctx, memberID)
	r.clearDirty(memberID)
	if err := r.client.Del(ctx, r.key(memberID)).Err(); err != nil {
		// 删不掉不影响正确性：下一次失败会重新写入。
		_ = err
	}
}

// RecordFailure 通过单条 Lua 脚本原子累加失败次数并在达阈值时写入冷却到期时间（#8）。
func (r *RedisHealth) RecordFailure(
	ctx context.Context, memberID string, outcome Outcome, message string, threshold int, base time.Duration,
) Health {
	// 先在本地累计，作为 Redis 不可用时的降级基线。
	local := r.fallback.RecordFailure(ctx, memberID, outcome, message, threshold, base)

	if threshold <= 0 {
		threshold = 2
	}
	baseSec := int64(base / time.Second)
	if baseSec <= 0 {
		baseSec = 60
	}
	now := time.Now()
	res, err := recordFailureScript.Run(
		ctx, r.client, []string{r.key(memberID)},
		threshold,
		outcomeNameForScript(outcome),
		message,
		now.Unix(),
		baseSec,
		redisHealthTTLSec,
	).Int64Slice()
	if err != nil || len(res) < 2 {
		r.markDirty(memberID, local)
		return local
	}
	r.clearDirty(memberID)
	failures := int(res[0])
	var until time.Time
	if res[1] > 0 {
		until = time.Unix(res[1], 0)
	}
	return Health{
		MemberID:            memberID,
		Cooling:             until.After(time.Now()),
		Until:               until,
		ConsecutiveFailures: failures,
		LastError:           message,
	}
}

// ClearCooldown 删除整条记录（管理端「手动解除冷却」）。
func (r *RedisHealth) ClearCooldown(ctx context.Context, memberID string) {
	r.fallback.ClearCooldown(ctx, memberID)
	r.clearDirty(memberID)
	_ = r.client.Del(ctx, r.key(memberID)).Err()
}
