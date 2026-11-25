package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	sqlite3migrate "github.com/golang-migrate/migrate/v4/database/sqlite3"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务156返工 P1-1：000076 迁移在跑之前要先清洗历史重复行。
//
// 这条必须验在**迁移本身**上，而不是只验仓储：历史版本每次点踩都插新行，
// 生产库里已经在攒重复；若 up 不先 DELETE 就建唯一索引，迁移会直接失败。
//
// 做法：先迁到 75（此时重复行还能存在），插 3 条同 (tenant,user,message) 的行
// 与 2 条空 message_id 行，再迁到 76，断言前者只剩最新 1 条、后者一条不少。
func TestSQLiteMigrationsDedupeMessageFeedback(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	chdirAndRestore(t, repoRoot)

	dbPath := filepath.Join(t.TempDir(), "dedupe.db")
	db, err := sql.Open("sqlite3", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	driver, err := sqlite3migrate.WithInstance(db, &sqlite3migrate.Config{})
	require.NoError(t, err)
	m, err := migrate.NewWithDatabaseInstance("file://migrations/sqlite", "sqlite3", driver)
	require.NoError(t, err)

	// 1) 迁到 000075：此时还没有唯一约束。
	require.NoError(t, m.Migrate(75))
	version, dirty, err := m.Version()
	require.NoError(t, err)
	require.Equal(t, uint(75), version)
	require.False(t, dirty)

	// 2) 造 3 条同 (tenant,user,message) 的重复行 + 2 条空 message_id 行。
	insert := func(id, messageID, reason, createdAt string) {
		_, insertErr := db.Exec(`
INSERT INTO message_feedback
    (id, tenant_id, user_id, session_id, message_id, question, rating, comment, used_in_golden, created_at, reason)
VALUES (?, 1, 'u1', 's1', ?, '问题', 'down', '', 0, ?, ?)`,
			id, messageID, createdAt, reason)
		require.NoError(t, insertErr)
	}
	insert("dup-1", "msg-1", "outdated", "2026-11-20 10:00:00")
	insert("dup-2", "msg-1", "irrelevant", "2026-11-21 10:00:00")
	insert("dup-3", "msg-1", "missing_citation", "2026-11-22 10:00:00")
	// 空串 message_id 不受唯一约束：两行都应保留。
	insert("blank-1", "", "outdated", "2026-11-20 11:00:00")
	insert("blank-2", "", "other", "2026-11-21 11:00:00")

	// 3) 迁到 000076。
	require.NoError(t, m.Migrate(76))
	version, dirty, err = m.Version()
	require.NoError(t, err)
	require.Equal(t, uint(76), version, "迁移应跑到 76")
	require.False(t, dirty)

	// 4) 同消息只剩最新那条。
	var dupCount int
	require.NoError(t, db.QueryRow(
		`SELECT COUNT(*) FROM message_feedback WHERE message_id = 'msg-1'`).Scan(&dupCount))
	assert.Equal(t, 1, dupCount, "同一 (tenant,user,message) 的重复行应被清洗")

	var survivingReason string
	require.NoError(t, db.QueryRow(
		`SELECT reason FROM message_feedback WHERE message_id = 'msg-1'`).Scan(&survivingReason))
	assert.Equal(t, "missing_citation", survivingReason, "保留的应是最新一条")

	// 5) 空串行一个都不能被删。
	var blankCount int
	require.NoError(t, db.QueryRow(
		`SELECT COUNT(*) FROM message_feedback WHERE message_id = ''`).Scan(&blankCount))
	assert.Equal(t, 2, blankCount, "空 message_id 的行不受唯一约束，不得被清洗")

	// 6) 唯一索引真的建了。
	require.True(t, sqliteIndexExists(t, db, "uq_message_feedback_user_message"),
		"000076 应建立 uq_message_feedback_user_message")

	// 7) 索引真的生效：再插一条同 (tenant,user,message) 必须失败。
	_, insertErr := db.Exec(`
INSERT INTO message_feedback
    (id, tenant_id, user_id, session_id, message_id, question, rating, comment, used_in_golden, created_at, reason)
VALUES ('dup-4', 1, 'u1', 's1', 'msg-1', '问题', 'down', '', 0, '2026-11-23 10:00:00', 'other')`)
	require.Error(t, insertErr, "唯一索引应阻止新的重复行")

	// 8) down 可回滚（索引被移除）。
	require.NoError(t, m.Steps(-1))
}
