package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPGMigration000192ProdReadinessContract(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	upBytes, err := os.ReadFile(filepath.Join(
		repoRoot, "migrations", "versioned", "000192_prod_readiness_schema_and_indexes.up.sql",
	))
	require.NoError(t, err)
	upSQL := string(upBytes)

	// 1. Synthetic user_id columns widened to VARCHAR(64)
	for _, table := range []string{"llm_usage", "no_answer_records"} {
		require.Contains(t, upSQL, "ALTER TABLE "+table)
		require.Contains(t, upSQL, "ALTER COLUMN user_id TYPE VARCHAR(64)")
	}

	// 2. request_id columns widened to VARCHAR(128) across tracing tables
	for _, table := range []string{
		"messages",
		"llm_usage",
		"workflow_runs",
		"api_key_usage_records",
		"agent_trajectories",
	} {
		require.Contains(t, upSQL, "ALTER TABLE "+table)
		require.Contains(t, upSQL, "ALTER COLUMN request_id TYPE VARCHAR(128)")
	}

	downBytes, err := os.ReadFile(filepath.Join(
		repoRoot, "migrations", "versioned", "000192_prod_readiness_schema_and_indexes.down.sql",
	))
	require.NoError(t, err)
	downSQL := string(downBytes)
	require.Contains(t, downSQL, "ALTER TABLE llm_usage")
	require.Contains(t, downSQL, "ALTER TABLE messages")
	require.Contains(t, downSQL, "ALTER TABLE no_answer_records")
}

func TestSQLiteMigration000096DedupUniqueIndexesAndRollback(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	chdirAndRestore(t, copySQLiteMigrationsThrough(t, repoRoot, 95))

	dbPath := filepath.Join(t.TempDir(), "task229_000096.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	db := openSQLiteDB(t, dbPath)
	version, dirty := sqliteMigrationState(t, db)
	require.Equal(t, 95, version)
	require.False(t, dirty)

	// Disable FK enforcement only while seeding synthetic pre-000096 duplicates.
	_, err := db.Exec("PRAGMA foreign_keys = OFF;")
	require.NoError(t, err)

	// Seed duplicate active organizations: two with duplicate invite_code, one with empty invite_code.
	_, err = db.Exec(`
		INSERT INTO organizations (id, name, owner_id, owner_tenant_id, invite_code, created_at, updated_at, deleted_at)
		VALUES
			('org-old',   'Old Org',   'u1', 1, 'INV-DUP', '2026-01-01 00:00:00', '2026-01-01 00:00:00', NULL),
			('org-new',   'New Org',   'u1', 1, 'INV-DUP', '2026-01-02 00:00:00', '2026-01-05 00:00:00', NULL),
			('org-empty', 'Empty Inv', 'u2', 1, '',        '2026-01-01 00:00:00', '2026-01-01 00:00:00', NULL),
			('org-empty2','Empty 2',   'u3', 1, '',        '2026-01-01 00:00:00', '2026-01-02 00:00:00', NULL);
	`)
	require.NoError(t, err)

	// Seed duplicate active kb_shares for same (knowledge_base_id, organization_id).
	_, err = db.Exec(`
		INSERT INTO kb_shares (id, knowledge_base_id, organization_id, shared_by_user_id, source_tenant_id, permission, created_at, updated_at, deleted_at)
		VALUES
			('kbs-old', 'kb-1', 'org-new', 'u1', 1, 'viewer', '2026-01-01 00:00:00', '2026-01-01 00:00:00', NULL),
			('kbs-new', 'kb-1', 'org-new', 'u1', 1, 'editor', '2026-01-02 00:00:00', '2026-01-05 00:00:00', NULL);
	`)
	require.NoError(t, err)

	// Seed duplicate active agent_shares for same (agent_id, source_tenant_id, organization_id).
	_, err = db.Exec(`
		INSERT INTO agent_shares (id, agent_id, organization_id, shared_by_user_id, source_tenant_id, permission, created_at, updated_at, deleted_at)
		VALUES
			('ags-old', 'ag-1', 'org-new', 'u1', 1, 'viewer', '2026-01-01 00:00:00', '2026-01-01 00:00:00', NULL),
			('ags-new', 'ag-1', 'org-new', 'u1', 1, 'editor', '2026-01-02 00:00:00', '2026-01-05 00:00:00', NULL);
	`)
	require.NoError(t, err)

	// Upgrade to version 96.
	chdirAndRestore(t, repoRoot)
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	version, dirty = sqliteMigrationState(t, db)
	require.Equal(t, expectedSQLiteMigrationVersion, version)
	require.False(t, dirty)

	// Verify empty invite_code normalized to NULL and both empty-code orgs remain active.
	var nullCount int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM organizations WHERE id IN ('org-empty', 'org-empty2') AND invite_code IS NULL AND deleted_at IS NULL",
	).Scan(&nullCount))
	require.Equal(t, 2, nullCount)

	// Verify newest duplicate survived while older duplicate was soft-deleted.
	var survivingOrgID string
	require.NoError(t, db.QueryRow(
		"SELECT id FROM organizations WHERE invite_code = 'INV-DUP' AND deleted_at IS NULL",
	).Scan(&survivingOrgID))
	require.Equal(t, "org-new", survivingOrgID)

	var oldOrgDeleted int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM organizations WHERE id = 'org-old' AND deleted_at IS NOT NULL",
	).Scan(&oldOrgDeleted))
	require.Equal(t, 1, oldOrgDeleted)

	var survivingKBSID string
	require.NoError(t, db.QueryRow(
		"SELECT id FROM kb_shares WHERE knowledge_base_id = 'kb-1' AND organization_id = 'org-new' AND deleted_at IS NULL",
	).Scan(&survivingKBSID))
	require.Equal(t, "kbs-new", survivingKBSID)

	var survivingAGSID string
	require.NoError(t, db.QueryRow(
		"SELECT id FROM agent_shares WHERE agent_id = 'ag-1' AND source_tenant_id = 1 AND organization_id = 'org-new' AND deleted_at IS NULL",
	).Scan(&survivingAGSID))
	require.Equal(t, "ags-new", survivingAGSID)

	// Verify all three partial unique indexes exist and reject active duplicates.
	require.True(t, sqliteIndexExists(t, db, "idx_organizations_invite_code"))
	require.True(t, sqliteIndexExists(t, db, "idx_kb_shares_kb_org"))
	require.True(t, sqliteIndexExists(t, db, "idx_agent_shares_agent_org"))

	_, err = db.Exec(`
		INSERT INTO organizations (id, name, owner_id, owner_tenant_id, invite_code)
		VALUES ('org-dup-fail', 'Dup', 'u1', 1, 'INV-DUP');
	`)
	require.Error(t, err)
	require.True(t, strings.Contains(strings.ToLower(err.Error()), "unique"))

	_, err = db.Exec(`
		INSERT INTO kb_shares (id, knowledge_base_id, organization_id, shared_by_user_id, source_tenant_id)
		VALUES ('kbs-dup-fail', 'kb-1', 'org-new', 'u1', 1);
	`)
	require.Error(t, err)

	_, err = db.Exec(`
		INSERT INTO agent_shares (id, agent_id, organization_id, shared_by_user_id, source_tenant_id)
		VALUES ('ags-dup-fail', 'ag-1', 'org-new', 'u1', 1);
	`)
	require.Error(t, err)

	// Verify rollback script drops all three indexes cleanly without deleting rows.
	downBytes, err := os.ReadFile(filepath.Join(
		repoRoot, "migrations", "sqlite", "000096_prod_readiness_schema_and_indexes.down.sql",
	))
	require.NoError(t, err)
	_, err = db.Exec(string(downBytes))
	require.NoError(t, err)

	require.False(t, sqliteIndexExists(t, db, "idx_organizations_invite_code"))
	require.False(t, sqliteIndexExists(t, db, "idx_kb_shares_kb_org"))
	require.False(t, sqliteIndexExists(t, db, "idx_agent_shares_agent_org"))

	var orgRows int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM organizations").Scan(&orgRows))
	require.Equal(t, 4, orgRows)
}
