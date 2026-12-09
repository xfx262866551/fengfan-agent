package jobs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/common/redislock"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTryRunLocked_MutualExclusionAndCASRelease(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		ran, err := TryRunLocked(context.Background(), rdb, "test:jobs:lock", 5*time.Second, LockOptions{
			JobName: "worker-a",
		}, func(ctx context.Context) error {
			close(started)
			<-release
			return nil
		})
		if !ran {
			done <- errors.New("expected worker-a to run")
			return
		}
		done <- err
	}()

	<-started

	// Peer replica must be rejected while lock is held.
	peerRan, peerErr := TryRunLocked(context.Background(), rdb, "test:jobs:lock", 5*time.Second, LockOptions{
		JobName: "worker-b",
	}, func(ctx context.Context) error {
		return nil
	})
	require.NoError(t, peerErr)
	assert.False(t, peerRan, "peer replica must not acquire held lock")

	close(release)
	require.NoError(t, <-done)

	// After release, peer replica acquires cleanly.
	assert.False(t, mr.Exists("test:jobs:lock"))
	peerRan2, peerErr2 := TryRunLocked(context.Background(), rdb, "test:jobs:lock", 5*time.Second, LockOptions{
		JobName: "worker-b",
	}, func(ctx context.Context) error {
		return nil
	})
	require.NoError(t, peerErr2)
	assert.True(t, peerRan2)
}

func TestTryRunLocked_FailClosedAndFailOpenLocalPolicies(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	mr.Close()

	// Default LockFailClosed must skip execution on Redis outage.
	ran, err := TryRunLocked(context.Background(), rdb, "test:jobs:failclosed", 5*time.Second, LockOptions{
		JobName:        "closed-job",
		AcquireTimeout: 100 * time.Millisecond,
	}, func(ctx context.Context) error {
		return nil
	})
	assert.False(t, ran)
	assert.Error(t, err)

	// Explicit LockFailOpenLocal degrades to local execution.
	ranOpen, errOpen := TryRunLocked(context.Background(), rdb, "test:jobs:failopen", 5*time.Second, LockOptions{
		JobName:        "open-job",
		Policy:         LockFailOpenLocal,
		AcquireTimeout: 100 * time.Millisecond,
	}, func(ctx context.Context) error {
		return nil
	})
	assert.True(t, ranOpen)
	assert.NoError(t, errOpen)
}

func TestTryRunLocked_KeepUntilExpirySlotDeduplication(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	var runs atomic.Int32
	for i := 0; i < 3; i++ {
		ran, err := TryRunLocked(context.Background(), rdb, "test:jobs:cron:slot:1", 30*time.Second, LockOptions{
			JobName:         "cron-slot",
			KeepUntilExpiry: true,
		}, func(ctx context.Context) error {
			runs.Add(1)
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, i == 0, ran)
	}
	assert.Equal(t, int32(1), runs.Load())
	assert.True(t, mr.Exists("test:jobs:cron:slot:1"))
}

func TestAcquireLease_RenewalAndOwnershipLossCancelsContext(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	lease, ok, err := AcquireLease(context.Background(), rdb, "test:jobs:renew", 120*time.Millisecond, LockOptions{
		JobName:       "renew-job",
		EnableRenewal: true,
		RenewInterval: 30 * time.Millisecond,
	})
	require.NoError(t, err)
	require.True(t, ok)
	defer lease.Release()

	// Wait a couple renewal ticks while ownership is intact.
	time.Sleep(70 * time.Millisecond)
	assert.NoError(t, lease.Context().Err())

	// Simulate another node stealing or deleting the lock key.
	mr.Del("test:jobs:renew")
	select {
	case <-lease.Context().Done():
		assert.ErrorIs(t, context.Cause(lease.Context()), redislock.ErrLockOwnershipLost)
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected work context to cancel when lock ownership is lost")
	}
}

func TestTryRunLocked_PanicRecoveryAndTypedNilRedis(t *testing.T) {
	var typedNilClient *redis.Client
	ran, err := TryRunLocked(context.Background(), typedNilClient, "test:jobs:panic", time.Minute, LockOptions{
		JobName: "panic-job",
	}, func(ctx context.Context) error {
		panic("boom")
	})
	assert.True(t, ran)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "panic: boom")

	// Typed-nil ClusterClient & Ring must also be recognized as nil without panicking.
	var typedNilCluster *redis.ClusterClient
	var typedNilRing *redis.Ring
	ranC, errC := TryRunLocked(context.Background(), typedNilCluster, "test:jobs:nil-cluster", time.Minute, LockOptions{}, func(ctx context.Context) error {
		return nil
	})
	assert.True(t, ranC)
	assert.NoError(t, errC)

	ranR, errR := TryRunLocked(context.Background(), typedNilRing, "test:jobs:nil-ring", time.Minute, LockOptions{}, func(ctx context.Context) error {
		return nil
	})
	assert.True(t, ranR)
	assert.NoError(t, errR)
}

func TestAcquireLease_CanceledContextNeverFailsOpenAndRejectsInvalidRenewInterval(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// Even with LockFailOpenLocal, an already-canceled caller context must NOT run the job.
	lease, ok, err := AcquireLease(ctx, rdb, "test:jobs:canceled", time.Minute, LockOptions{
		JobName: "canceled-job",
		Policy:  LockFailOpenLocal,
	})
	assert.Nil(t, lease)
	assert.False(t, ok)
	assert.ErrorIs(t, err, context.Canceled)

	// RenewInterval >= lease must fail fast instead of silently disabling renewal.
	lease2, ok2, err2 := AcquireLease(context.Background(), rdb, "test:jobs:bad-renew", 5*time.Second, LockOptions{
		JobName:       "bad-renew",
		EnableRenewal: true,
		RenewInterval: 5 * time.Second,
	})
	assert.Nil(t, lease2)
	assert.False(t, ok2)
	require.Error(t, err2)
	assert.Contains(t, err2.Error(), "must be shorter than lease")
}

func TestPeriodicRunner_LifecycleAndGracefulStop(t *testing.T) {
	// StopWithin before Start must prevent Start from ever launching a goroutine.
	var preStoppedCalls atomic.Int32
	preStopped := NewPeriodicRunner(PeriodicConfig{
		Name:     "pre-stopped",
		Interval: 5 * time.Millisecond,
		Run: func(ctx context.Context) error {
			preStoppedCalls.Add(1)
			return nil
		},
	})
	preStopped.StopWithin(100 * time.Millisecond)
	preStopped.Start(context.Background())
	time.Sleep(30 * time.Millisecond)
	assert.Equal(t, int32(0), preStoppedCalls.Load(), "StopWithin before Start must prevent loop start")

	var count atomic.Int32
	runner := NewPeriodicRunner(PeriodicConfig{
		Name:     "periodic-test",
		Interval: 15 * time.Millisecond,
		Run: func(ctx context.Context) error {
			count.Add(1)
			return nil
		},
	})
	runner.Start(context.Background())
	require.Eventually(t, func() bool { return count.Load() >= 2 }, 500*time.Millisecond, 10*time.Millisecond)
	runner.StopWithin(500 * time.Millisecond)
	afterStop := count.Load()
	time.Sleep(40 * time.Millisecond)
	assert.Equal(t, afterStop, count.Load(), "runner must not execute after StopWithin")
}

func TestPeriodicRunner_DefaultsLockLeaseWhenOmitted(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	var ran atomic.Bool
	runner := NewPeriodicRunner(PeriodicConfig{
		Name:     "default-lease-test",
		Interval: 20 * time.Millisecond,
		Redis:    rdb,
		LockKey:  "test:jobs:default-lease",
		Run: func(ctx context.Context) error {
			ran.Store(true)
			return nil
		},
	})
	assert.Equal(t, 30*time.Second, runner.cfg.LockLease)
	ok, err := runner.RunOnce(context.Background())
	require.NoError(t, err)
	assert.True(t, ok)
	assert.True(t, ran.Load())
}
