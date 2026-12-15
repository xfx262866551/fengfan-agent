package service

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// fakeCompanyTenants 提供公司根租户解析（任务114/A25）。root 为 nil 时
// 模拟"尚无根租户"的单租户部署。
type fakeCompanyTenants struct {
	interfaces.TenantService
	root *types.Tenant
}

func (f *fakeCompanyTenants) GetCompanyRootTenant(
	context.Context,
) (*types.Tenant, error) {
	return f.root, nil
}

// fakeExecutor 返回预设结果集（不真连数据库）。
type fakeExecutor struct {
	res *ExternalQueryResult
}

func (f *fakeExecutor) Execute(
	context.Context, *sql.DB, string, int, time.Duration,
) (*ExternalQueryResult, error) {
	if f.res != nil {
		return f.res, nil
	}
	return &ExternalQueryResult{Columns: []string{"id"}, Rows: [][]any{{int64(1)}}}, nil
}

// fakeGenerator 记录收到的 schema 文本，并返回预设 SQL。
type fakeGenerator struct {
	gotSchema string
	gotQ      string
	sql       string
	err       error
}

func (f *fakeGenerator) GenerateSQL(
	ctx context.Context, question, schemaText string,
) (string, error) {
	f.gotQ, f.gotSchema = question, schemaText
	return f.sql, f.err
}

func newQueryService(t *testing.T) (*ExternalDBQueryService, *fakeGenerator, *gorm.DB) {
	t.Helper()
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.ExternalDataSource{}, &types.ExternalDBTable{}, &types.ExternalDBColumn{}))
	gen := &fakeGenerator{}
	svc := NewExternalDBQueryService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db),
		gen, nil, nil, // tenantService=nil：保持既有单租户行为
	)
	return svc, gen, db
}

// seedDatasource 建一个已启用数据源 + 若干表/列。
func seedDatasource(
	t *testing.T, svc *ExternalDBQueryService, db *gorm.DB,
	tables []struct {
		Name    string
		Enabled bool
	},
	columns []*types.ExternalDBColumn,
) *types.ExternalDataSource {
	t.Helper()
	ctx := context.Background()
	dsSvc := NewExternalDataSourceService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db), nil, nil)
	ds, err := dsSvc.Create(ctx, 100, CreateExternalDataSourceInput{
		Name: "OA", Driver: "postgres", Host: "127.0.0.1", Port: 5432,
		Database: "oa", Username: "reader", Password: testDSNPassword(),
	})
	require.NoError(t, err)
	// 直接标记启用（绕过连接测试：本文件测 runner 逻辑，不测连接）
	yes := true
	ds.Enabled = true
	ds.LastTestOK = &yes
	require.NoError(t, svc.dataSources.Update(ctx, ds))

	schemaRepo := repository.NewExternalDBSchemaRepository(db)
	for _, tb := range tables {
		require.NoError(t, db.Create(&types.ExternalDBTable{
			ID: "t-" + tb.Name, TenantID: 100, DataSourceID: ds.ID,
			Name: tb.Name, Enabled: tb.Enabled,
		}).Error)
	}
	for _, c := range columns {
		c.TenantID = 100
		c.DataSourceID = ds.ID
		// 主键必须显式生成：GORM 对空字符串主键会插入 id=''，
		// 第二行就撞 UNIQUE（此坑在 llm_usage / no_answer_records 都踩过）。
		if c.ID == "" {
			c.ID = "c-" + c.Table + "-" + c.ColumnName
		}
		require.NoError(t, db.Create(c).Error)
	}
	_ = schemaRepo
	return ds
}

// 任务40/A25：schema 进 prompt 前必须过滤 —— 只给启用表与非敏感列。
// 敏感列名本身也不该出现在上下文里（模型可能复述给用户）。
func TestBuildSchemaPromptFiltersSensitiveAndDisabled(t *testing.T) {
	svc, gen, db := newQueryService(t)
	ds := seedDatasource(t, svc, db,
		[]struct {
			Name    string
			Enabled bool
		}{
			{"approvals", true},   // 启用
			{"users", true},       // 启用
			{"audit_logs", false}, // 未启用：不该出现
		},
		[]*types.ExternalDBColumn{
			{Table: "approvals", ColumnName: "id", DataType: "int"},
			{Table: "approvals", ColumnName: "st_aprv", DataType: "varchar",
				BusinessName: "审批状态"},
			{Table: "approvals", ColumnName: "salary", Sensitive: true},
			{Table: "users", ColumnName: "name"},
			{Table: "audit_logs", ColumnName: "event"},
		})

	allow, err := svc.schemaRepo.EnabledTables(context.Background(), 100, ds.ID)
	require.NoError(t, err)
	sensitive, err := svc.schemaRepo.SensitiveColumns(context.Background(), 100, ds.ID)
	require.NoError(t, err)
	require.Len(t, allow, 2)
	require.Len(t, sensitive, 1)

	prompt, err := svc.buildSchemaPrompt(context.Background(), 100, ds.ID, allow, sensitive)
	require.NoError(t, err)

	// 启用表与非敏感列出现
	assert.Contains(t, prompt, "approvals")
	assert.Contains(t, prompt, "st_aprv")
	assert.Contains(t, prompt, "审批状态", "业务名必须进 prompt")
	assert.Contains(t, prompt, "users")

	// 敏感列与未启用表都不出现
	assert.NotContains(t, prompt, "salary", "敏感列名不得进 prompt")
	assert.NotContains(t, prompt, "audit_logs", "未启用的表不得进 prompt")
	assert.NotContains(t, prompt, "event")

	_ = gen
}

// 没有任何表启用时，runner 应直接报"未就绪"，不去调模型浪费一次请求。
func TestRunQueryRefusesWhenNoTablesEnabled(t *testing.T) {
	svc, gen, db := newQueryService(t)
	seedDatasource(t, svc, db,
		[]struct {
			Name    string
			Enabled bool
		}{{"approvals", false}}, nil)

	_, err := svc.RunQuery(context.Background(), 100, "u-1", "", "查报销")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrExternalDBNotReady)
	assert.Empty(t, gen.gotQ, "不应调用模型")
}

// 多数据源启用且未指定 → 要求显式指定，并提示各源 ID 与启用表，且支持按名称解析。
func TestRunQueryRequiresExplicitDatasourceWhenAmbiguous(t *testing.T) {
	svc, _, db := newQueryService(t)
	ds1 := seedDatasource(t, svc, db,
		[]struct {
			Name    string
			Enabled bool
		}{{"oa_approvals", true}}, nil)
	// 第二个数据源
	ctx := context.Background()
	dsSvc := NewExternalDataSourceService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db), nil, nil)
	ds2, err := dsSvc.Create(ctx, 100, CreateExternalDataSourceInput{
		Name: "ERP", Driver: "postgres", Host: "127.0.0.1", Port: 5432,
		Database: "erp", Username: "r2", Password: testDSNPassword(),
	})
	require.NoError(t, err)
	yes := true
	ds2.Enabled = true
	ds2.LastTestOK = &yes
	require.NoError(t, svc.dataSources.Update(ctx, ds2))
	require.NoError(t, db.Create(&types.ExternalDBTable{
		ID: "t-erp_inventory", TenantID: 100, DataSourceID: ds2.ID,
		Name: "erp_inventory", Enabled: true,
	}).Error)

	_, err = svc.RunQuery(ctx, 100, "u", "", "q")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "multiple datasources")
	assert.Contains(t, err.Error(), ds1.ID)
	assert.Contains(t, err.Error(), ds2.ID)
	assert.Contains(t, err.Error(), "oa_approvals")
	assert.Contains(t, err.Error(), "erp_inventory")

	// 支持按名称（大小写不敏感）精确解析数据源
	resolved, err := svc.resolveDataSource(ctx, 100, "erp")
	require.NoError(t, err)
	assert.Equal(t, ds2.ID, resolved.ID)
}

// 模型回答 NOT_ANSWERABLE → 明确告知问不出来，不去执行。
func TestRunQueryHandleNotAnswerable(t *testing.T) {
	svc, gen, db := newQueryService(t)
	seedDatasource(t, svc, db,
		[]struct {
			Name    string
			Enabled bool
		}{{"approvals", true}},
		[]*types.ExternalDBColumn{{Table: "approvals", ColumnName: "id"}})
	gen.sql = "NOT_ANSWERABLE"

	_, err := svc.RunQuery(context.Background(), 100, "u", "", "库外的问题")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot be answered")
}

func TestRunQueryRejectsInvalidNL2SQLResponsesBeforeExecution(t *testing.T) {
	for _, output := range []string{"NOT_ANSWERABLE\nSELECT 1", "查询不到数据", "", "SELECT 1 -- comment"} {
		t.Run(output, func(t *testing.T) {
			svc, gen, db := newQueryService(t)
			seedDatasource(t, svc, db, []struct {
				Name    string
				Enabled bool
			}{{"approvals", true}}, []*types.ExternalDBColumn{{Table: "approvals", ColumnName: "id"}})
			gen.sql = output
			_, err := svc.RunQuery(context.Background(), 100, "u", "", "q")
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "cannot be answered")
		})
	}
}

func TestExternalCellStringPreservesDriverValues(t *testing.T) {
	assert.Equal(t, "3", externalCellString(int64(3)))
	assert.Equal(t, "3", externalCellString([]byte("3")))
	assert.Equal(t, "3.125", externalCellString(float64(3.125)))
	assert.Equal(t, "", externalCellString(nil))
	assert.Equal(t, "9007199254740993", externalCellString(int64(9007199254740993)))
}

func TestSafeSQLSummaryMasksLiteralValues(t *testing.T) {
	summary := safeSQLSummary("SELECT COUNT(*) FROM claims WHERE department = 'Finance' AND month = 202612")
	assert.Equal(t, "SELECT COUNT(*) FROM claims WHERE department = ? AND month = ?", summary)
	assert.NotContains(t, summary, "Finance")
	assert.NotContains(t, summary, "202612")
}

// 模型生成的 SQL 被静态检查拒绝时，错误要带具体规则。
func TestRunQuerySurfacesSQLRejection(t *testing.T) {
	svc, gen, db := newQueryService(t)
	seedDatasource(t, svc, db,
		[]struct {
			Name    string
			Enabled bool
		}{{"approvals", true}},
		[]*types.ExternalDBColumn{
			{Table: "approvals", ColumnName: "id"},
			{Table: "approvals", ColumnName: "salary", Sensitive: true},
		})
	gen.sql = "SELECT salary FROM approvals"

	_, err := svc.RunQuery(context.Background(), 100, "u", "", "查薪资")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sensitive-column")
}

// sqlDigest 不暴露完整 SQL（含字面量时尤其重要）。
func TestSQLDigestHidesLiterals(t *testing.T) {
	d := sqlDigest("SELECT * FROM users WHERE id_card = '110101199001011234'")
	assert.NotContains(t, d, "110101")
	assert.True(t, len(d) < 40, "摘要应短")
	assert.Equal(t, d, sqlDigest("SELECT * FROM users WHERE id_card = '110101199001011234'"),
		"同输入同输出")
}

// 去代码块围栏：模型常把 SQL 包在 ```sql ... ``` 里。
func TestStripSQLFences(t *testing.T) {
	cases := map[string]string{
		"```sql\nSELECT 1\n```": "SELECT 1",
		"```\nSELECT 2\n```":    "SELECT 2",
		"SELECT 3":              "SELECT 3",
		"  SELECT 4  ":          "SELECT 4",
	}
	for in, want := range cases {
		assert.Equal(t, want, stripSQLFences(in), "input=%q", in)
	}
}

// 任务114/A25：数据源挂在公司根租户（100）名下，研发部（200）员工的
// RunQuery 按公司 scope 命中该数据源与白名单；审计仍记调用者真实租户。
func TestRunQueryResolvesCompanyScopeFromDept(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.ExternalDataSource{}, &types.ExternalDBTable{}, &types.ExternalDBColumn{}))
	gen := &fakeGenerator{sql: "SELECT id FROM approvals"}
	svc := NewExternalDBQueryService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db),
		gen, nil,
		&fakeCompanyTenants{root: &types.Tenant{ID: 100}},
	)
	// 数据源与白名单都建在根租户 100 名下
	svc.executor = &fakeExecutor{}
	dsSvc := NewExternalDataSourceService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db), nil,
		&fakeCompanyTenants{root: &types.Tenant{ID: 100}})
	ctx := context.Background()
	ds, err := dsSvc.Create(ctx, 100, CreateExternalDataSourceInput{
		Name: "OA", Driver: "postgres", Host: "127.0.0.1", Port: 5432,
		Database: "oa", Username: "reader", Password: testDSNPassword(),
	})
	require.NoError(t, err)
	// 直接标记启用（绕过连接测试：本文件测 runner 逻辑，不测连接）
	ds.Enabled = true
	require.NoError(t, db.Save(ds).Error)
	require.NoError(t, db.Create(&types.ExternalDBTable{
		TenantID: 100, DataSourceID: ds.ID, Name: "approvals", Enabled: true,
	}).Error)
	require.NoError(t, db.Create(&types.ExternalDBColumn{
		ID: "c-approvals-id", TenantID: 100, DataSourceID: ds.ID,
		Table: "approvals", ColumnName: "id", DataType: "int",
	}).Error)

	// 研发部（租户 200）调用：query 路径按公司 scope 解析数据源与白名单。
	// （RunQuery 全链路需要真实数据库连接，这里直接测 run 的两个私有接线点——
	// scope 解析与 resolveDataSource，网络层由任务111 的真库探针覆盖。）
	scope := svc.scopeTenantForQuery(ctx, 200)
	require.Equal(t, uint64(100), scope, "部门调用必须解析到公司根租户")

	// 不指定数据源 ID：按 scope 从根租户名下列出
	ds2, err := svc.resolveDataSource(ctx, scope, "")
	require.NoError(t, err, "部门员工必须能按公司 scope 解析到数据源")
	assert.Equal(t, ds.ID, ds2.ID)

	// 指定数据源 ID（跨租户引用根租户数据源）同样命中
	ds3, err := svc.resolveDataSource(ctx, scope, ds.ID)
	require.NoError(t, err)
	assert.Equal(t, ds.ID, ds3.ID)

	// 负对照：不做 scope 解析，部门租户直接查不到（这就是任务114 修的 bug 形态）
	_, err = svc.resolveDataSource(ctx, 200, ds.ID)
	require.Error(t, err, "无 scope 解析时部门租户查不到根租户数据源")
}

// 任务114/A25：部门子租户的写路径一律 403（Create/Update/Delete/
// SetTableEnabled），数据源只能由公司根租户配置。
func TestExternalDSDeptAdminWriteForbidden(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.ExternalDataSource{}, &types.ExternalDBTable{}, &types.ExternalDBColumn{}))
	root := &types.Tenant{ID: 100}
	dsSvc := NewExternalDataSourceService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db), nil,
		&fakeCompanyTenants{root: root})
	ctx := context.Background()

	in := CreateExternalDataSourceInput{
		Name: "OA", Driver: "postgres", Host: "127.0.0.1", Port: 5432,
		Database: "oa", Username: "reader", Password: testDSNPassword(),
	}
	_, err = dsSvc.Create(ctx, 200, in) // 200 = 部门子租户的 admin
	require.Error(t, err, "部门 admin 不得创建外部数据源")
	assert.Contains(t, err.Error(), "仅公司管理员")

	// 根租户正常创建
	ds, err := dsSvc.Create(ctx, 100, in)
	require.NoError(t, err)

	// 部门 admin 改/删/配白名单 → 全部 403
	_, err = dsSvc.Update(ctx, 200, ds.ID, in)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "仅公司管理员")
	err = dsSvc.Delete(ctx, 200, ds.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "仅公司管理员")
	err = dsSvc.SetTableEnabled(ctx, 200, ds.ID, "approvals", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "仅公司管理员")

	// 系统管理员即便在子租户上下文也可以写（与 modelService 同口径）
	sysAdminCtx := context.WithValue(ctx, types.SystemAdminContextKey, true)
	_, err = dsSvc.Create(sysAdminCtx, 200, in)
	require.NoError(t, err, "系统管理员跨租户写放行")
}
