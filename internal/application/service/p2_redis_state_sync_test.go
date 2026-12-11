package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type toggleSyncerP202 struct {
	calls      atomic.Int32
	shouldFail atomic.Bool
}

func (s *toggleSyncerP202) SyncConnectorScheduled(_ context.Context, _ *types.CloudKnowledgeConnector) error {
	s.calls.Add(1)
	if s.shouldFail.Load() {
		return errors.New("upstream 503")
	}
	return nil
}

func TestP2Redis_CloudConnectorSchedulerSharedBackoffAcrossReplicas(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}))

	repo := repository.NewCloudConnectorRepository(db)
	require.NoError(t, repo.CreateConnector(context.Background(), &types.CloudKnowledgeConnector{
		ID: "conn-shared-backoff", TenantID: 1, KnowledgeBaseID: "kb-1",
		Provider: types.CloudProviderFeishuDocs, Name: "Shared Backoff",
		Enabled: true, SyncIntervalMins: 60, EncryptedConfig: "{}",
	}))

	syncer := &toggleSyncerP202{}
	syncer.shouldFail.Store(true)

	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	replicaA := NewCloudConnectorScheduler(repo, syncer, rdb)
	replicaB := NewCloudConnectorScheduler(repo, syncer, rdb)
	replicaA.nowFn = func() time.Time { return now }
	replicaB.nowFn = func() time.Time { return now }

	// 1) Replica A fails -> writes atomic 2m backoff to Redis.
	assert.Equal(t, 0, replicaA.RunOnce(context.Background()))
	assert.Equal(t, int32(1), syncer.calls.Load())

	// 2) Replica B polls 30s later -> MUST observe Replica A's Redis backoff and skip.
	now = now.Add(30 * time.Second)
	assert.Equal(t, 0, replicaB.RunOnce(context.Background()))
	assert.Equal(t, int32(1), syncer.calls.Load(), "replica B must respect replica A's Redis backoff")

	// 3) Advance past 2m backoff -> Replica B retries, fails again -> doubles backoff to 4m in Redis.
	now = now.Add(2 * time.Minute)
	assert.Equal(t, 0, replicaB.RunOnce(context.Background()))
	assert.Equal(t, int32(2), syncer.calls.Load())

	// 4) 3m later (still inside 4m backoff) -> Replica A MUST skip.
	now = now.Add(3 * time.Minute)
	assert.Equal(t, 0, replicaA.RunOnce(context.Background()))
	assert.Equal(t, int32(2), syncer.calls.Load(), "replica A must respect doubled 4m backoff from replica B")

	// 5) Advance past 4m and succeed on Replica B -> clears Redis backoff key.
	now = now.Add(2 * time.Minute)
	syncer.shouldFail.Store(false)
	assert.Equal(t, 1, replicaB.RunOnce(context.Background()))
	assert.Equal(t, int32(3), syncer.calls.Load())
	assert.False(t, mr.Exists(cloudConnectorBackoffKeyPrefix+"conn-shared-backoff"))
	assert.False(t, replicaA.isInBackoff(context.Background(), "conn-shared-backoff", now))

	// 6) Redis unavailable -> RunOnce stays fail-closed on distributed lock,
	// while backoff record/check gracefully degrades to local memory without error.
	mr.Close()
	syncer.shouldFail.Store(true)
	assert.Equal(t, 0, replicaA.RunOnce(context.Background()))
	assert.Equal(t, int32(3), syncer.calls.Load(), "acquireConnectorLock must stay fail-closed when Redis is down")
	replicaA.recordFailureBackoff(context.Background(), "conn-shared-backoff", now)
	assert.True(t, replicaA.isInBackoff(context.Background(), "conn-shared-backoff", now.Add(30*time.Second)))
	assert.False(t, replicaA.isInBackoff(context.Background(), "conn-shared-backoff", now.Add(3*time.Minute)))
}

func TestP2Redis_BudgetQuotaServiceCrossReplicaCacheSync(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	db, err := gorm.Open(sqlite.Open("file:p2_budget_sync?mode=memory&cache=shared"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.TenantMember{},
		&types.User{},
		&types.BudgetQuota{},
		&types.BudgetAlertEvent{},
		&types.LLMUsage{},
	))

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "总部", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.TenantMember{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleAdmin}).Error)
	require.NoError(t, db.Create(&types.TenantMember{TenantID: 1, UserID: "user-1", Role: types.TenantRoleViewer}).Error)
	require.NoError(t, db.Create(&types.LLMUsage{
		ID:          "u-seed-1",
		TenantID:    1,
		UserID:      "user-1",
		ModelID:     "m-1",
		ModelType:   string(types.ModelTypeKnowledgeQA),
		Scene:       types.SceneChatRAG,
		InputTokens: 5000,
		CreatedAt:   now,
	}).Error)

	quotaRepo := repository.NewBudgetQuotaRepository(db)
	tenantRepo := repository.NewTenantRepository(db)
	memberRepo := repository.NewTenantMemberRepository(db)
	memberSvc := NewTenantMemberService(memberRepo, nil, nil, nil)

	replicaA := NewBudgetQuotaService(quotaRepo, tenantRepo, memberSvc, nil, nil, nil, nil)
	replicaB := NewBudgetQuotaService(quotaRepo, tenantRepo, memberSvc, nil, nil, nil, nil)
	replicaA.SetRedisClient(rdb)
	replicaB.SetRedisClient(rdb)
	replicaA.nowFn = func() time.Time { return now }
	replicaB.nowFn = func() time.Time { return now }
	t.Cleanup(func() {
		_ = replicaA.Close()
		_ = replicaB.Close()
	})

	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleAdmin}
	userCaller := types.Caller{TenantID: 1, UserID: "user-1", Role: types.TenantRoleViewer}

	// 1) Replica A caches empty quotas first.
	dec0, err := replicaA.Evaluate(ctx, userCaller)
	require.NoError(t, err)
	assert.False(t, dec0.Blocked)

	// 2) Replica B creates a 10,000-token block quota -> Redis invalidation immediately propagates to Replica A.
	enabled := true
	created, err := replicaB.Create(ctx, adminCaller, BudgetQuotaCreateInput{
		ScopeType:         string(types.BudgetScopeCompany),
		ScopeID:           "1",
		MonthlyTokenLimit: 10000,
		OverLimitAction:   string(types.BudgetActionBlock),
		Enabled:           &enabled,
	})
	require.NoError(t, err)
	require.NotNil(t, created)

	// Replica A warms usage (5000 < 10000) and stays allowed (within 0ms of creation, no 20s stale cache).
	dec1, err := replicaA.Evaluate(ctx, userCaller)
	require.NoError(t, err)
	assert.False(t, dec1.Blocked)
	assert.True(t, mr.Exists(budgetQuotasCacheKey(1)))
	assert.True(t, mr.Exists(budgetUsageHashKey(1, "2026-12")))
	dec1.ReleaseInflight()

	// 3) Replica B records +6000 usage delta -> shared Redis Hash updates to 11000 immediately.
	replicaB.RecordUsageDelta(&types.LLMUsage{
		TenantID:    1,
		UserID:      "user-1",
		InputTokens: 6000,
		CreatedAt:   now,
	})

	// Replica A IMMEDIATELY sees 11000 >= 10000 and blocks without waiting 20s!
	dec2, err := replicaA.Evaluate(ctx, userCaller)
	require.NoError(t, err)
	assert.True(t, dec2.Blocked, "replica A must immediately see replica B's RecordUsageDelta via Redis")
	assert.GreaterOrEqual(t, dec2.UsedTokens, int64(11000))

	// 4) Replica B updates limit to 50,000 -> Replica A immediately unblocks!
	newLimit := int64(50000)
	_, err = replicaB.Update(ctx, adminCaller, created.ID, BudgetQuotaUpdateInput{
		MonthlyTokenLimit: &newLimit,
	})
	require.NoError(t, err)
	dec3, err := replicaA.Evaluate(ctx, userCaller)
	require.NoError(t, err)
	assert.False(t, dec3.Blocked, "replica A must immediately see quota limit increase from replica B")
	dec3.ReleaseInflight()

	// 4b) Caller mutating returned quotas must NEVER corrupt cached quotas.
	q1, err := replicaA.getEnabledQuotas(ctx, 1)
	require.NoError(t, err)
	require.Len(t, q1, 1)
	q1[0].MonthlyTokenLimit = 1
	q2, err := replicaA.getEnabledQuotas(ctx, 1)
	require.NoError(t, err)
	require.Len(t, q2, 1)
	assert.Equal(t, int64(50000), q2[0].MonthlyTokenLimit, "getEnabledQuotas must return cloned structs")

	// 4c) Replica B deletes the quota -> Replica A immediately sees zero enabled quotas.
	require.NoError(t, replicaB.Delete(ctx, adminCaller, created.ID))
	qAfterDel, err := replicaA.getEnabledQuotas(ctx, 1)
	require.NoError(t, err)
	assert.Empty(t, qAfterDel, "replica A must immediately observe cross-replica Delete")

	// 5) Redis goes down -> Replica A falls back gracefully to local cache / DB without errors.
	mr.Close()
	dec4, err := replicaA.Evaluate(ctx, userCaller)
	require.NoError(t, err)
	assert.False(t, dec4.Blocked)
}

func TestP2Redis_CloudConnectorLocalBackoffCapNoSelfEviction(t *testing.T) {
	sched := NewCloudConnectorScheduler(nil, nil, nil)
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

	// Fill local backoff map to exact capacity, including target connector at failures=1.
	sched.recordFailureBackoff(context.Background(), "target-conn", now)
	for i := 0; i < cloudConnectorMaxLocalBackoffKeys-1; i++ {
		sched.recordFailureBackoff(context.Background(), "filler-"+string(rune('a'+(i%26)))+time.Duration(i).String(), now)
	}
	assert.LessOrEqual(t, len(sched.backoff), cloudConnectorMaxLocalBackoffKeys)

	// Advance past target-conn's first 2m backoff and fail again at capacity:
	// target-conn MUST NOT self-evict, so consecutiveFailures advances 1 -> 2 (4m delay).
	later := now.Add(3 * time.Minute)
	sched.recordFailureBackoff(context.Background(), "target-conn", later)
	sched.backoffMu.Lock()
	st := sched.backoff["target-conn"]
	size := len(sched.backoff)
	sched.backoffMu.Unlock()

	assert.Equal(t, 2, st.consecutiveFailures, "target connector must not self-evict at capacity")
	assert.Equal(t, later.Add(4*time.Minute), st.nextRetryAt)
	assert.LessOrEqual(t, size, cloudConnectorMaxLocalBackoffKeys)
}

type blockingConnectorSyncer struct {
	started chan string
	release chan struct{}
}

func (b *blockingConnectorSyncer) SyncConnectorScheduled(
	ctx context.Context, conn *types.CloudKnowledgeConnector,
) error {
	select {
	case b.started <- conn.ID:
	default:
	}
	select {
	case <-b.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestP2Redis_CloudConnectorCancelDuringInFlightBatchDoesNotDeadlock(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}))

	for _, id := range []string{"conn-cancel-1", "conn-cancel-2", "conn-cancel-3"} {
		require.NoError(t, db.Create(&types.CloudKnowledgeConnector{
			ID:               id,
			TenantID:         1,
			KnowledgeBaseID:  "kb-1",
			Provider:         types.CloudProviderFeishuDocs,
			Name:             id,
			Enabled:          true,
			SyncIntervalMins: 1,
			EncryptedConfig:  "{}",
		}).Error)
	}

	syncer := &blockingConnectorSyncer{
		started: make(chan string, 3),
		release: make(chan struct{}),
	}
	sched := NewCloudConnectorScheduler(repository.NewCloudConnectorRepository(db), syncer, nil)
	sched.maxConcurrency = 1

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- sched.RunOnce(ctx)
	}()

	// Wait until connector 1 holds the single semaphore slot and RunOnce is blocked waiting for slot 2.
	select {
	case <-syncer.started:
	case <-time.After(2 * time.Second):
		t.Fatal("first connector never started")
	}
	time.Sleep(25 * time.Millisecond)

	// Cancel while blocked on sem: previously `break` exited only select and `<-sem` deadlocked forever.
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		close(syncer.release)
		t.Fatal("RunOnce deadlocked on cancellation while waiting for semaphore")
	}
}
