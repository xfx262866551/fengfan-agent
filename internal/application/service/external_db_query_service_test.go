package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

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
		gen, nil,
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
		repository.NewExternalDBSchemaRepository(db), nil)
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

// 多数据源启用且未指定 → 要求显式指定，避免问错库。
func TestRunQueryRequiresExplicitDatasourceWhenAmbiguous(t *testing.T) {
	svc, _, db := newQueryService(t)
	seedDatasource(t, svc, db,
		[]struct {
			Name    string
			Enabled bool
		}{{"a", true}}, nil)
	// 第二个数据源
	ctx := context.Background()
	dsSvc := NewExternalDataSourceService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db), nil)
	ds2, err := dsSvc.Create(ctx, 100, CreateExternalDataSourceInput{
		Name: "OA2", Driver: "postgres", Host: "127.0.0.1", Port: 5432,
		Database: "oa2", Username: "r2", Password: testDSNPassword(),
	})
	require.NoError(t, err)
	yes := true
	ds2.Enabled = true
	ds2.LastTestOK = &yes
	require.NoError(t, svc.dataSources.Update(ctx, ds2))

	_, err = svc.RunQuery(ctx, 100, "u", "", "q")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "multiple datasources")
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
