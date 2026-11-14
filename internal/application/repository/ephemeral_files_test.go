package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newEphemeralFileStore(t *testing.T) *EphemeralFileStore {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.EphemeralSessionFile{}))
	return NewEphemeralFileStore(db)
}

// A20 正例：落库 → 按会话查询 → 标记解析
func TestEphemeralCreateListMarkParsed(t *testing.T) {
	s := newEphemeralFileStore(t)
	ctx := context.Background()
	file := &types.EphemeralSessionFile{
		ID: "f-1", TenantID: 100, UserID: "user-1", SessionID: "sess-1",
		FileName: "合同.txt", FileSizeBytes: 10,
		ParseStatus: types.EphemeralParsePending,
		ExpiresAt:   time.Now().Add(time.Hour),
	}
	require.NoError(t, s.Create(ctx, file))

	rows, err := s.ListBySession(ctx, 100, "sess-1")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, types.EphemeralParsePending, rows[0].ParseStatus)

	require.NoError(t, s.MarkParsed(ctx, "f-1", "付款周期 30 天"))
	rows, err = s.ListBySession(ctx, 100, "sess-1")
	require.NoError(t, err)
	assert.Equal(t, types.EphemeralParseParsed, rows[0].ParseStatus)
	assert.Equal(t, "付款周期 30 天", rows[0].ContentText)
}

// A20 校验：缺租户/会话被拒
func TestEphemeralCreateValidatesRequired(t *testing.T) {
	s := newEphemeralFileStore(t)
	ctx := context.Background()
	require.Error(t, s.Create(ctx, &types.EphemeralSessionFile{SessionID: "s1"}))
	require.Error(t, s.Create(ctx, &types.EphemeralSessionFile{TenantID: 1}))
}

// A20 TTL：过期行被清扫，未过期保留
func TestEphemeralSweepExpired(t *testing.T) {
	s := newEphemeralFileStore(t)
	ctx := context.Background()
	now := time.Now()
	require.NoError(t, s.Create(ctx, &types.EphemeralSessionFile{
		ID: "old", TenantID: 1, UserID: "u", SessionID: "s1",
		ExpiresAt: now.Add(-time.Minute),
	}))
	require.NoError(t, s.Create(ctx, &types.EphemeralSessionFile{
		ID: "live", TenantID: 1, UserID: "u", SessionID: "s1",
		ExpiresAt: now.Add(time.Hour),
	}))
	deleted, err := s.SweepExpired(ctx, now)
	require.NoError(t, err)
	assert.Equal(t, int64(1), deleted)
	rows, err := s.ListBySession(ctx, 1, "s1")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "live", rows[0].ID)
}

// A20 隔离：按会话分区
func TestEphemeralListIsSessionScoped(t *testing.T) {
	s := newEphemeralFileStore(t)
	ctx := context.Background()
	require.NoError(t, s.Create(ctx, &types.EphemeralSessionFile{
		ID: "a", TenantID: 1, UserID: "u", SessionID: "s1", ExpiresAt: time.Now().Add(time.Hour),
	}))
	require.NoError(t, s.Create(ctx, &types.EphemeralSessionFile{
		ID: "b", TenantID: 1, UserID: "u", SessionID: "s2", ExpiresAt: time.Now().Add(time.Hour),
	}))
	rows, err := s.ListBySession(ctx, 1, "s1")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "a", rows[0].ID)
}