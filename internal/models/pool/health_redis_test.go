package pool

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务148/A74 缺口③：多副本共享冷却（设计 R6）。
//
// 核心断言：**两个独立的 HealthStore 实例（模拟两个进程）看到同一份状态**。
// 内存版做不到这一点，这正是本实现的全部意义。

func newRedisHealthForTest(t *testing.T) (HealthStore, HealthStore, *miniredis.Miniredis) {
	t.Helper()
	mini := miniredis.RunT(t)
	clientA := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	clientB := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() {
		_ = clientA.Close()
		_ = clientB.Close()
	})
	return NewRedisHealth(clientA, "modelpool:health"), NewRedisHealth(clientB, "modelpool:health"), mini
}

func TestRedisHealthSharesCooldownAcrossReplicas(t *testing.T) {
	replicaA, replicaB, _ := newRedisHealthForTest(t)
	ctx := context.Background()

	// A 节点发现某渠道 401
	health := replicaA.RecordFailure(ctx, "member-1", OutcomeUnauthorized, "HTTP 401 bad key", 1, 60*time.Second)
	require.True(t, health.Cooling)

	// B 节点必须立刻看到，而不是继续撞同一家
	snap := replicaB.Snapshot(ctx, []string{"member-1"})
	require.Contains(t, snap, "member-1")
	assert.True(t, snap["member-1"].Cooling,
		"另一副本必须同步看到冷却（否则多副本下熔断失效）")
	assert.Equal(t, 1, snap["member-1"].ConsecutiveFailures)
	assert.Contains(t, snap["member-1"].LastError, "401")
}

func TestRedisHealthSuccessClearsAcrossReplicas(t *testing.T) {
	replicaA, replicaB, _ := newRedisHealthForTest(t)
	ctx := context.Background()

	replicaA.RecordFailure(ctx, "m", OutcomeUnauthorized, "401", 1, 60*time.Second)
	require.True(t, replicaB.Snapshot(ctx, []string{"m"})["m"].Cooling)

	// A 手动解除 / 调用成功清除
	replicaA.RecordSuccess(ctx, "m")
	assert.False(t, replicaB.Snapshot(ctx, []string{"m"})["m"].Cooling,
		"清除也必须跨副本可见")
}

func TestRedisHealthClearCooldownAcrossReplicas(t *testing.T) {
	replicaA, replicaB, _ := newRedisHealthForTest(t)
	ctx := context.Background()

	replicaA.RecordFailure(ctx, "m", OutcomeUnauthorized, "401", 1, 60*time.Second)
	replicaB.ClearCooldown(ctx, "m")
	assert.False(t, replicaA.Snapshot(ctx, []string{"m"})["m"].Cooling,
		"管理端手动解除冷却必须对所有副本生效")
}

func TestRedisHealthAccumulatesFailuresForThreshold(t *testing.T) {
	replicaA, replicaB, _ := newRedisHealthForTest(t)
	ctx := context.Background()

	// 阈值 2：第一次失败还不冷却
	h1 := replicaA.RecordFailure(ctx, "m", OutcomeRateLimited, "429", 2, 60*time.Second)
	assert.False(t, h1.Cooling, "未达阈值不应冷却")
	assert.Equal(t, 1, h1.ConsecutiveFailures)

	// 第二次失败（换一个副本写入，验证计数是共享的）→ 进入冷却
	h2 := replicaB.RecordFailure(ctx, "m", OutcomeRateLimited, "429", 2, 60*time.Second)
	assert.True(t, h2.Cooling, "跨副本累计到阈值必须触发冷却")
	assert.Equal(t, 2, h2.ConsecutiveFailures)
}

func TestRedisHealthFallsBackToMemoryWhenRedisIsDown(t *testing.T) {
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	store := NewRedisHealth(client, "modelpool:health")
	ctx := context.Background()

	// 先写一条，确认正常工作
	store.RecordFailure(ctx, "m", OutcomeUnauthorized, "401", 1, 60*time.Second)
	require.True(t, store.Snapshot(ctx, []string{"m"})["m"].Cooling)

	// Redis 挂掉：熔断不能成为新的故障点
	mini.Close()
	require.NotPanics(t, func() {
		store.RecordFailure(ctx, "m2", OutcomeUnauthorized, "401", 1, 60*time.Second)
		_ = store.Snapshot(ctx, []string{"m", "m2"})
		store.ClearCooldown(ctx, "m2")
	})
}

func TestNewRedisHealthWithoutClientFallsBackToMemory(t *testing.T) {
	store := NewRedisHealth(nil, "x")
	assert.IsType(t, &MemoryHealth{}, store)
}

func TestUnauthorizedFastLongCooldownEvenWithHighThreshold(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryHealth()
	hMem := mem.RecordFailure(ctx, "m-mem", OutcomeUnauthorized, "HTTP 401", 3, 60*time.Second)
	assert.True(t, hMem.Cooling, "401/402/403 首次即应进入长冷却")
	assert.GreaterOrEqual(t, time.Until(hMem.Until), 9*time.Minute)

	replicaA, replicaB, _ := newRedisHealthForTest(t)
	hRed := replicaA.RecordFailure(ctx, "m-red", OutcomeUnauthorized, "HTTP 403", 3, 60*time.Second)
	assert.True(t, hRed.Cooling, "Redis 401/402/403 首次即应进入冷却")
	assert.GreaterOrEqual(t, time.Until(hRed.Until), 9*time.Minute)
	assert.True(t, replicaB.Snapshot(ctx, []string{"m-red"})["m-red"].Cooling)
}
