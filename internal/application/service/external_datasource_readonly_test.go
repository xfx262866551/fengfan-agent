package service

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务33/A21：MySQL GRANTS 解析的核心判定。
// 这些是安全判定，写错方向就是把可写账号放进来。
func TestOnlyTemporaryCreate(t *testing.T) {
	cases := []struct {
		grants string
		want   bool
	}{
		// 只有临时表创建权限 → 视为只读可接受
		{"GRANT SELECT, CREATE TEMPORARY TABLES ON db.* TO u@h", true},
		{"GRANT SELECT ON db.* TO u@h; GRANT CREATE TEMPORARY TABLES ON db.* TO u@h", true},
		// 只要还有独立的 CREATE（非临时表）就不能算只读
		{"GRANT SELECT, CREATE ON db.* TO u@h", false},
		{"GRANT SELECT, CREATE TEMPORARY TABLES, CREATE ON db.* TO u@h", false},
		// 完全没有 CREATE 也算"不只是临时表"——调用方据此跳过该项
		{"GRANT SELECT ON db.* TO u@h", false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, onlyTemporaryCreate(tc.grants), "grants=%q", tc.grants)
	}
}

// checkMySQLGrants / checkPostgresPrivileges 的判定依赖真实数据库，
// 在真实 PG 上已现场验证（见提交说明）：
//
//	oa_reader（SELECT only）→ read_only=true，证据 50 张表无写权限
//	postgres（超级用户）    → read_only=false，理由 _typmod_cache INSERT
//
// 这里只锁住"空连接必须报错"与"结果结构默认安全"两条不依赖 DB 的语义。
func TestReadOnlyVerifierNilConnection(t *testing.T) {
	_, err := NewExternalDBReadOnlyVerifier().Verify(nil, nil, nil)
	assert.Error(t, err)
}

func TestReadOnlyCheckResultDefaultsToSafe(t *testing.T) {
	// 零值 ReadOnly=false 是安全默认：忘记赋值时不会误判为"只读"。
	var res ReadOnlyCheckResult
	assert.False(t, res.ReadOnly)
}

// 任务139/A21：SQL Server 只读权限探测的完整正负对照（角色检查、库级权限、表级权限、空库 fail-closed、事务建表探测）。
func TestSQLServerReadOnlyVerifier(t *testing.T) {
	ds := &types.ExternalDataSource{
		Driver: types.ExternalDBSQLServer, Host: "k3-db.example.com", Port: 1433,
		Database: "AIS2026", Username: "k3_reader",
	}
	roleCols := []string{"sysadmin", "securityadmin", "serveradmin", "db_owner", "db_datawriter", "db_ddladmin", "db_securityadmin"}
	tableCols := []string{"full_name", "can_insert", "can_update", "can_delete", "can_alter"}

	t.Run("strictly read-only account passes", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		mock.ExpectQuery("IS_SRVROLEMEMBER").
			WillReturnRows(sqlmock.NewRows(roleCols).AddRow(0, 0, 0, 0, 0, 0, 0))
		mock.ExpectQuery("fn_my_permissions").
			WillReturnRows(sqlmock.NewRows([]string{"permission_name"}).AddRow("CONNECT").AddRow("SELECT"))
		mock.ExpectQuery("DATABASEPROPERTYEX").
			WillReturnRows(sqlmock.NewRows([]string{"updateability"}).AddRow("READ_WRITE"))
		mock.ExpectQuery("FROM sys.tables").
			WillReturnRows(sqlmock.NewRows(tableCols).
				AddRow("[dbo].[T_SAL_ORDER]", 0, 0, 0, 0).
				AddRow("[dbo].[T_STK_INVENTORY]", 0, 0, 0, 0))
		mock.ExpectBegin()
		mock.ExpectExec("CREATE TABLE _weknora_ro_probe").
			WillReturnError(errors.New("CREATE TABLE permission denied in database 'AIS2026'"))
		mock.ExpectExec("CREATE TABLE #weknora_ro_probe").
			WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectRollback()

		res, err := NewExternalDBReadOnlyVerifier().Verify(context.Background(), db, ds)
		require.NoError(t, err)
		assert.True(t, res.ReadOnly)
		assert.Empty(t, res.Reason)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("privileged role member is rejected", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		// db_datawriter = 1
		mock.ExpectQuery("IS_SRVROLEMEMBER").
			WillReturnRows(sqlmock.NewRows(roleCols).AddRow(0, 0, 0, 0, 1, 0, 0))

		res, err := NewExternalDBReadOnlyVerifier().Verify(context.Background(), db, ds)
		require.NoError(t, err)
		assert.False(t, res.ReadOnly)
		assert.Contains(t, res.Reason, "db_datawriter")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("database-level write permission is rejected", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		mock.ExpectQuery("IS_SRVROLEMEMBER").
			WillReturnRows(sqlmock.NewRows(roleCols).AddRow(0, 0, 0, 0, 0, 0, 0))
		mock.ExpectQuery("fn_my_permissions").
			WillReturnRows(sqlmock.NewRows([]string{"permission_name"}).AddRow("SELECT").AddRow("INSERT"))

		res, err := NewExternalDBReadOnlyVerifier().Verify(context.Background(), db, ds)
		require.NoError(t, err)
		assert.False(t, res.ReadOnly)
		assert.Contains(t, res.Reason, "INSERT")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("table-level write permission is rejected", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		mock.ExpectQuery("IS_SRVROLEMEMBER").
			WillReturnRows(sqlmock.NewRows(roleCols).AddRow(0, 0, 0, 0, 0, 0, 0))
		mock.ExpectQuery("fn_my_permissions").
			WillReturnRows(sqlmock.NewRows([]string{"permission_name"}).AddRow("SELECT"))
		mock.ExpectQuery("DATABASEPROPERTYEX").
			WillReturnRows(sqlmock.NewRows([]string{"updateability"}).AddRow("READ_WRITE"))
		mock.ExpectQuery("FROM sys.tables").
			WillReturnRows(sqlmock.NewRows(tableCols).
				AddRow("[dbo].[T_SAL_ORDER]", 0, 1, 0, 0))

		res, err := NewExternalDBReadOnlyVerifier().Verify(context.Background(), db, ds)
		require.NoError(t, err)
		assert.False(t, res.ReadOnly)
		assert.Contains(t, res.Reason, "[dbo].[T_SAL_ORDER]")
		assert.Contains(t, res.Reason, "UPDATE")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("zero user tables on writable database is fail-closed rejected", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		mock.ExpectQuery("IS_SRVROLEMEMBER").
			WillReturnRows(sqlmock.NewRows(roleCols).AddRow(0, 0, 0, 0, 0, 0, 0))
		mock.ExpectQuery("fn_my_permissions").
			WillReturnRows(sqlmock.NewRows([]string{"permission_name"}).AddRow("SELECT"))
		mock.ExpectQuery("DATABASEPROPERTYEX").
			WillReturnRows(sqlmock.NewRows([]string{"updateability"}).AddRow("READ_WRITE"))
		mock.ExpectQuery("FROM sys.tables").
			WillReturnRows(sqlmock.NewRows(tableCols))

		res, err := NewExternalDBReadOnlyVerifier().Verify(context.Background(), db, ds)
		require.NoError(t, err)
		assert.False(t, res.ReadOnly)
		assert.Contains(t, res.Reason, "no user tables")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("behavioral CREATE TABLE in target database is rolled back and rejected", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		mock.ExpectQuery("IS_SRVROLEMEMBER").
			WillReturnRows(sqlmock.NewRows(roleCols).AddRow(0, 0, 0, 0, 0, 0, 0))
		mock.ExpectQuery("fn_my_permissions").
			WillReturnRows(sqlmock.NewRows([]string{"permission_name"}).AddRow("SELECT"))
		mock.ExpectQuery("DATABASEPROPERTYEX").
			WillReturnRows(sqlmock.NewRows([]string{"updateability"}).AddRow("READ_WRITE"))
		mock.ExpectQuery("FROM sys.tables").
			WillReturnRows(sqlmock.NewRows(tableCols).AddRow("[dbo].[T_SAL_ORDER]", 0, 0, 0, 0))
		mock.ExpectBegin()
		mock.ExpectExec("CREATE TABLE _weknora_ro_probe").
			WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectRollback()

		res, err := NewExternalDBReadOnlyVerifier().Verify(context.Background(), db, ds)
		require.NoError(t, err)
		assert.False(t, res.ReadOnly)
		assert.Contains(t, res.Reason, "_weknora_ro_probe")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}
