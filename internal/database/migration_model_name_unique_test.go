package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	sqlite3migrate "github.com/golang-migrate/migrate/v4/database/sqlite3"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务84（任务50 §3.1/§3.4）：模型同名唯一。
//
//   - 唯一索引 (tenant_id, type, lower(name)) WHERE deleted_at IS NULL
//     —— 大小写不敏感、软删除不占名额、不同类型/不同租户同名允许；
//   - 清理存量重复与索引在同一个迁移里（先清后建索引），保留优先级：
//     被 tenants.default_settings 引用的 > created_at 更早的，其余软删除。
//
// 在 sqlite/000064 与 000065 之间插入重复数据，验证 000065 的清理与索引。
func modelNameUniqueMigration(t *testing.T) (*sql.DB, string) {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	previousDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(repoRoot))
	t.Cleanup(func() { _ = os.Chdir(previousDir) })

	dbPath := filepath.Join(t.TempDir(), "model-name-unique.db")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite3", dbPath)
		require.NoError(t, err)
		return db
	}

	db := open()
	driver, err := sqlite3migrate.WithInstance(db, &sqlite3migrate.Config{})
	require.NoError(t, err)
	m, err := migrate.NewWithDatabaseInstance("file://migrations/sqlite", "sqlite3", driver)
	require.NoError(t, err)

	// 000064 为止：库里可以存在重复；随后插入存量重复，再由 000065 清理。
	require.NoError(t, m.Migrate(64))

	insertModelRow(t, db, "m-early", 1, "glm-5.3-flash", "KnowledgeQA", "2026-01-02 03:04:05")
	insertModelRow(t, db, "m-ref", 1, "glm-5.3-flash", "KnowledgeQA", "2026-02-02 03:04:05")
	insertModelRow(t, db, "m-case-early", 1, "Case-Model", "KnowledgeQA", "2026-01-03 03:04:05")
	insertModelRow(t, db, "m-case-late", 1, "case-model", "KnowledgeQA", "2026-02-03 03:04:05")
	insertModelRow(t, db, "m-other-type", 1, "glm-5.3-flash", "Embedding", "2026-01-04 03:04:05")
	insertModelRow(t, db, "m-other-tenant", 2, "glm-5.3-flash", "KnowledgeQA", "2026-01-05 03:04:05")
	_, err = db.Exec(
		`INSERT INTO models (id, tenant_id, name, type, source, parameters, status, created_at, deleted_at)
		 VALUES ('m-deleted', 1, 'glm-5.3-flash', 'KnowledgeQA', 'remote', '{}', 'active',
		         '2026-01-06 03:04:05', '2026-01-07 00:00:00')`,
	)
	require.NoError(t, err)

	_, err = db.Exec(
		`INSERT INTO tenants (id, name, business, default_settings)
		 VALUES (1, 'root', 'b', '{"chat_model_id":"m-ref"}')`,
	)
	require.NoError(t, err)

	// 000065：先清后建索引（同一迁移，顺序不能反）。
	require.NoError(t, m.Migrate(65))
	// golang-migrate 的 sqlite3 driver 在 Close 时会关掉底层连接；
	// Close 返回 (source error, database error) 两个值。
	srcErr, dbErr := m.Close()
	require.NoError(t, srcErr)
	require.NoError(t, dbErr)
	reopened := open()
	t.Cleanup(func() { _ = reopened.Close() })
	return reopened, dbPath
}

func insertModelRow(t *testing.T, db *sql.DB, id string, tenantID int, name, modelType, createdAt string) {
	t.Helper()
	_, err := db.Exec(
		`INSERT INTO models (id, tenant_id, name, type, source, parameters, status, created_at)
		 VALUES (?, ?, ?, ?, 'remote', '{}', 'active', ?)`,
		id, tenantID, name, modelType, createdAt,
	)
	require.NoError(t, err, "insert model %s", id)
}

func modelDeletedAt(t *testing.T, db *sql.DB, id string) sql.NullString {
	t.Helper()
	var deleted sql.NullString
	require.NoError(t, db.QueryRow(`SELECT deleted_at FROM models WHERE id = ?`, id).Scan(&deleted))
	return deleted
}

func TestModelNameUniqueMigrationDedupesBeforeIndex(t *testing.T) {
	db, _ := modelNameUniqueMigration(t)

	require.True(t, indexExists(t, db, "idx_models_tenant_type_name"))

	assert.Empty(t, modelDeletedAt(t, db, "m-ref").String,
		"被 default_settings 引用的行保留（即使创建更晚）")
	assert.NotEmpty(t, modelDeletedAt(t, db, "m-early").String,
		"创建更早但未被引用的重复行被软删除")
	assert.Empty(t, modelDeletedAt(t, db, "m-case-early").String,
		"大小写同名组保留创建早的")
	assert.NotEmpty(t, modelDeletedAt(t, db, "m-case-late").String)
	assert.Empty(t, modelDeletedAt(t, db, "m-other-type").String,
		"不同类型同名不参与分组")
	assert.Empty(t, modelDeletedAt(t, db, "m-other-tenant").String,
		"跨租户同名不参与分组")
	// SQLite 驱动会把 DATETIME 规范化成 RFC3339 文本，只断言「仍是当初的软删时间」。
	mDeleted := modelDeletedAt(t, db, "m-deleted")
	require.True(t, mDeleted.Valid, "迁移不改动已有软删行")
	assert.Contains(t, mDeleted.String, "2026-01-07", "软删时间不被清理脚本触碰")

	var activeCount int
	require.NoError(t, db.QueryRow(
		`SELECT COUNT(*) FROM models
		 WHERE tenant_id = 1 AND type = 'KnowledgeQA'
		   AND lower(name) = lower('glm-5.3-flash') AND deleted_at IS NULL`,
	).Scan(&activeCount))
	assert.Equal(t, 1, activeCount, "迁移后同组只留一条活跃（验收⑥）")

	// 唯一索引负对照：同租户同类型同名（大小写不同）再插入 → 被索引拒绝。
	_, err := db.Exec(
		`INSERT INTO models (id, tenant_id, name, type, source, parameters, status)
		 VALUES ('m-dup-new', 1, 'GLM-5.3-FLASH', 'KnowledgeQA', 'remote', '{}', 'active')`,
	)
	require.Error(t, err, "同名重复插入必须被唯一索引拒绝")

	// 正对照：不同类型（Rerank；Embedding 已被 m-other-type 占用）、不同租户允许（验收③⑦）。
	_, err = db.Exec(
		`INSERT INTO models (id, tenant_id, name, type, source, parameters, status)
		 VALUES ('m-ok-rerank', 1, 'glm-5.3-flash', 'Rerank', 'remote', '{}', 'active')`,
	)
	require.NoError(t, err)
	// 跨租户同名允许：租户 2 已有同名行（m-other-tenant），租户 3 是首次创建。
	_, err = db.Exec(
		`INSERT INTO models (id, tenant_id, name, type, source, parameters, status)
		 VALUES ('m-ok-tenant3', 3, 'glm-5.3-flash', 'KnowledgeQA', 'remote', '{}', 'active')`,
	)
	require.NoError(t, err)

	// 软删除后可重建同名（验收⑤，WHERE deleted_at IS NULL 生效）：
	// Rerank 组同名在活跃时不能插入，软删后可以（大小写不同也算同名）。
	_, err = db.Exec(
		`INSERT INTO models (id, tenant_id, name, type, source, parameters, status)
		 VALUES ('m-ok-recreate', 1, 'GLM-5.3-FLASH', 'Rerank', 'remote', '{}', 'active')`,
	)
	require.Error(t, err, "活跃同名仍在时不能插入")
	_, err = db.Exec(`UPDATE models SET deleted_at = CURRENT_TIMESTAMP WHERE id = 'm-ok-rerank'`)
	require.NoError(t, err)
	_, err = db.Exec(
		`INSERT INTO models (id, tenant_id, name, type, source, parameters, status)
		 VALUES ('m-ok-recreate', 1, 'GLM-5.3-FLASH', 'Rerank', 'remote', '{}', 'active')`,
	)
	require.NoError(t, err, "软删除后必须可以重建同名")
}
