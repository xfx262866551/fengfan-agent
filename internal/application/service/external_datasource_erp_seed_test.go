package service

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fakeERPConnector struct {
	openFn func(ctx context.Context, ds *types.ExternalDataSource, password string) (*sql.DB, error)
}

func (f *fakeERPConnector) Open(ctx context.Context, ds *types.ExternalDataSource, password string) (*sql.DB, error) {
	return f.openFn(ctx, ds, password)
}

type fakeERPVerifier struct {
	res *ReadOnlyCheckResult
	err error
}

func (f *fakeERPVerifier) Verify(context.Context, *sql.DB, *types.ExternalDataSource) (*ReadOnlyCheckResult, error) {
	return f.res, f.err
}

type fakeERPScanner struct {
	schemaFn func(ds *types.ExternalDataSource) *types.ExternalDBSchema
}

func (f *fakeERPScanner) Scan(_ context.Context, _ *sql.DB, ds *types.ExternalDataSource) (*types.ExternalDBSchema, error) {
	return f.schemaFn(ds), nil
}

func fullERPDemoSchema(ds *types.ExternalDataSource) *types.ExternalDBSchema {
	colsByTable := map[string][]string{
		"erp_inventory": {
			"material_code", "material_name", "category", "warehouse_name",
			"on_hand_qty", "available_qty", "safety_stock_qty", "unit_cost_yuan", "updated_date",
		},
		"erp_sales_orders": {
			"bill_no", "order_date", "customer_name", "dept_name", "salesperson",
			"material_name", "order_amount_yuan", "received_amount_yuan", "delivery_due_date", "bill_status",
		},
		"erp_purchase_orders": {
			"bill_no", "order_date", "supplier_name", "material_name", "order_qty",
			"order_amount_yuan", "contract_discount_rate", "expected_arrival_date", "bill_status",
		},
		"erp_ar_ap_ledger": {
			"ledger_no", "ledger_type", "counterparty_name", "dept_name",
			"due_date", "total_amount_yuan", "unsettled_amount_yuan", "overdue_days", "doc_status",
		},
	}

	var tables []*types.ExternalDBTable
	var cols []*types.ExternalDBColumn
	for tbl, colNames := range colsByTable {
		tables = append(tables, &types.ExternalDBTable{
			ID:           "tbl-" + tbl,
			TenantID:     ds.TenantID,
			DataSourceID: ds.ID,
			Name:         tbl,
			SchemaName:   "erp_center",
			TableComment: demoERPTableBusinessNames[tbl],
		})
		for _, col := range colNames {
			cols = append(cols, &types.ExternalDBColumn{
				ID:           "col-" + tbl + "-" + col,
				TenantID:     ds.TenantID,
				DataSourceID: ds.ID,
				Table:        tbl,
				ColumnName:   col,
				DataType:     "varchar",
			})
		}
	}
	return &types.ExternalDBSchema{Tables: tables, Columns: cols}
}

func newERPSeedTestService(t *testing.T, rootTenantID uint64) (*externalDataSourceService, *gorm.DB) {
	t.Helper()
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("DB_DRIVER", "sqlite")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.ExternalDataSource{}, &types.ExternalDBTable{}, &types.ExternalDBColumn{},
	))

	var ts *fakeCompanyTenants
	if rootTenantID > 0 {
		ts = &fakeCompanyTenants{root: &types.Tenant{ID: rootTenantID}}
	}

	svc := &externalDataSourceService{
		repo:          repository.NewExternalDataSourceRepository(db),
		schemaRepo:    repository.NewExternalDBSchemaRepository(db),
		tenantService: ts,
		connector: &fakeERPConnector{
			openFn: func(context.Context, *types.ExternalDataSource, string) (*sql.DB, error) {
				mem, openErr := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
				if openErr != nil {
					return nil, openErr
				}
				return mem.DB()
			},
		},
		verifier: &fakeERPVerifier{
			res: &ReadOnlyCheckResult{ReadOnly: true, Evidence: []string{"mock readonly ok"}},
		},
		scanner: &fakeERPScanner{schemaFn: fullERPDemoSchema},
	}

	prevEnsurer := erpSchemaEnsurer
	erpSchemaEnsurer = func(context.Context, string) error { return nil }
	t.Cleanup(func() { erpSchemaEnsurer = prevEnsurer })

	return svc, db
}

func TestSeedERPDataCenter_SensitiveAndDictionaryMetadataCompleteness(t *testing.T) {
	// 1. A24 高敏列清单精确覆盖 unit_cost_yuan 与 contract_discount_rate
	require.True(t, demoERPSensitiveColumns["unit_cost_yuan"])
	require.True(t, demoERPSensitiveColumns["contract_discount_rate"])
	require.Len(t, demoERPSensitiveColumns, 2)

	// 2. 4 张表语义与全部 37 列语义映射完整无缺口
	require.Len(t, demoERPTableBusinessNames, 4)
	schema := fullERPDemoSchema(&types.ExternalDataSource{ID: "ds-1", TenantID: 1})
	require.Len(t, schema.Tables, 4)
	for _, col := range schema.Columns {
		biz := resolveERPColumnBusinessName(col.Table, col.ColumnName)
		assert.NotEmpty(t, biz, "column %s.%s must have Chinese business name", col.Table, col.ColumnName)
	}
	assert.Equal(t, "销售订单号", resolveERPColumnBusinessName("erp_sales_orders", "bill_no"))
	assert.Equal(t, "采购订单号", resolveERPColumnBusinessName("erp_purchase_orders", "bill_no"))

	// 3. scripts/seed-erp-datacenter.sql 与 Go bootstrap SQL 一致且无硬编码密码
	sqlPath := filepath.Join("..", "..", "..", "scripts", "seed-erp-datacenter.sql")
	raw, err := os.ReadFile(sqlPath)
	require.NoError(t, err)
	scriptText := string(raw)
	for _, mustContain := range []string{
		"CREATE SCHEMA IF NOT EXISTS erp_center",
		"erp_readonly",
		"NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT",
		"REVOKE ALL ON SCHEMA public FROM erp_readonly",
		"GRANT USAGE ON SCHEMA erp_center TO erp_readonly",
		"ALTER ROLE erp_readonly SET search_path TO erp_center",
		"erp_center.erp_inventory",
		"erp_center.erp_sales_orders",
		"erp_center.erp_purchase_orders",
		"erp_center.erp_ar_ap_ledger",
		"unit_cost_yuan",
		"contract_discount_rate",
		"GRANT SELECT ON ALL TABLES IN SCHEMA erp_center TO erp_readonly",
	} {
		assert.Contains(t, scriptText, mustContain)
	}
}

func TestSeedERPDataCenter_DeptAdminForbidden403(t *testing.T) {
	svc, _ := newERPSeedTestService(t, 1) // 公司根租户 ID=1
	t.Setenv("ERP_DEMO_READONLY_PASSWORD", testDSNPassword())

	// 部门租户 ID=22 发起装载 -> 必须返回 403 且不创建任何记录
	_, err := svc.SeedDemoERPDataCenter(context.Background(), 22)
	require.Error(t, err)

	var appErr *apperrors.AppError
	require.True(t, errors.As(err, &appErr), "expected AppError, got %T: %v", err, err)
	assert.Equal(t, 403, appErr.HTTPCode)

	rows, listErr := svc.List(context.Background(), 1)
	require.NoError(t, listErr)
	assert.Empty(t, rows)
}

func TestSeedERPDataCenter_MissingPasswordFailFastNoDirtyRow(t *testing.T) {
	svc, _ := newERPSeedTestService(t, 1)
	t.Setenv("ERP_DEMO_READONLY_PASSWORD", "")

	_, err := svc.SeedDemoERPDataCenter(context.Background(), 1)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrExternalDSInvalid)
	assert.Contains(t, err.Error(), "ERP_DEMO_READONLY_PASSWORD")

	// 写库前就 fail-fast：数据库里不得留下任何半成品数据源行
	rows, listErr := svc.List(context.Background(), 1)
	require.NoError(t, listErr)
	assert.Empty(t, rows, "must not persist dirty datasource row when password env is empty")
}

func TestSeedERPDataCenter_IdempotentSelfHealAndA24Enforcement(t *testing.T) {
	svc, _ := newERPSeedTestService(t, 1)
	pw := testDSNPassword()
	t.Setenv("ERP_DEMO_READONLY_PASSWORD", pw)
	t.Setenv("ERP_DEMO_DB_HOST", "")

	var ensuredPW string
	erpSchemaEnsurer = func(_ context.Context, gotPW string) error {
		ensuredPW = gotPW
		return nil
	}

	ctx := context.Background()
	ds, err := svc.SeedDemoERPDataCenter(ctx, 1)
	require.NoError(t, err)
	require.NotNil(t, ds)
	assert.Equal(t, pw, ensuredPW)
	assert.Equal(t, demoERPDataSourceName, ds.Name)
	assert.Equal(t, "127.0.0.1", ds.Host)
	assert.Equal(t, "erp_readonly", ds.Username)
	assert.True(t, ds.Enabled)
	require.NotNil(t, ds.LastTestOK)
	assert.True(t, *ds.LastTestOK)

	// 验证 4 张表全开
	tables, err := svc.ListTables(ctx, 1, ds.ID)
	require.NoError(t, err)
	require.Len(t, tables, 4)
	for _, tbl := range tables {
		assert.True(t, tbl.Enabled, "table %s must be enabled", tbl.Name)
	}

	// 验证 A24 敏感列精确屏蔽 + 静态检查拦截
	sensitive, err := svc.schemaRepo.SensitiveColumns(ctx, 1, ds.ID)
	require.NoError(t, err)
	assert.Equal(t, map[string]struct{}{
		"unit_cost_yuan":         {},
		"contract_discount_rate": {},
	}, sensitive)

	allow, err := svc.schemaRepo.EnabledTables(ctx, 1, ds.ID)
	require.NoError(t, err)
	checker := NewSQLChecker()
	_, err = checker.Check("SELECT material_name, unit_cost_yuan FROM erp_inventory", allow, sensitive, 200)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sensitive-column")

	_, err = checker.Check("SELECT bill_no, contract_discount_rate FROM erp_purchase_orders", allow, sensitive, 200)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sensitive-column")

	_, err = checker.Check("SELECT material_code, available_qty, safety_stock_qty FROM erp_inventory WHERE available_qty < safety_stock_qty", allow, sensitive, 200)
	require.NoError(t, err)

	// 幂等重跑：不产生重复数据源
	ds2, err := svc.SeedDemoERPDataCenter(ctx, 1)
	require.NoError(t, err)
	assert.Equal(t, ds.ID, ds2.ID)
	allDS, err := svc.List(ctx, 1)
	require.NoError(t, err)
	require.Len(t, allDS, 1)

	// 自愈：若数据源被意外停用或主机变量调整，重调可自动修复
	no := false
	ds2.Enabled = false
	ds2.LastTestOK = &no
	require.NoError(t, svc.repo.Update(ctx, ds2))
	t.Setenv("ERP_DEMO_DB_HOST", "postgres")

	healed, err := svc.SeedDemoERPDataCenter(ctx, 1)
	require.NoError(t, err)
	assert.Equal(t, ds.ID, healed.ID)
	assert.Equal(t, "postgres", healed.Host)
	assert.True(t, healed.Enabled)
	require.NotNil(t, healed.LastTestOK)
	assert.True(t, *healed.LastTestOK)

	// 验证敏感列标记未在自愈过程中丢失
	cols, err := svc.ListColumns(ctx, 1, healed.ID)
	require.NoError(t, err)
	sensitiveCount := 0
	for _, col := range cols {
		if col.Sensitive {
			sensitiveCount++
			assert.True(t, demoERPSensitiveColumns[strings.ToLower(col.ColumnName)])
		}
		assert.NotEmpty(t, col.BusinessName)
	}
	assert.Equal(t, 2, sensitiveCount)
}

// 任务137/#6：演练数据源装载受 ENABLE_DEMO_SEED 控制（GIN_MODE=release 默认禁用返回 403），
// 以及 user.go 在 GIN_MODE=release 下对缺失/弱 JWT_SECRET 直接拒绝。
func TestDemoSeedDisabledInReleaseUnlessExplicitlyEnabled(t *testing.T) {
	svc, _ := newERPSeedTestService(t, 1)
	t.Setenv("OA_DEMO_READONLY_PASSWORD", "oa_readonly_2026")
	t.Setenv("ERP_DEMO_READONLY_PASSWORD", "erp_readonly_2026")

	// 1. GIN_MODE=release 且未设 ENABLE_DEMO_SEED -> 默认禁用 (403)
	t.Setenv("GIN_MODE", "release")
	t.Setenv("ENABLE_DEMO_SEED", "")
	assert.False(t, IsDemoSeedEnabled())

	_, err := svc.SeedDemoOADataCenter(context.Background(), 1)
	require.Error(t, err)
	var appErr *apperrors.AppError
	require.True(t, errors.As(err, &appErr))
	assert.Equal(t, 403, appErr.HTTPCode)
	assert.Contains(t, appErr.Message, "ENABLE_DEMO_SEED=true")

	_, err = svc.SeedDemoERPDataCenter(context.Background(), 1)
	require.Error(t, err)
	require.True(t, errors.As(err, &appErr))
	assert.Equal(t, 403, appErr.HTTPCode)

	// 2. 显式设置 ENABLE_DEMO_SEED=false（即便在 debug 模式）-> 禁用 (403)
	t.Setenv("GIN_MODE", "debug")
	t.Setenv("ENABLE_DEMO_SEED", "false")
	assert.False(t, IsDemoSeedEnabled())
	_, err = svc.SeedDemoERPDataCenter(context.Background(), 1)
	require.Error(t, err)

	// 3. 显式设置 ENABLE_DEMO_SEED=true（即便在 release 模式）-> 允许
	t.Setenv("GIN_MODE", "release")
	t.Setenv("ENABLE_DEMO_SEED", "true")
	assert.True(t, IsDemoSeedEnabled())
	ds, err := svc.SeedDemoERPDataCenter(context.Background(), 1)
	require.NoError(t, err)
	require.NotNil(t, ds)
}

func TestUserServiceJWTSecretRejectedInReleaseMode(t *testing.T) {
	t.Setenv("GIN_MODE", "release")
	t.Setenv("JWT_SECRET", "changeme")

	_, err := resolveJwtSecretFromEnv()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "JWT_SECRET")

	uSvc := &userService{}
	_, _, err = uSvc.generateTokensForTenant(context.Background(), &types.User{ID: "u1", Email: "a@b.c"}, 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "JWT_SECRET")
}

func TestValidateProductionSecretsRejectsMinIODefaultsInReleaseMode(t *testing.T) {
	validJWT := "prod-strong-jwt-secret-key-2026-fengfan"
	validAES := "0123456789abcdef0123456789abcdef"

	// ValidateProductionSecrets also enforces the datastore-password gate, which
	// runs BEFORE the MinIO checks. Without these it returns "DB_PASSWORD must be
	// set ..." and every assertion below fails on the wrong error (T-2). Values
	// are placeholders, not real credentials.
	t.Setenv("DB_PASSWORD", "placeholder-db-password-for-test")
	t.Setenv("REDIS_PASSWORD", "placeholder-redis-password-for-test")

	t.Setenv("STORAGE_TYPE", "minio")
	t.Setenv("MINIO_ACCESS_KEY_ID", "minioadmin")
	t.Setenv("MINIO_SECRET_ACCESS_KEY", "minioadmin")
	err := ValidateProductionSecrets("release", validJWT, validAES)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "MINIO_ACCESS_KEY_ID")

	t.Setenv("MINIO_ACCESS_KEY_ID", "ff-prod-ak")
	t.Setenv("MINIO_SECRET_ACCESS_KEY", "MinIOAdmin")
	err = ValidateProductionSecrets("release", validJWT, validAES)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "MINIO_SECRET_ACCESS_KEY")

	t.Setenv("MINIO_SECRET_ACCESS_KEY", "ff-prod-sk-strong")
	require.NoError(t, ValidateProductionSecrets("release", validJWT, validAES))

	// 非 minio 存储后端或非 release 模式不拦截
	t.Setenv("STORAGE_TYPE", "local")
	t.Setenv("MINIO_ACCESS_KEY_ID", "minioadmin")
	t.Setenv("MINIO_SECRET_ACCESS_KEY", "minioadmin")
	require.NoError(t, ValidateProductionSecrets("release", validJWT, validAES))
	t.Setenv("STORAGE_TYPE", "minio")
	require.NoError(t, ValidateProductionSecrets("debug", "", ""))
}
