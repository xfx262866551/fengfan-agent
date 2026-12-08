package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type stubAuditPurgeSvc struct {
	interfaces.AuditLogService
	calls atomic.Int32
}

func (s *stubAuditPurgeSvc) Purge(_ context.Context, _ int) (int64, error) {
	s.calls.Add(1)
	return 1, nil
}

type stubDirectorySyncer struct {
	calls atomic.Int32
}

func (s *stubDirectorySyncer) Sync(_ context.Context) (*DingTalkSyncResult, error) {
	s.calls.Add(1)
	return &DingTalkSyncResult{}, nil
}

func TestProdAuditMultiReplicaRedisLocksAndLastImageInvalidation(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	t.Run("AuditLogRetentionRunner skips sweep when peer holds Redis lock and fails closed on Redis error", func(t *testing.T) {
		auditSvc := &stubAuditPurgeSvc{}
		runner := NewAuditLogRetentionRunner(&config.Config{
			Audit: &config.AuditConfig{RetentionDays: 30},
		}, auditSvc).WithRedisClient(rdb)

		// Peer already holds lock -> sweep skipped
		require.NoError(t, rdb.Set(context.Background(), auditLogPurgeLockKey, "peer-owner", time.Minute).Err())
		runner.runOnce()
		require.Equal(t, int32(0), auditSvc.calls.Load())

		// Lock free -> sweep runs and releases lock
		require.NoError(t, rdb.Del(context.Background(), auditLogPurgeLockKey).Err())
		runner.runOnce()
		require.Equal(t, int32(1), auditSvc.calls.Load())
		exists, err := rdb.Exists(context.Background(), auditLogPurgeLockKey).Result()
		require.NoError(t, err)
		require.Equal(t, int64(0), exists)
	})

	t.Run("DingTalkDirectorySyncRunner skips cycle when peer holds Redis lock", func(t *testing.T) {
		syncer := &stubDirectorySyncer{}
		runner := NewDingTalkDirectorySyncRunner(syncer).WithRedisClient(rdb)

		require.NoError(t, rdb.Set(context.Background(), directorySyncLockKey, "peer-owner", time.Minute).Err())
		runner.runOnce()
		require.Equal(t, int32(0), syncer.calls.Load())

		require.NoError(t, rdb.Del(context.Background(), directorySyncLockKey).Err())
		runner.runOnce()
		require.Equal(t, int32(1), syncer.calls.Load())
	})

	t.Run("LastImageCache invalidation broadcasts across replicas via Redis Pub/Sub", func(t *testing.T) {
		replicaA := &agentService{marketingImageLast: tools.NewLastImageCache()}
		replicaB := &agentService{marketingImageLast: tools.NewLastImageCache()}
		replicaA.SetMarketingImageCacheRedis(rdb)
		replicaB.SetMarketingImageCacheRedis(rdb)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		replicaB.StartMarketingImageCacheBridge(ctx)

		replicaA.lastImageCache().Put("sess-multi", "data:image/png;base64,AAA", "1024x1024")
		replicaB.lastImageCache().Put("sess-multi", "data:image/png;base64,AAA", "1024x1024")

		replicaA.InvalidateLastImageCache("sess-multi")
		require.False(t, replicaA.lastImageCache().Has("sess-multi"))

		require.Eventually(t, func() bool {
			return !replicaB.lastImageCache().Has("sess-multi")
		}, 2*time.Second, 20*time.Millisecond, "peer replica B must clear LastImageCache on Pub/Sub event")
	})

	t.Run("AuditLogRetentionRunner fails closed when Redis is unreachable", func(t *testing.T) {
		deadRDB := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond, MaxRetries: 0})
		t.Cleanup(func() { _ = deadRDB.Close() })
		auditSvc := &stubAuditPurgeSvc{}
		runner := NewAuditLogRetentionRunner(&config.Config{
			Audit: &config.AuditConfig{RetentionDays: 30},
		}, auditSvc).WithRedisClient(deadRDB)
		runner.runOnce()
		require.Equal(t, int32(0), auditSvc.calls.Load())
	})
}
