package service

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务36/A24：Schema 探测必须真的读到表与列，且默认全部不可问。
// 需要真实 PG：WEKNORA_TEST_PG_DSN。
func TestSchemaScannerPostgres(t *testing.T) {
	db := testPGDB(t)
	ds := &types.ExternalDataSource{
		ID: "ds-1", TenantID: 100,
		Driver: types.ExternalDBPostgres, Host: "127.0.0.1", Port: 5432,
		Database: "WeKnora", Username: "oa_reader",
	}

	schema, err := NewExternalDBSchemaScanner().Scan(context.Background(), db, ds)
	require.NoError(t, err)
	require.NotEmpty(t, schema.Tables, "应探测到表")
	require.NotEmpty(t, schema.Columns, "应探测到列")

	// 安全默认：探测到的表一律不可问
	for _, tb := range schema.Tables {
		assert.False(t, tb.Enabled, "探测到的表必须默认不可问: %s", tb.Name)
		assert.Equal(t, uint64(100), tb.TenantID)
		assert.Equal(t, "ds-1", tb.DataSourceID)
		assert.NotEmpty(t, tb.ID)
	}
	for _, col := range schema.Columns {
		assert.False(t, col.Sensitive, "列默认非敏感（由管理员标记）")
		assert.NotEmpty(t, col.ColumnName)
		assert.NotEmpty(t, col.Table)
	}

	// 至少应看到 knowledge_bases（本实例自己的表）
	var found bool
	for _, tb := range schema.Tables {
		if tb.Name == "knowledge_bases" {
			found = true
			assert.NotEmpty(t, tb.SchemaName, "PG 表应带 schema 名")
		}
	}
	assert.True(t, found, "应探测到 knowledge_bases")

	// 列应能与表对上
	var hasID bool
	for _, col := range schema.Columns {
		if col.Table == "knowledge_bases" && col.ColumnName == "id" {
			hasID = true
			assert.NotEmpty(t, col.DataType)
		}
	}
	assert.True(t, hasID, "knowledge_bases.id 应被探测到")
}

// 探测不支持的驱动时明确报错，而不是返回空结果让调用方以为"这库没表"。
func TestSchemaScannerUnsupportedDriver(t *testing.T) {
	ds := &types.ExternalDataSource{Driver: "oracle"}
	_, err := NewExternalDBSchemaScanner().Scan(context.Background(), &sql.DB{}, ds)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not supported")
}

// 任务139/A24：SQL Server Schema 扫描（INFORMATION_SCHEMA + sys.extended_properties 注释）必须默认 enabled=false、sensitive=false。
func TestSchemaScannerSQLServer(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	mock.ExpectQuery("FROM INFORMATION_SCHEMA.TABLES").
		WillReturnRows(sqlmock.NewRows([]string{"TABLE_SCHEMA", "TABLE_NAME", "table_comment", "row_estimate"}).
			AddRow("dbo", "T_SAL_ORDER", "金蝶销售订单主表", 1280).
			AddRow("dbo", "T_STK_INVENTORY", "即时库存表", 450))

	mock.ExpectQuery("FROM INFORMATION_SCHEMA.COLUMNS").
		WillReturnRows(sqlmock.NewRows([]string{"TABLE_SCHEMA", "TABLE_NAME", "COLUMN_NAME", "DATA_TYPE", "column_comment"}).
			AddRow("dbo", "T_SAL_ORDER", "FBillNo", "NVARCHAR(80)", "单据编号").
			AddRow("dbo", "T_SAL_ORDER", "FAllAmount", "DECIMAL(18,2)", "价税合计").
			AddRow("dbo", "T_STK_INVENTORY", "FBaseQty", "DECIMAL(18,4)", "库存基本数量"))

	ds := &types.ExternalDataSource{
		ID: "ds-mssql-1", TenantID: 1,
		Driver: types.ExternalDBSQLServer, Host: "k3-db.example.com", Port: 1433,
		Database: "AIS2026", Username: "k3_reader",
	}

	schema, err := NewExternalDBSchemaScanner().Scan(context.Background(), db, ds)
	require.NoError(t, err)
	require.Len(t, schema.Tables, 2)
	require.Len(t, schema.Columns, 3)

	assert.Equal(t, "T_SAL_ORDER", schema.Tables[0].Name)
	assert.Equal(t, "dbo", schema.Tables[0].SchemaName)
	assert.Equal(t, "金蝶销售订单主表", schema.Tables[0].TableComment)
	assert.Equal(t, int64(1280), schema.Tables[0].RowEstimate)
	assert.False(t, schema.Tables[0].Enabled, "扫描出的表默认必须不可问")

	assert.Equal(t, "FBillNo", schema.Columns[0].ColumnName)
	assert.Equal(t, "nvarchar", schema.Columns[0].DataType)
	assert.Equal(t, "单据编号", schema.Columns[0].ColumnComment)
	assert.False(t, schema.Columns[0].Sensitive)
	require.NoError(t, mock.ExpectationsWereMet())
}

// nil 连接必须报错。
func TestSchemaScannerNilConnection(t *testing.T) {
	_, err := NewExternalDBSchemaScanner().Scan(context.Background(), nil, nil)
	require.Error(t, err)
}

// 类型归一：去掉长度/精度、小写。
func TestNormalizeDataType(t *testing.T) {
	cases := map[string]string{
		"VARCHAR(255)":             "varchar",
		"character varying(64)":    "character varying",
		"INTEGER":                  "integer",
		"timestamp with time zone": "timestamp with time zone",
		"  TEXT  ":                 "text",
		"numeric(10,2)":            "numeric",
		"":                         "",
	}
	for in, want := range cases {
		assert.Equal(t, want, normalizeDataType(in), "input=%q", in)
	}
}
