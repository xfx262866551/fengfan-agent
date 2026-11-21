package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	sqlite3migrate "github.com/golang-migrate/migrate/v4/database/sqlite3"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/stretchr/testify/require"
)

// 任务54（A49①②）：组织架构底座迁移。
//   - 单一根租户唯一索引（versioned/000154 部分唯一索引 / sqlite/000062 COALESCE 表达式索引）
//   - kb_access_grants（借调/分享/再分配统一授权表，design D5）
//   - department_join_requests（部门加入申请，design D6）
//
// 三级租户是跨行引用，DB 层拦不住，由 tenantService.validateTenantParentHierarchy
// 在应用层校验（见 service 包的 tenant_hierarchy_test.go）。
func orgStructureMigrationDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	previousDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(repoRoot))
	t.Cleanup(func() { _ = os.Chdir(previousDir) })

	dbPath := filepath.Join(t.TempDir(), "org-structure.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	db, err := sql.Open("sqlite3", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, dbPath
}

func tableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", name,
	).Scan(&n))
	return n > 0
}

func indexExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?", name,
	).Scan(&n))
	return n > 0
}

func TestOrgStructureSQLiteMigrationCreatesTables(t *testing.T) {
	db, _ := orgStructureMigrationDB(t)

	for _, table := range []string{"kb_access_grants", "department_join_requests"} {
		require.True(t, tableExists(t, db, table), "table %s must exist", table)
	}
	require.True(t, indexExists(t, db, "uq_tenants_single_root"))

	// kb_access_grants 关键列齐全（design D5）
	var n int
	require.NoError(t, db.QueryRow(`
		SELECT COUNT(*) FROM pragma_table_info('kb_access_grants')
		WHERE name IN ('id','kb_id','grant_kind','grantee_user_id','grantee_tenant_id',
			'access_level','expires_at','parent_grant_id','granted_by','approved_by',
			'status','created_at','revoked_at')`,
	).Scan(&n))
	require.Equal(t, 13, n, "kb_access_grants must carry every design-D5 column")

	// department_join_requests 关键列齐全（design D6）
	require.NoError(t, db.QueryRow(`
		SELECT COUNT(*) FROM pragma_table_info('department_join_requests')
		WHERE name IN ('id','user_id','dept_tenant_id','reason','status','reviewed_by','reviewed_at','created_at')`,
	).Scan(&n))
	require.Equal(t, 8, n)

	// 授予对象二选一 CHECK：两个字段都填 → 拒绝
	_, err := db.Exec(`INSERT INTO kb_access_grants (id, kb_id, grant_kind, grantee_user_id, grantee_tenant_id, granted_by)
		VALUES ('g1','kb1','borrow','u1',2,'u2')`)
	require.Error(t, err, "grantee_user_id and grantee_tenant_id are mutually exclusive")
	// 两个字段都空 → 拒绝
	_, err = db.Exec(`INSERT INTO kb_access_grants (id, kb_id, grant_kind, granted_by)
		VALUES ('g1','kb1','borrow','u2')`)
	require.Error(t, err, "one grantee side is required")
}

func TestOrgStructureSQLiteSingleRootConstraint(t *testing.T) {
	db, _ := orgStructureMigrationDB(t)

	// ① 正对照：第一个根租户可以建
	_, err := db.Exec("INSERT INTO tenants (id, name, business) VALUES (1, 'company', 'b')")
	require.NoError(t, err, "first root tenant must be allowed")

	// ② 负对照：第二个根租户被唯一索引拒绝（A49②）
	_, err = db.Exec("INSERT INTO tenants (id, name, business) VALUES (2, 'second-root', 'b')")
	require.Error(t, err, "a second root tenant must be rejected")

	// ③ 正对照：同根下多个部门（子租户）没问题
	_, err = db.Exec("INSERT INTO tenants (id, name, business, parent_id) VALUES (3, 'dept-a', 'b', 1)")
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO tenants (id, name, business, parent_id) VALUES (4, 'dept-b', 'b', 1)")
	require.NoError(t, err)

	// ④ 软删除的旧根租户不能挡住新根租户（GORM DeletedAt 语义：置 deleted_at 不删行）
	_, err = db.Exec("UPDATE tenants SET deleted_at = CURRENT_TIMESTAMP WHERE id = 1")
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO tenants (id, name, business) VALUES (5, 'new-root', 'b')")
	require.NoError(t, err, "a fresh root must be allowed after the old root is soft-deleted")
}

func TestOrgStructureSQLiteMigrationUpDown(t *testing.T) {
	db, dbPath := orgStructureMigrationDB(t)

	sqlDB, err := sql.Open("sqlite3", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	driver, err := sqlite3migrate.WithInstance(sqlDB, &sqlite3migrate.Config{})
	require.NoError(t, err)
	m, err := migrate.NewWithDatabaseInstance("file://migrations/sqlite", "sqlite3", driver)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })

	// 000062 不再是链顶（后续迁移如 000063 借调队列落在其上），显式定位
	// 到 000062 再 down/up，而不是从顶部 Steps(-1)。
	require.NoError(t, m.Force(62))
	// down 一步：两张新表与唯一索引消失，回到任务 54 之前
	require.NoError(t, m.Steps(-1))
	require.False(t, tableExists(t, db, "kb_access_grants"))
	require.False(t, tableExists(t, db, "department_join_requests"))
	require.False(t, indexExists(t, db, "uq_tenants_single_root"))

	// 再 up：结构回来且约束仍生效
	require.NoError(t, m.Steps(1))
	require.True(t, tableExists(t, db, "kb_access_grants"))
	require.True(t, indexExists(t, db, "uq_tenants_single_root"))

	_, err = db.Exec("INSERT INTO tenants (id, name, business) VALUES (1, 'company', 'b')")
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO tenants (id, name, business) VALUES (2, 'second-root', 'b')")
	require.Error(t, err, "single-root constraint must survive an up/down/up cycle")
}
