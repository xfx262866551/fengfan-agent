package rls

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func newMockPG(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		Logger: gormlogger.Discard, SkipDefaultTransaction: true,
	})
	require.NoError(t, err)
	return db, mock
}

func TestIsRLSEnforced(t *testing.T) {
	for _, v := range []string{"1", "true", "YES", " on "} {
		t.Setenv("WEKNORA_DB_RLS_ENFORCED", v)
		assert.True(t, IsRLSEnforced(), v)
	}
	for _, v := range []string{"", "0", "false", "off"} {
		t.Setenv("WEKNORA_DB_RLS_ENFORCED", v)
		assert.False(t, IsRLSEnforced(), v)
	}
}

func TestWithTenantRLSTx_NotEnforcedRunsDirectly(t *testing.T) {
	t.Setenv("WEKNORA_DB_RLS_ENFORCED", "")
	db, mock := newMockPG(t)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT 1`)).WillReturnRows(sqlmock.NewRows([]string{"?column?"}).AddRow(1))
	err := WithTenantRLSTx(context.Background(), db, 0, func(tx *gorm.DB) error {
		var n int
		return tx.Raw("SELECT 1").Scan(&n).Error
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet(), "no BEGIN / set_config when enforcement is off")
}

func TestWithTenantRLSTx_EnforcedSetsTransactionLocalGUCs(t *testing.T) {
	t.Setenv("WEKNORA_DB_RLS_ENFORCED", "true")
	db, mock := newMockPG(t)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(rlsSetConfigSQL[:40])).
		WithArgs("42", "off").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*) FROM audit_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	mock.ExpectCommit()

	var n int
	err := WithTenantRLSTx(context.Background(), db, 42, func(tx *gorm.DB) error {
		return tx.Raw("SELECT count(*) FROM audit_logs").Scan(&n).Error
	})
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestWithTenantRLSTx_EnforcedBypassAndFailClosed(t *testing.T) {
	t.Setenv("WEKNORA_DB_RLS_ENFORCED", "true")

	db, mock := newMockPG(t)
	err := WithTenantRLSTx(context.Background(), db, 0, func(*gorm.DB) error { return nil })
	require.ErrorIs(t, err, ErrRLSTenantRequired)
	require.NoError(t, mock.ExpectationsWereMet(), "fail closed before touching the database")

	db2, mock2 := newMockPG(t)
	mock2.ExpectBegin()
	mock2.ExpectExec(regexp.QuoteMeta(rlsSetConfigSQL[:40])).
		WithArgs("0", "on").WillReturnResult(sqlmock.NewResult(0, 1))
	mock2.ExpectCommit()
	require.NoError(t, WithTenantRLSTx(WithBypassRLS(context.Background()), db2, 0, func(*gorm.DB) error { return nil }))
	require.NoError(t, mock2.ExpectationsWereMet())

	db3, mock3 := newMockPG(t)
	boom := errors.New("boom")
	mock3.ExpectBegin()
	mock3.ExpectExec(regexp.QuoteMeta(rlsSetConfigSQL[:40])).
		WithArgs("7", "off").WillReturnResult(sqlmock.NewResult(0, 1))
	mock3.ExpectRollback()
	require.ErrorIs(t, WithTenantRLSTx(context.Background(), db3, 7, func(*gorm.DB) error { return boom }), boom)
	require.NoError(t, mock3.ExpectationsWereMet())
}

func TestWithTenantRLSTx_SQLiteIsNoOp(t *testing.T) {
	t.Setenv("WEKNORA_DB_RLS_ENFORCED", "true")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	called := false
	require.NoError(t, WithTenantRLSTx(context.Background(), db, 0, func(tx *gorm.DB) error {
		called = true
		return nil
	}))
	assert.True(t, called)
	bypasses, role, err := CheckRLSRole(context.Background(), db)
	require.NoError(t, err)
	assert.False(t, bypasses)
	assert.Empty(t, role)

	require.Error(t, WithTenantRLSTx(context.Background(), nil, 1, func(*gorm.DB) error { return nil }))
	require.Error(t, WithTenantRLSTx(context.Background(), db, 1, nil))
	assert.False(t, RLSBypassed(context.Background()))
	assert.True(t, RLSBypassed(WithBypassRLS(nil))) //nolint:staticcheck // nil ctx is handled
}

func TestCheckRLSRole_Postgres(t *testing.T) {
	db, mock := newMockPG(t)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT rolname, rolsuper, rolbypassrls FROM pg_roles")).
		WillReturnRows(sqlmock.NewRows([]string{"rolname", "rolsuper", "rolbypassrls"}).AddRow("postgres", true, true))
	bypasses, role, err := CheckRLSRole(context.Background(), db)
	require.NoError(t, err)
	assert.True(t, bypasses)
	assert.Equal(t, "postgres", role)
}
