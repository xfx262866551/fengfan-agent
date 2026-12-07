package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSQLiteMigration000095HardeningAndRollback(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	chdirAndRestore(t, copySQLiteMigrationsThrough(t, repoRoot, 94))

	dbPath := filepath.Join(t.TempDir(), "audit-20261207.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))
	db := openSQLiteDB(t, dbPath)

	// Simulate pre-000090 dirty state where duplicate running eval rows existed before unique index,
	// plus valid and orphan kb_document_acl_rules rows before FK cascade hardening.
	_, err := db.Exec(`DROP INDEX IF EXISTS uq_eval_runs_tenant_running`)
	require.NoError(t, err)
	_, err = db.Exec(`DROP INDEX IF EXISTS uq_eval_deep_runs_tenant_running`)
	require.NoError(t, err)

	_, err = db.Exec(`
		INSERT INTO eval_runs (id, started_at, status, trigger_kind, tenant_id, created_at)
		VALUES
			(101, '2026-12-07 01:00:00', 'running', 'manual', 7, '2026-12-07 01:00:00'),
			(102, '2026-12-07 02:00:00', 'running', 'manual', 7, '2026-12-07 02:00:00')
	`)
	require.NoError(t, err)

	_, err = db.Exec(`
		INSERT INTO eval_deep_runs (id, tenant_id, suite_type, status, created_at)
		VALUES
			('deep-old', 7, 'rag_judge', 'running', '2026-12-07 01:00:00'),
			('deep-latest', 7, 'rag_judge', 'running', '2026-12-07 02:00:00')
	`)
	require.NoError(t, err)

	_, err = db.Exec(`
		INSERT INTO knowledge_bases (id, name, tenant_id, embedding_model_id, summary_model_id)
		VALUES ('kb-valid', 'Valid KB', 7, 'emb-1', 'sum-1')
	`)
	require.NoError(t, err)
	_, err = db.Exec(`
		INSERT INTO knowledges (id, tenant_id, knowledge_base_id, type, title, source)
		VALUES ('doc-valid', 7, 'kb-valid', 'passage', 'Valid Doc', 'feishu_docs')
	`)
	require.NoError(t, err)
	_, err = db.Exec(`
		INSERT INTO kb_document_acl_rules (id, tenant_id, knowledge_base_id, knowledge_id, acl_mode, allowed_user_ids)
		VALUES
			('acl-valid', 7, 'kb-valid', 'doc-valid', 'restricted', '["u-1"]'),
			('acl-orphan-doc', 7, 'kb-valid', 'doc-missing', 'restricted', '["u-1"]'),
			('acl-orphan-kb', 7, 'kb-missing', 'doc-valid', 'restricted', '["u-1"]')
	`)
	require.NoError(t, err)

	// Apply migration 000095 from full repo.
	chdirAndRestore(t, repoRoot)
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	version, dirty := sqliteMigrationState(t, db)
	require.Equal(t, expectedSQLiteMigrationVersion, version)
	require.False(t, dirty)

	// 1. Only latest running eval_runs / eval_deep_runs survived as 'running', older marked 'failed'.
	var status101, status102 string
	require.NoError(t, db.QueryRow(`SELECT status FROM eval_runs WHERE id = 101`).Scan(&status101))
	require.NoError(t, db.QueryRow(`SELECT status FROM eval_runs WHERE id = 102`).Scan(&status102))
	assert.Equal(t, "failed", status101)
	assert.Equal(t, "running", status102)

	var statusDeepOld, statusDeepLatest string
	require.NoError(t, db.QueryRow(`SELECT status FROM eval_deep_runs WHERE id = 'deep-old'`).Scan(&statusDeepOld))
	require.NoError(t, db.QueryRow(`SELECT status FROM eval_deep_runs WHERE id = 'deep-latest'`).Scan(&statusDeepLatest))
	assert.Equal(t, "failed", statusDeepOld)
	assert.Equal(t, "running", statusDeepLatest)

	// Unique partial index enforces single running row per tenant.
	_, err = db.Exec(`
		INSERT INTO eval_runs (id, started_at, status, trigger_kind, tenant_id, created_at)
		VALUES (103, '2026-12-07 03:00:00', 'running', 'manual', 7, '2026-12-07 03:00:00')
	`)
	require.Error(t, err, "uq_eval_runs_tenant_running must block duplicate running row")

	// 2. workflow_definitions published trigger index must include WHERE deleted_at IS NULL.
	var wfIdxSQL string
	require.NoError(t, db.QueryRow(
		`SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_workflow_definitions_published_trigger'`,
	).Scan(&wfIdxSQL))
	assert.Contains(t, strings.ToUpper(wfIdxSQL), "WHERE DELETED_AT IS NULL")

	// 3. kb_document_acl_rules cleaned orphans, preserved valid row, and cascades ON DELETE.
	var aclCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM kb_document_acl_rules`).Scan(&aclCount))
	require.Equal(t, 1, aclCount)

	_, err = db.Exec(`PRAGMA foreign_keys = ON`)
	require.NoError(t, err)
	_, err = db.Exec(`DELETE FROM knowledges WHERE id = 'doc-valid'`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM kb_document_acl_rules`).Scan(&aclCount))
	assert.Equal(t, 0, aclCount, "deleting knowledges row must cascade delete kb_document_acl_rules")

	// 4. Down migration executes cleanly.
	downSQL, err := os.ReadFile(filepath.Join(
		repoRoot, "migrations/sqlite/000095_audit_20261207_schema_hardening.down.sql",
	))
	require.NoError(t, err)
	_, err = db.Exec(string(downSQL))
	require.NoError(t, err)
}

func TestSQLiteHistoricalDownMigrations000071And000093(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)

	t.Run("000093 down drops users.avatar_variant", func(t *testing.T) {
		chdirAndRestore(t, copySQLiteMigrationsThrough(t, repoRoot, 93))
		dbPath := filepath.Join(t.TempDir(), "down-93.db")
		require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))
		db := openSQLiteDB(t, dbPath)
		require.True(t, sqliteColumnExists(t, db, "users", "avatar_variant"))

		down, err := os.ReadFile(filepath.Join(repoRoot, "migrations/sqlite/000093_member_avatar_variant.down.sql"))
		require.NoError(t, err)
		_, err = db.Exec(string(down))
		require.NoError(t, err)
		assert.False(t, sqliteColumnExists(t, db, "users", "avatar_variant"),
			"000093.down.sql must drop users.avatar_variant instead of no-op SELECT 1")
	})

	t.Run("000071 down drops llm_usage metering columns and allows clean re-up", func(t *testing.T) {
		chdirAndRestore(t, copySQLiteMigrationsThrough(t, repoRoot, 71))
		dbPath := filepath.Join(t.TempDir(), "down-71.db")
		require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))
		db := openSQLiteDB(t, dbPath)
		require.True(t, sqliteColumnExists(t, db, "llm_usage", "model_id"))
		require.True(t, sqliteColumnExists(t, db, "llm_usage", "estimated_cost_micros"))

		down, err := os.ReadFile(filepath.Join(repoRoot, "migrations/sqlite/000071_llm_usage_metering_columns.down.sql"))
		require.NoError(t, err)
		_, err = db.Exec(string(down))
		require.NoError(t, err)
		assert.False(t, sqliteColumnExists(t, db, "llm_usage", "model_id"))
		assert.False(t, sqliteColumnExists(t, db, "llm_usage", "estimated_cost_micros"))

		up, err := os.ReadFile(filepath.Join(repoRoot, "migrations/sqlite/000071_llm_usage_metering_columns.up.sql"))
		require.NoError(t, err)
		_, err = db.Exec(string(up))
		require.NoError(t, err, "re-applying 000071.up.sql after 000071.down.sql must succeed")
	})
}

func TestSQLiteUpgradeFrom000089WithDuplicateRunningRows(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	chdirAndRestore(t, copySQLiteMigrationsThrough(t, repoRoot, 89))

	dbPath := filepath.Join(t.TempDir(), "upgrade-from-89.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))
	db := openSQLiteDB(t, dbPath)

	_, err := db.Exec(`
		INSERT INTO eval_runs (id, started_at, status, trigger_kind, tenant_id, created_at)
		VALUES
			(201, '2026-12-07 01:00:00', 'running', 'manual', 9, '2026-12-07 01:00:00'),
			(202, '2026-12-07 02:00:00', 'running', 'manual', 9, '2026-12-07 02:00:00')
	`)
	require.NoError(t, err)

	_, err = db.Exec(`
		INSERT INTO eval_deep_runs (id, tenant_id, suite_type, status, created_at)
		VALUES
			('deep-89-old', 9, 'rag_judge', 'running', '2026-12-07 01:00:00'),
			('deep-89-new', 9, 'rag_judge', 'running', '2026-12-07 02:00:00')
	`)
	require.NoError(t, err)

	// Upgrading directly from v89 -> v95 crosses 000090.up.sql BEFORE 000095.up.sql;
	// 000090.up.sql must clean duplicate running rows before creating unique partial indexes.
	chdirAndRestore(t, repoRoot)
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	version, dirty := sqliteMigrationState(t, db)
	require.Equal(t, expectedSQLiteMigrationVersion, version)
	require.False(t, dirty)

	var stOld, stNew string
	require.NoError(t, db.QueryRow(`SELECT status FROM eval_runs WHERE id = 201`).Scan(&stOld))
	require.NoError(t, db.QueryRow(`SELECT status FROM eval_runs WHERE id = 202`).Scan(&stNew))
	assert.Equal(t, "failed", stOld)
	assert.Equal(t, "running", stNew)
}

func TestPostgresMigration000191Contract(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	upBytes, err := os.ReadFile(filepath.Join(
		repoRoot, "migrations/versioned/000191_audit_20261207_schema_hardening.up.sql",
	))
	require.NoError(t, err)
	up := string(upBytes)

	assert.Contains(t, up, "IRREVERSIBLE")
	assert.Contains(t, up, "ALTER TABLE wiki_portals")
	assert.Contains(t, up, "TYPE BIGINT")
	assert.Contains(t, up, "kb_document_acl_rules")
	assert.Contains(t, up, "REFERENCES knowledge_bases(id) ON DELETE CASCADE")
	assert.Contains(t, up, "REFERENCES knowledges(id) ON DELETE CASCADE")

	downBytes, err := os.ReadFile(filepath.Join(
		repoRoot, "migrations/versioned/000191_audit_20261207_schema_hardening.down.sql",
	))
	require.NoError(t, err)
	down := string(downBytes)
	assert.Contains(t, down, "DROP CONSTRAINT IF EXISTS")
	assert.Contains(t, down, "ALTER TABLE wiki_portals")
}
