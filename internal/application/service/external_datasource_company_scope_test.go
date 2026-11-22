package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 任务147 真机走查修复：外部数据源是公司级资产（任务114/A25），List 已按公司
// scope 解析，但 ListTables / ListColumns 原先直接用调用者租户查数据源，
// 导致部门管理员打开白名单页报 "datasource not found"（真机 404 实测抓到）。
//
// 本组用例钉住「读路径与 List 同口径」这一不变量。
func TestListTablesAndColumnsResolveCompanyScopeFromDept(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	if err != nil {
		t.Skipf("sqlite unavailable: %v", err)
	}
	require.NoError(t, db.AutoMigrate(
		&types.ExternalDataSource{}, &types.ExternalDBTable{}, &types.ExternalDBColumn{}))

	rootTenant := &types.Tenant{ID: 100}
	svc := NewExternalDataSourceService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db), nil,
		&fakeCompanyTenants{root: rootTenant},
	)
	ctx := context.Background()

	// 数据源与白名单都建在公司根租户 100 名下。
	ds, err := svc.Create(ctx, 100, CreateExternalDataSourceInput{
		Name: "OA", Driver: "postgres", Host: "127.0.0.1", Port: 5432,
		Database: "oa", Username: "reader", Password: testDSNPassword(),
	})
	require.NoError(t, err)
	require.NoError(t, db.Create(&types.ExternalDBTable{
		TenantID: 100, DataSourceID: ds.ID, Name: "approvals", Enabled: true,
	}).Error)
	require.NoError(t, db.Create(&types.ExternalDBColumn{
		TenantID: 100, DataSourceID: ds.ID, Table: "approvals", ColumnName: "id", DataType: "int",
	}).Error)

	// 部门（租户 200）调用：与 List 一致，白名单读路径也要落到公司根租户。
	rows, err := svc.ListTables(ctx, 200, ds.ID)
	require.NoError(t, err, "department callers must resolve the company-scoped datasource")
	require.Len(t, rows, 1)
	require.Equal(t, "approvals", rows[0].Name)

	cols, err := svc.ListColumns(ctx, 200, ds.ID)
	require.NoError(t, err)
	require.Len(t, cols, 1)
	require.Equal(t, "id", cols[0].ColumnName)

	// 负对照：不存在的 ID 仍要报 not found，收口不能把 404 变成静默空列表。
	_, err = svc.ListTables(ctx, 200, "no-such-datasource")
	require.ErrorIs(t, err, ErrExternalDSNotFound)
	_, err = svc.ListColumns(ctx, 200, "no-such-datasource")
	require.ErrorIs(t, err, ErrExternalDSNotFound)
}

var _ = sqlite3.SQLiteDriver{}
