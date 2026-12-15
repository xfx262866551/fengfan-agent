package repository

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSessionArchiveRepository(t *testing.T) {
	repo, db := newSessionRepositoryForTest(t)
	require.NoError(t, db.AutoMigrate(&testIMChannelSession{}))
	ctx := context.Background()
	store := repo.(interfaces.SessionArchiveRepository)
	active := createSessionForTest(t, db, 1, "alice")
	older := createSessionForTest(t, db, 1, "alice")
	newer := createSessionForTest(t, db, 1, "alice")
	_ = createSessionForTest(t, db, 2, "alice")
	_ = createSessionForTest(t, db, 1, "bob")
	row, err := store.SetArchived(ctx, 1, "alice", older.ID, true)
	require.NoError(t, err)
	require.NotNil(t, row.ArchivedAt)
	first := *row.ArchivedAt
	row, err = store.SetArchived(ctx, 1, "alice", older.ID, true)
	require.NoError(t, err)
	require.True(t, first.Equal(*row.ArchivedAt))
	_, err = store.SetArchived(ctx, 1, "bob", older.ID, false)
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
	_, err = store.SetArchived(ctx, 2, "alice", older.ID, false)
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
	// Archived ordering ignores pins and uses archive date first.
	require.NoError(t, db.Model(older).Updates(map[string]any{"archived_at": first.Add(-time.Hour), "is_pinned": true, "updated_at": first.Add(time.Hour)}).Error)
	_, err = store.SetArchived(ctx, 1, "alice", newer.ID, true)
	require.NoError(t, err)
	for filter, want := range map[string]int{"": 1, "false": 1, "true": 2, "all": 3} {
		items, total, err := repo.QueryPaged(ctx, &types.SessionListQuery{TenantID: 1, UserID: "alice", Archived: filter, Page: 1, PageSize: 1})
		require.NoError(t, err)
		require.EqualValues(t, want, total)
		require.Len(t, items, 1)
		if filter == "true" {
			require.Equal(t, newer.ID, items[0].ID)
		}
		if filter == "false" {
			require.Equal(t, active.ID, items[0].ID)
		}
	}
	listed, err := repo.GetByTenantID(ctx, 1, "alice")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	listed, total, err := repo.GetPagedByTenantID(ctx, 1, "alice", &types.Pagination{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.EqualValues(t, 1, total)
	listed, err = repo.(interfaces.SessionLifecycleRepository).GetAllByTenantID(ctx, 1, "alice")
	require.NoError(t, err)
	require.Len(t, listed, 3)
	// Normal update cannot clear archive state; Get remains readable.
	_, err = repo.Update(ctx, &types.Session{ID: older.ID, TenantID: 1, Title: "renamed"}, "alice")
	require.NoError(t, err)
	row, err = repo.Get(ctx, 1, "alice", older.ID)
	require.NoError(t, err)
	require.NotNil(t, row.ArchivedAt)
	row, err = store.SetArchived(ctx, 1, "alice", older.ID, false)
	require.NoError(t, err)
	require.Nil(t, row.ArchivedAt)
	row, err = store.SetArchived(ctx, 1, "alice", older.ID, false)
	require.NoError(t, err)
	require.Nil(t, row.ArchivedAt)
	data, err := json.Marshal(row)
	require.NoError(t, err)
	require.Contains(t, string(data), `"archived_at":null`)
	_, err = repo.Delete(ctx, 1, "alice", newer.ID)
	require.NoError(t, err)
	_, err = store.SetArchived(ctx, 1, "alice", newer.ID, false)
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
}

func TestSessionArchiveSQLiteMigrationRoundTrip(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE sessions (id TEXT PRIMARY KEY,tenant_id INTEGER,user_id TEXT,kind TEXT,updated_at DATETIME,deleted_at DATETIME); INSERT INTO sessions (id) VALUES ('keep')`).Error)
	for _, direction := range []string{"up", "down", "up"} {
		sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "sqlite", "000102_session_archive."+direction+".sql"))
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(sql)).Error)
		require.Equal(t, direction == "up", db.Migrator().HasColumn("sessions", "archived_at"))
		require.Equal(t, direction == "up", db.Migrator().HasIndex("sessions", "idx_sessions_tenant_user_kind_archived_updated"))
	}
	var count int64
	require.NoError(t, db.Table("sessions").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestSessionArchiveLifecycleNotCapped(t *testing.T) {
	repo, db := newSessionRepositoryForTest(t)
	ctx := context.Background()
	now := time.Now()
	rows := make([]types.Session, 501)
	for i := range rows {
		rows[i] = types.Session{TenantID: 1, UserID: "alice", ArchivedAt: &now}
	}
	require.NoError(t, db.CreateInBatches(&rows, 100).Error)
	all, err := repo.(interfaces.SessionLifecycleRepository).GetAllByTenantID(ctx, 1, "alice")
	require.NoError(t, err)
	require.Len(t, all, 501)
	// Create must ignore a caller's prepopulated archive timestamp.
	created, err := repo.Create(ctx, &types.Session{TenantID: 1, UserID: "alice", ArchivedAt: &now})
	require.NoError(t, err)
	require.Nil(t, created.ArchivedAt)
}
