package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/stream"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestValidateProductionMultiReplicaStorage(t *testing.T) {
	// The assertions near the bottom call ValidateProductionSecrets, which runs the
	// datastore-password gate first; without these it returns "DB_PASSWORD must be
	// set ..." (T-2). Values are placeholders, not real credentials.
	t.Setenv("DB_PASSWORD", "placeholder-db-password-for-test")
	t.Setenv("REDIS_PASSWORD", "placeholder-redis-password-for-test")

	// Non-release mode always allows local storage.
	assert.NoError(t, ValidateProductionMultiReplicaStorage("debug", "local", "api", "true", ""))

	// Single-node default (role=all or empty, multiReplica=false) allows local storage in release mode.
	assert.NoError(t, ValidateProductionMultiReplicaStorage("release", "local", "", "", ""))
	assert.NoError(t, ValidateProductionMultiReplicaStorage("release", "local", "all", "false", ""))

	// Multi-replica flag or split role MUST block local/empty storage in release mode.
	assert.Error(t, ValidateProductionMultiReplicaStorage("release", "local", "all", "true", ""))
	assert.Error(t, ValidateProductionMultiReplicaStorage("release", "", "api", "", ""))
	assert.Error(t, ValidateProductionMultiReplicaStorage("release", "local", "worker", "", ""))
	assert.Error(t, ValidateProductionMultiReplicaStorage("release", "local", "scheduler", "", ""))

	// Object storage (s3/minio/cos/oss/tos) passes in multi-replica / split-role mode.
	assert.NoError(t, ValidateProductionMultiReplicaStorage("release", "s3", "api", "true", ""))
	assert.NoError(t, ValidateProductionMultiReplicaStorage("release", "minio", "worker", "true", ""))

	// Explicit RWX override permits local storage when operator opts in.
	assert.NoError(t, ValidateProductionMultiReplicaStorage("release", "local", "api", "true", "true"))

	// CLI --role override MUST take precedence over WEKNORA_ROLE=all in ValidateProductionSecrets.
	prevRole := runtime.ActiveProcessRole()
	t.Cleanup(func() { runtime.SetActiveProcessRole(prevRole) })
	t.Setenv("WEKNORA_ROLE", "all")
	t.Setenv("WEKNORA_MULTI_REPLICA", "")
	t.Setenv("WEKNORA_ALLOW_LOCAL_STORAGE_MULTI_REPLICA", "")
	t.Setenv("STORAGE_TYPE", "local")
	runtime.SetActiveProcessRole(runtime.RoleWorker)
	assert.Error(t, ValidateProductionSecrets("release", "strong-jwt-secret-0123456789abcdef", "0123456789abcdef0123456789abcdef"))
	t.Setenv("STORAGE_TYPE", "s3")
	assert.NoError(t, ValidateProductionSecrets("release", "strong-jwt-secret-0123456789abcdef", "0123456789abcdef0123456789abcdef"))
}

func TestStreamManagerSharesRedisPoolWithoutClosingSharedClient(t *testing.T) {
	mr := miniredis.RunT(t)
	shared := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = shared.Close() })

	t.Setenv("STREAM_MANAGER_TYPE", "redis")
	t.Setenv("REDIS_PREFIX", "test:p205")

	mgr, err := stream.NewStreamManagerWithRedis(shared)
	require.NoError(t, err)
	rMgr, ok := mgr.(*stream.RedisStreamManager)
	require.True(t, ok, "expected *stream.RedisStreamManager")

	// Closing the stream manager MUST NOT close the injected shared *redis.Client.
	require.NoError(t, rMgr.Close())
	assert.NoError(t, shared.Ping(context.Background()).Err(), "shared redis client must remain open after stream manager Close")

	// Explicit STREAM_MANAGER_TYPE=redis without shared client or Redis env must fail fast.
	t.Setenv("REDIS_ADDR", "")
	t.Setenv("REDIS_SENTINEL_ADDRS", "")
	_, failErr := stream.NewStreamManagerWithRedis(nil)
	require.Error(t, failErr)

	// Self-owned RedisStreamManager (NewStreamManagerWithRedis(nil) with REDIS_ADDR) closes its own client cleanly.
	t.Setenv("REDIS_ADDR", mr.Addr())
	ownedMgr, err := stream.NewStreamManagerWithRedis(nil)
	require.NoError(t, err)
	ownedRMgr, ok := ownedMgr.(*stream.RedisStreamManager)
	require.True(t, ok)
	require.NoError(t, ownedRMgr.Close())
}

func TestLogPartitionManager_SQLiteGracefulMaintenance(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&LogPartitionPolicy{}))
	require.NoError(t, db.Create(&LogPartitionPolicy{
		TableNameStr:           "audit_logs",
		ArchiveTableName:       "audit_logs_monthly_archive",
		PartitionInterval:      "monthly",
		HotRetentionDays:       90,
		ArchiveRetentionMonths: 24,
		Enabled:                true,
		UpdatedAt:              time.Now().UTC(),
	}).Error)

	mgr := NewLogPartitionManager(db)
	fixedNow := time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC)
	mgr.nowFn = func() time.Time { return fixedNow }

	ensured, err := mgr.EnsureUpcomingPartitions(context.Background())
	require.NoError(t, err)
	assert.Empty(t, ensured, "SQLite mode skips PG RANGE DDL cleanly")

	var updated LogPartitionPolicy
	require.NoError(t, db.Where("table_name = ?", "audit_logs").First(&updated).Error)
	require.NotNil(t, updated.LastMaintainedAt)
	assert.Equal(t, fixedNow.Unix(), updated.LastMaintainedAt.UTC().Unix())
}
