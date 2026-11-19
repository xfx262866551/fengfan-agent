package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// newSessionHistorySvc 建 sqlite 内存库，表结构对齐上游真实 schema：
// sessions（000000_init + 000039 加 user_id）与 messages（000000_init）。
func newSessionHistorySvc(t *testing.T) *SessionHistoryService {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`
		CREATE TABLE IF NOT EXISTS sessions (
			id VARCHAR(64) PRIMARY KEY, tenant_id INTEGER NOT NULL DEFAULT 0,
			title VARCHAR(255), user_id VARCHAR(36),
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
		CREATE TABLE IF NOT EXISTS messages (
			id VARCHAR(64) PRIMARY KEY, request_id VARCHAR(36),
			session_id VARCHAR(64), role VARCHAR(16), content TEXT,
			is_completed BOOLEAN DEFAULT 0,
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
	`).Error)
	return NewSessionHistoryService(db)
}

// A15 正例：导出会话（仅 owner 可导出）
func TestExportSessionByOwner(t *testing.T) {
	svc := newSessionHistorySvc(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Exec(
		`INSERT INTO sessions (id, tenant_id, title, user_id, created_at) VALUES ('s1', 1, '测试', 'user-1', datetime('now'))`).Error)
	require.NoError(t, svc.db.Exec(
		`INSERT INTO messages (id, session_id, role, content, created_at) VALUES ('m1', 's1', 'user', '你好', datetime('now'))`).Error)
	export, err := svc.ExportSession(ctx, "user-1", "s1")
	require.NoError(t, err)
	assert.Equal(t, "s1", export.SessionID)
	require.Len(t, export.Messages, 1)
}

// A15 隔离负对照：非 owner 不可导出
func TestExportSessionNotOwned(t *testing.T) {
	svc := newSessionHistorySvc(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Exec(
		`INSERT INTO sessions (id, tenant_id, title, user_id, created_at) VALUES ('s1', 1, '测试', 'user-1', datetime('now'))`).Error)
	_, err := svc.ExportSession(ctx, "user-2", "s1")
	require.Error(t, err)
}

// A15 自助删除：软删后不可再导出
func TestDeleteSessionSoftDelete(t *testing.T) {
	svc := newSessionHistorySvc(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Exec(
		`INSERT INTO sessions (id, tenant_id, title, user_id, created_at) VALUES ('s1', 1, '测试', 'user-1', datetime('now'))`).Error)
	require.NoError(t, svc.DeleteSession(ctx, "user-1", "s1"))
	_, err := svc.ExportSession(ctx, "user-1", "s1")
	require.Error(t, err) // 软删后查不到
}

// A15 留存清理：超期消息删除，未超期保留（真实 messages 表）
func TestRetentionSweepPrunesOldMessages(t *testing.T) {
	svc := newSessionHistorySvc(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Exec(
		`INSERT INTO messages (id, session_id, role, content, created_at)
		 VALUES ('old', 's1', 'user', '旧', datetime('now', '-200 days'))`).Error)
	require.NoError(t, svc.db.Exec(
		`INSERT INTO messages (id, session_id, role, content, created_at)
		 VALUES ('new', 's1', 'user', '新', datetime('now'))`).Error)

	deleted, err := svc.RetentionSweep(ctx, 180)
	require.NoError(t, err)
	assert.Equal(t, int64(1), deleted)
	var rest []string
	require.NoError(t, svc.db.Table("messages").Pluck("id", &rest).Error)
	assert.Equal(t, []string{"new"}, rest)
}
