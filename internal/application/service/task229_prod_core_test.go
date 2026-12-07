package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/stream"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestTask229_IsSyntheticUserID(t *testing.T) {
	trueCases := []string{
		"system-1",
		"system-987654",
		"apikey:42",
		"api_platform:key-1",
		"embed-550e8400-e29b-41d4-a716-446655440000",
		"mcp-550e8400-e29b-41d4-a716-446655440000",
	}
	for _, id := range trueCases {
		assert.Truef(t, types.IsSyntheticUserID(id), "expected synthetic for %q", id)
	}

	falseCases := []string{
		"",
		"system-",
		"system-abc",
		"apikey:",
		"api_platform:",
		"embed-",
		"mcp-",
		"550e8400-e29b-41d4-a716-446655440000",
		"user-123",
	}
	for _, id := range falseCases {
		assert.Falsef(t, types.IsSyntheticUserID(id), "expected non-synthetic for %q", id)
	}
}

type failingUsageRepo struct {
	interfaces.LLMUsageRepository
	mu      sync.Mutex
	created []*types.LLMUsage
	err     error
}

func (f *failingUsageRepo) Create(_ context.Context, row *types.LLMUsage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *row
	f.created = append(f.created, &cp)
	return f.err
}

func TestTask229_DecoupledFinOpsAccounting(t *testing.T) {
	t.Run("ChatRecordingService fires onRecorded even when DB create fails and truncates IDs", func(t *testing.T) {
		repo := &failingUsageRepo{err: errors.New("db write error")}
		svc := NewChatRecordingService(repo, nil, nil)
		var callbackRow *types.LLMUsage
		svc.SetOnRecorded(func(row *types.LLMUsage) {
			cp := *row
			callbackRow = &cp
		})

		longUser := "embed-" + strings.Repeat("u", 100)
		longReq := "req-" + strings.Repeat("r", 200)
		svc.RecordLLMUsage(context.Background(), &types.LLMUsage{
			TenantID:     1,
			UserID:       longUser,
			RequestID:    longReq,
			ModelID:      "m-1",
			InputTokens:  120,
			OutputTokens: 80,
		})

		require.NotNil(t, callbackRow, "onRecorded must fire even if DB persistence fails")
		assert.Equal(t, 64, len(callbackRow.UserID))
		assert.Equal(t, 128, len(callbackRow.RequestID))
		assert.Equal(t, int64(120), callbackRow.InputTokens)
	})

	t.Run("poolUsageRecorder fires onRecorded even when DB create fails", func(t *testing.T) {
		repo := &failingUsageRepo{err: errors.New("transient db timeout")}
		rec := NewPoolUsageRecorder(repo, 8)
		done := make(chan *types.LLMUsage, 1)
		rec.SetOnRecorded(func(row *types.LLMUsage) {
			cp := *row
			done <- &cp
		})

		ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
		ctx = context.WithValue(ctx, types.UserIDContextKey, "api_platform:"+strings.Repeat("k", 90))
		ctx = context.WithValue(ctx, types.RequestIDContextKey, strings.Repeat("q", 160))
		rec.RecordUsage(ctx, pool.UsageRecord{
			MemberID:      "m-real",
			Provider:      "openai",
			UpstreamModel: "gpt-4o",
			Usage:         types.TokenUsage{PromptTokens: 50, CompletionTokens: 30},
		})
		rec.Close()

		select {
		case got := <-done:
			assert.Equal(t, uint64(7), got.TenantID)
			assert.Equal(t, 64, len(got.UserID))
			assert.Equal(t, 128, len(got.RequestID))
			assert.Equal(t, int64(50), got.InputTokens)
		case <-time.After(2 * time.Second):
			t.Fatal("expected poolUsageRecorder onRecorded callback after DB failure")
		}
	})
}

func TestTask229_Stage1AndStage2EvalRecovery(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.EvalRun{}, &types.EvalDeepRun{}))

	ctx := context.Background()
	now := time.Now().UTC()

	t.Run("Stage-1 StartRun auto-recovers stale (>30m) running row but blocks fresh running row", func(t *testing.T) {
		repo := repository.NewEvalRunRepository(db)

		// Insert stale running row (45m ago) for tenant 101.
		staleRun := &types.EvalRun{
			TenantID:  101,
			Status:    types.EvalRunRunning,
			StartedAt: now.Add(-45 * time.Minute),
			CreatedAt: now.Add(-45 * time.Minute),
		}
		require.NoError(t, db.Create(staleRun).Error)

		// Starting a new run for tenant 101 must recover the stale run and succeed.
		freshRun, startErr := repo.StartRun(ctx, &types.EvalRun{
			TenantID: 101,
			Status:   types.EvalRunRunning,
		})
		require.NoError(t, startErr)
		require.NotNil(t, freshRun)

		// Verify stale run was marked failed with expected message.
		var reloaded types.EvalRun
		require.NoError(t, db.Where("id = ?", staleRun.ID).First(&reloaded).Error)
		assert.Equal(t, types.EvalRunFailed, reloaded.Status)
		assert.Equal(t, "timed out or interrupted", reloaded.ErrorMsg)
		assert.NotNil(t, reloaded.FinishedAt)

		// A second concurrent run while freshRun (<30m) is running must still return 409 lock error.
		_, conflictErr := repo.StartRun(ctx, &types.EvalRun{
			TenantID: 101,
			Status:   types.EvalRunRunning,
		})
		assert.ErrorIs(t, conflictErr, repository.ErrEvalRunAlreadyRunning)
	})

	t.Run("Stage-2 RecoverInterruptedRuns preserves fresh peer runs when REDIS_ADDR is set", func(t *testing.T) {
		s2Repo := repository.NewEvalS2Repository(db)

		staleS2 := &types.EvalDeepRun{
			ID:        "s2-stale",
			TenantID:  201,
			SuiteType: types.EvalSuiteType("rag_judge"),
			Status:    types.EvalRunRunning,
			CreatedAt: now.Add(-25 * time.Minute),
		}
		liveS2 := &types.EvalDeepRun{
			ID:        "s2-live",
			TenantID:  202,
			SuiteType: types.EvalSuiteType("rag_judge"),
			Status:    types.EvalRunRunning,
			CreatedAt: now.Add(-2 * time.Minute),
		}
		require.NoError(t, db.Create(staleS2).Error)
		require.NoError(t, db.Create(liveS2).Error)

		// Distributed mode: REDIS_ADDR set -> recover ONLY >15m rows.
		t.Setenv("REDIS_ADDR", "127.0.0.1:6379")
		require.NoError(t, s2Repo.RecoverInterruptedRuns(ctx))

		var gotStale, gotLive types.EvalDeepRun
		require.NoError(t, db.Where("id = ?", "s2-stale").First(&gotStale).Error)
		require.NoError(t, db.Where("id = ?", "s2-live").First(&gotLive).Error)
		assert.Equal(t, types.EvalRunFailed, gotStale.Status)
		assert.Equal(t, types.EvalRunRunning, gotLive.Status, "live peer replica S2 run must NOT be clobbered")

		// Standalone mode: REDIS_ADDR empty -> immediately recover remaining running rows.
		t.Setenv("REDIS_ADDR", "")
		require.NoError(t, s2Repo.RecoverInterruptedRuns(ctx))
		require.NoError(t, db.Where("id = ?", "s2-live").First(&gotLive).Error)
		assert.Equal(t, types.EvalRunFailed, gotLive.Status)
	})
}

func TestTask229_BudgetQuotaUTCAndRootTenantID(t *testing.T) {
	t.Run("monthWindowFor normalizes zoned timestamps to UTC", func(t *testing.T) {
		cst := time.FixedZone("CST", 8*3600)
		// 2026-03-01 01:30:00+08:00 is 2026-02-28 17:30:00 UTC!
		localTime := time.Date(2026, 3, 1, 1, 30, 0, 0, cst)
		monthKey, start, end := monthWindowFor(localTime)
		assert.Equal(t, "2026-02", monthKey)
		assert.Equal(t, time.UTC, start.Location())
		assert.Equal(t, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), start)
		assert.Equal(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), end)
	})

	t.Run("budgetInflightKey and alertDedupKey isolate rootTenantID", func(t *testing.T) {
		k1 := budgetInflightKey(10, "2026-11", types.BudgetScopeUser, "u-shared")
		k2 := budgetInflightKey(20, "2026-11", types.BudgetScopeUser, "u-shared")
		assert.NotEqual(t, k1, k2)
		assert.Contains(t, k1, ":10:")
		assert.Contains(t, k2, ":20:")

		d1 := alertDedupKey{rootTenantID: 10, scopeType: "user", scopeID: "u-shared", monthKey: "2026-11", threshold: 80}
		d2 := alertDedupKey{rootTenantID: 20, scopeType: "user", scopeID: "u-shared", monthKey: "2026-11", threshold: 80}
		assert.NotEqual(t, d1, d2)
	})

	t.Run("RecordUsageDelta resolves rootTenantID on cold scopeCache miss", func(t *testing.T) {
		mr := miniredis.RunT(t)
		rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
		t.Cleanup(func() { _ = rdb.Close() })

		svc, _, _, _, _ := newTestBudgetQuotaSvc()
		svc.SetRedisClient(rdb)
		ctx := context.Background()

		// Pre-populate Redis inflight key for root=1, dept=11 without warming scopeCache.
		monthKey, _, _ := monthWindowFor(svc.now())
		deptKey := budgetInflightKey(1, monthKey, types.BudgetScopeDepartment, "11")
		require.NoError(t, rdb.Set(ctx, deptKey, 8000, 10*time.Minute).Err())

		// Ensure scopeCache is completely cold.
		svc.cacheMu.Lock()
		svc.scopeCache = make(map[uint64]cachedTenantScope)
		svc.cacheMu.Unlock()

		// Record usage on department 11 -> must resolve root=1 and decrement root=1's dept key!
		svc.RecordUsageDelta(&types.LLMUsage{
			TenantID:     11,
			UserID:       "lisi",
			InputTokens:  400,
			OutputTokens: 200,
			CreatedAt:    svc.now(),
		})
		require.Eventually(t, func() bool {
			v, err := rdb.Get(ctx, deptKey).Int64()
			return err == nil && v == 4000
		}, time.Second, 15*time.Millisecond)
	})
}

func TestTask229_AutomationServiceStop(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)

	svc := &AutomationService{
		db:      db,
		cfg:     AutomationConfig{Tick: 50 * time.Millisecond},
		wake:    make(chan struct{}, 1),
		running: make(map[string]context.CancelFunc),
		now:     time.Now,
	}

	var canceled atomic.Bool
	runCtx, runCancel := context.WithCancel(context.Background())
	svc.running["auto-1"] = func() {
		canceled.Store(true)
		runCancel()
	}

	svc.Start(context.Background())
	done := make(chan struct{})
	go func() {
		svc.Stop()
		// Calling Stop a second time must be idempotent.
		svc.Stop()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("AutomationService.Stop did not exit promptly")
	}
	assert.True(t, canceled.Load(), "active automation run cancel func must be invoked")
	assert.ErrorIs(t, runCtx.Err(), context.Canceled)
}

type fakeSyncerForTask229 struct {
	source string
	res    *imDirectorySyncResult
	err    error
}

func (f *fakeSyncerForTask229) Source() string { return f.source }
func (f *fakeSyncerForTask229) Sync(_ context.Context) (*imDirectorySyncResult, error) {
	return f.res, f.err
}
func (f *fakeSyncerForTask229) LastRun() (time.Time, *imDirectorySyncResult, string) {
	return time.Time{}, nil, ""
}

func TestTask229_IMDirectoryMultiReplicaLockAndStatus(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	sfReplicaA := NewIMDirectorySyncSingleflight().WithRedisClient(rdb)
	sfReplicaB := NewIMDirectorySyncSingleflight().WithRedisClient(rdb)

	releaseA := sfReplicaA.TryAcquire(IMProviderFeishu)
	require.NotNil(t, releaseA)
	// Replica B must be rejected while Replica A holds the Redis SetNX lease.
	assert.Nil(t, sfReplicaB.TryAcquire(IMProviderFeishu))
	releaseA()

	// After release, Replica B can acquire and release cleanly.
	releaseB := sfReplicaB.TryAcquire(IMProviderFeishu)
	require.NotNil(t, releaseB)
	releaseB()

	// Trigger on Replica A persists status snapshot into Redis hash `im_directory_sync:status`.
	syncerA := &fakeSyncerForTask229{
		source: IMProviderFeishu,
		res: &imDirectorySyncResult{
			DingTalkSyncResult: &DingTalkSyncResult{TenantsCreated: 2, UsersCreated: 5},
			ProfilesUpdated:    3,
		},
	}
	triggerA := NewIMDirectorySyncTriggerService(
		map[string]IMOffboardAwareSyncer{IMProviderFeishu: syncerA},
		sfReplicaA,
		nil,
	).WithRedisClient(rdb)

	view, err := triggerA.Trigger(context.Background(), IMProviderFeishu, "admin-1", 1)
	require.NoError(t, err)
	assert.Equal(t, 5, view.UsersCreated)

	// Replica B's status reader has zero local history, yet sees Replica A's snapshot via Redis.
	syncerB := &fakeSyncerForTask229{source: IMProviderFeishu}
	readerB := NewIMDirectorySyncStatusReader(func(provider string) IMOffboardAwareSyncer {
		if provider == IMProviderFeishu {
			return syncerB
		}
		return nil
	}).WithRedisClient(rdb)

	st := readerB.Status(IMProviderFeishu)
	assert.True(t, st.Configured)
	assert.NotEmpty(t, st.LastSyncAt)
	assert.Empty(t, st.LastError)
	require.NotNil(t, st.Summary)
	assert.EqualValues(t, 5, st.Summary["users_created"])
}

type panickingExpiryRepo struct{}

func (panickingExpiryRepo) ListDueExpiry(
	_ context.Context, _ []uint64, _ time.Time, _ time.Duration, _ bool, _ int,
) ([]*types.Knowledge, error) {
	panic("simulated expiry repo panic")
}
func (panickingExpiryRepo) MarkExpiryNotified(_ context.Context, _ string, _ time.Time) error {
	return nil
}

type blockingExpiryRepo struct {
	entered chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (b *blockingExpiryRepo) ListDueExpiry(
	_ context.Context, _ []uint64, _ time.Time, _ time.Duration, _ bool, _ int,
) ([]*types.Knowledge, error) {
	if b.calls.Add(1) == 1 {
		close(b.entered)
		<-b.release
	}
	return nil, nil
}
func (b *blockingExpiryRepo) MarkExpiryNotified(_ context.Context, _ string, _ time.Time) error {
	return nil
}

func TestTask229_ExpiryAndReminderMultiReplicaLockAndPanicRecovery(t *testing.T) {
	// 1. Panic recovery inside KnowledgeExpiryRunner.safeSweep
	panicRunner := NewKnowledgeExpiryRunner(panickingExpiryRepo{}, LogExpiryNotifier{}, nil)
	assert.NotPanics(t, func() {
		panicRunner.safeSweep(context.Background())
	})

	// 2. Multi-replica Redis SetNX sweep lock on KnowledgeExpiryRunner
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	repo := &blockingExpiryRepo{entered: make(chan struct{}), release: make(chan struct{})}
	runnerA := NewKnowledgeExpiryRunner(repo, LogExpiryNotifier{}, nil).WithRedisClient(rdb)
	runnerB := NewKnowledgeExpiryRunner(repo, LogExpiryNotifier{}, nil).WithRedisClient(rdb)

	doneA := make(chan struct{})
	go func() {
		runnerA.Sweep(context.Background())
		close(doneA)
	}()
	<-repo.entered

	// While runnerA holds the Redis lock, runnerB skips immediately without querying repo.
	runnerB.Sweep(context.Background())
	assert.Equal(t, int32(1), repo.calls.Load())

	close(repo.release)
	<-doneA
}

func TestTask229_StreamFactoryAutoRedisAndWebSearchTTLAndDirectiveURL(t *testing.T) {
	mr := miniredis.RunT(t)

	// 1. Auto-select Redis stream manager when STREAM_MANAGER_TYPE=="" and REDIS_ADDR!=""
	t.Setenv("STREAM_MANAGER_TYPE", "")
	t.Setenv("REDIS_ADDR", mr.Addr())
	mgr, err := stream.NewStreamManager()
	require.NoError(t, err)
	redisMgr, ok := mgr.(*stream.RedisStreamManager)
	require.True(t, ok, "expected RedisStreamManager when STREAM_MANAGER_TYPE is empty and REDIS_ADDR is set")
	require.NoError(t, redisMgr.Close())

	// Explicit memory mode overrides REDIS_ADDR.
	t.Setenv("STREAM_MANAGER_TYPE", "memory")
	mgrMem, err := stream.NewStreamManager()
	require.NoError(t, err)
	_, ok = mgrMem.(*stream.MemoryStreamManager)
	assert.True(t, ok)

	// Empty REDIS_ADDR uses memory mode.
	t.Setenv("STREAM_MANAGER_TYPE", "")
	t.Setenv("REDIS_ADDR", "")
	mgrLite, err := stream.NewStreamManager()
	require.NoError(t, err)
	_, ok = mgrLite.(*stream.MemoryStreamManager)
	assert.True(t, ok)

	// 2. WebSearchStateService 7-day sliding TTL
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	wsSvc := NewWebSearchStateService(rdb, nil, nil)
	wsSvc.SaveWebSearchTempKBState(context.Background(), "sess-ttl", "kb-temp", map[string]bool{"https://a.com": true}, []string{"k1"})
	ttl := mr.TTL("tempkb:sess-ttl")
	assert.InDelta(t, (7 * 24 * time.Hour).Seconds(), ttl.Seconds(), 5)

	// Fast-forward 2 days and verify Get refreshes sliding TTL back to 7 days.
	mr.FastForward(48 * time.Hour)
	kbID, seen, ids := wsSvc.GetWebSearchTempKBState(context.Background(), "sess-ttl")
	assert.Equal(t, "kb-temp", kbID)
	assert.True(t, seen["https://a.com"])
	assert.Equal(t, []string{"k1"}, ids)
	refreshedTTL := mr.TTL("tempkb:sess-ttl")
	assert.InDelta(t, (7 * 24 * time.Hour).Seconds(), refreshedTTL.Seconds(), 5)

	// 3. directiveDetailURL uses utils.ResolvePublicBaseURL() fallback chain
	t.Setenv("WEKNORA_PUBLIC_BASE_URL", "")
	t.Setenv("FRONTEND_BASE_URL", "https://portal.example.com/")
	t.Setenv("APP_EXTERNAL_URL", "https://fallback.example.com")
	assert.Equal(t, "https://portal.example.com/platform/my-collaboration?directive_id=dir-99", directiveDetailURL("dir-99"))
}
