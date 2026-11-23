package pool

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// 任务148/A74 缺口③：多副本共享冷却（设计 R6 / §4.3「多副本共享熔断态」）。
//
// 内存版在单机 Lite 部署下完全够用；但多副本时它是**每进程一份**——A 节点
// 发现某渠道 429，B、C 节点仍然会继续撞同一家，等于熔断失效、把限流放大 N 倍。
//
// 这里用 Redis Hash + TTL 存每个成员的 (失败次数, 冷却到期时间)：
//   - 任意副本写入，所有副本下一次 Snapshot 就能看到；
//   - 冷却到期由 TTL 自然消失，不需要清理任务；
//   - Redis 不可用时**降级到内存**而不是报错——熔断是保护机制，不能成为新的
//     故障点（fail-open 到内存，行为与单机一致）。

// RedisHealth 用 Redis 共享成员冷却状态。
type RedisHealth struct {
	client *redis.Client
	prefix string
	// fallback 在 Redis 出错时接管，保证对话不因统计/熔断组件故障而中断。
	fallback *MemoryHealth
}

// NewRedisHealth builds a Redis-backed store. client 为 nil 时返回纯内存实现。
func NewRedisHealth(client *redis.Client, prefix string) HealthStore {
	if client == nil {
		return NewMemoryHealth()
	}
	return &RedisHealth{
		client: client, prefix: prefix,
		fallback: NewMemoryHealth(),
	}
}

const (
	redisFailuresField = "failures"
	redisUntilField    = "until"
	redisLastErrField  = "last_error"
)

func (r *RedisHealth) key(memberID string) string {
	return fmt.Sprintf("%s:%s", r.prefix, memberID)
}

// Snapshot 读取一批成员的状态；单个成员读失败时回落到内存值。
func (r *RedisHealth) Snapshot(ctx context.Context, memberIDs []string) map[string]Health {
	out := make(map[string]Health, len(memberIDs))
	if len(memberIDs) == 0 {
		return out
	}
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

	now := time.Now()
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
	if err := r.client.Del(ctx, r.key(memberID)).Err(); err != nil {
		// 删不掉不影响正确性：下一次失败会重新写入。
		_ = err
	}
}

// RecordFailure 累加失败次数，达到阈值时写入冷却到期时间（带 TTL）。
func (r *RedisHealth) RecordFailure(
	ctx context.Context, memberID string, outcome Outcome, message string, threshold int, base time.Duration,
) Health {
	// 先在本地累计，作为 Redis 基线（也让降级路径立即生效）。
	local := r.fallback.RecordFailure(ctx, memberID, outcome, message, threshold, base)

	key := r.key(memberID)
	pipe := r.client.TxPipeline()
	incrCmd := pipe.HIncrBy(ctx, key, redisFailuresField, 1)
	if threshold <= 0 {
		threshold = 2
	}
	// TTL 取冷却上限，避免 key 永久驻留。
	pipe.Expire(ctx, key, 24*time.Hour)
	if _, err := pipe.Exec(ctx); err != nil {
		return local
	}
	failures := int(incrCmd.Val())
	until := time.Time{}
	if outcome == OutcomeUnauthorized || failures >= threshold {
		until = time.Now().Add(CooldownFor(outcome, base, failures))
		if err := r.client.HSet(ctx, key, map[string]any{
			redisUntilField:   strconv.FormatInt(until.Unix(), 10),
			redisLastErrField: message,
		}).Err(); err != nil {
			return local
		}
	} else {
		_ = r.client.HSet(ctx, key, redisLastErrField, message).Err()
	}
	return Health{
		MemberID: memberID, Cooling: until.After(time.Now()), Until: until,
		ConsecutiveFailures: failures, LastError: message,
	}
}

// ClearCooldown 删除整条记录（管理端「手动解除冷却」）。
func (r *RedisHealth) ClearCooldown(ctx context.Context, memberID string) {
	r.fallback.ClearCooldown(ctx, memberID)
	_ = r.client.Del(ctx, r.key(memberID)).Err()
}
