package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newMemoryArbitrationSvc(t *testing.T) *MemoryArbitrationService {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&memoryEntry{}))
	return NewMemoryArbitrationService(db)
}

// A14 正例：无既有记忆 → 无冲突 → 确认写入
func TestMemoryNoConflictThenWrite(t *testing.T) {
	svc := newMemoryArbitrationSvc(t)
	ctx := context.Background()
	conflict, err := svc.DetectConflict(ctx, "user-1", "department", "研发部")
	require.NoError(t, err)
	assert.Nil(t, conflict)
	require.NoError(t, svc.ConfirmWrite(ctx, "user-1", "department", "研发部", "dingtalk"))
	entries, err := svc.ListMemories(ctx, "user-1")
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "研发部", entries[0]["value"])
}

// A14 核心正例：调岗 → 检测到冲突 → 确认后覆盖
func TestMemoryConflictDetectionAndResolution(t *testing.T) {
	svc := newMemoryArbitrationSvc(t)
	ctx := context.Background()
	require.NoError(t, svc.ConfirmWrite(ctx, "user-1", "department", "研发部", "dingtalk"))
	conflict, err := svc.DetectConflict(ctx, "user-1", "department", "市场部")
	require.NoError(t, err)
	require.NotNil(t, conflict)
	assert.Equal(t, "研发部", conflict.ExistingContent)
	assert.Equal(t, "市场部", conflict.NewContent)
	// 确认后覆盖
	require.NoError(t, svc.ConfirmWrite(ctx, "user-1", "department", "市场部", "dingtalk"))
	entries, err := svc.ListMemories(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, "市场部", entries[0]["value"])
}

// A14 负对照：相同值 → 无冲突
func TestMemorySameValueNoConflict(t *testing.T) {
	svc := newMemoryArbitrationSvc(t)
	ctx := context.Background()
	require.NoError(t, svc.ConfirmWrite(ctx, "user-1", "department", "研发部", "dingtalk"))
	conflict, err := svc.DetectConflict(ctx, "user-1", "department", "研发部")
	require.NoError(t, err)
	assert.Nil(t, conflict)
}

// 删除后记忆不再返回
func TestMemoryDelete(t *testing.T) {
	svc := newMemoryArbitrationSvc(t)
	ctx := context.Background()
	require.NoError(t, svc.ConfirmWrite(ctx, "user-1", "department", "研发部", "dingtalk"))
	require.NoError(t, svc.DeleteMemory(ctx, "user-1", "department"))
	entries, err := svc.ListMemories(ctx, "user-1")
	require.NoError(t, err)
	assert.Empty(t, entries)
}

// 用户隔离：A 的记忆 B 看不到
func TestMemoryUserIsolation(t *testing.T) {
	svc := newMemoryArbitrationSvc(t)
	ctx := context.Background()
	require.NoError(t, svc.ConfirmWrite(ctx, "user-1", "department", "研发部", "dingtalk"))
	entries, err := svc.ListMemories(ctx, "user-2")
	require.NoError(t, err)
	assert.Empty(t, entries)
}
