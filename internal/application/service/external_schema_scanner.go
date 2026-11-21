package service

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// 外部库 Schema 探测（阶段3 任务36/A24）。
//
// 只读：全部是 information_schema / 系统目录查询，不碰业务数据。
//
// 为什么注释值得特意去读：客户 OA 的列名基本是缩写（st_aprv、apv_dt、
// emp_no），没有注释时 NL2SQL 几乎必然猜错列。注释是免费且高价值的
// 语义来源，PG 需要额外 join pg_description（information_schema 里没有）。

// ExternalDBSchemaScanner 读取一个外部库的表结构。
type ExternalDBSchemaScanner interface {
	Scan(ctx context.Context, db *sql.DB, ds *types.ExternalDataSource) (*types.ExternalDBSchema, error)
}

// NewExternalDBSchemaScanner constructs the scanner.
func NewExternalDBSchemaScanner() ExternalDBSchemaScanner {
	return &externalDBSchemaScanner{}
}

type externalDBSchemaScanner struct{}

// maxTablesPerScan 单次探测的表数上限：防止误连到一个有几千张表的大库时
// 把内存与后续 prompt 都撑爆。
const maxTablesPerScan = 500

func (s *externalDBSchemaScanner) Scan(
	ctx context.Context, db *sql.DB, ds *types.ExternalDataSource,
) (*types.ExternalDBSchema, error) {
	if db == nil {
		return nil, fmt.Errorf("external schema: nil connection")
	}
	switch ds.Driver {
	case types.ExternalDBMySQL:
		return scanMySQLSchema(ctx, db, ds)
	case types.ExternalDBPostgres:
		return scanPostgresSchema(ctx, db, ds)
	default:
		return nil, fmt.Errorf("external schema: driver %q not supported", ds.Driver)
	}
}

// newSchemaRow 造一行探测结果。默认 enabled=false（不可问）。
func newSchemaRow(ds *types.ExternalDataSource, table, schema string) *types.ExternalDBTable {
	return &types.ExternalDBTable{
		ID: uuid.NewString(), TenantID: ds.TenantID, DataSourceID: ds.ID,
		Name: table, SchemaName: schema,
		Enabled: false, // 默认不可问：必须管理员显式启用
	}
}

func newColumnRow(
	ds *types.ExternalDataSource, table, column, dataType, comment string,
) *types.ExternalDBColumn {
	return &types.ExternalDBColumn{
		ID: uuid.NewString(), TenantID: ds.TenantID, DataSourceID: ds.ID,
		Table: table, ColumnName: column,
		DataType: dataType, ColumnComment: comment,
		Sensitive: false, // 默认非敏感；管理员按业务判断标记
	}
}

// scanPostgresSchema 读「连接角色当前 schema」（current_schema()）的表与列。
// 任务124：演练只读角色 search_path=oa_center → 只扫 4 张 OA 表；
// 默认 postgres 用户 current_schema()=public → 行为与历史一致。
func scanPostgresSchema(
	ctx context.Context, db *sql.DB, ds *types.ExternalDataSource,
) (*types.ExternalDBSchema, error) {
	// 表 + 注释 + 行数估算
	const tableQ = `
		SELECT n.nspname,
		       c.relname,
		       COALESCE(obj_description(c.oid, 'pg_class'), ''),
		       COALESCE(c.reltuples::bigint, 0)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind = 'r'
		  AND n.nspname = current_schema()
		ORDER BY n.nspname, c.relname
		LIMIT $1`

	rows, err := db.QueryContext(ctx, tableQ, maxTablesPerScan)
	if err != nil {
		return nil, fmt.Errorf("external schema (postgres tables): %w", err)
	}
	out := &types.ExternalDBSchema{}
	// 记录表名 → 行估算的映射，稍后赋给表记录
	reltuples := map[string]int64{}
	for rows.Next() {
		var schema, table, comment string
		var estimate int64
		if err := rows.Scan(&schema, &table, &comment, &estimate); err != nil {
			rows.Close()
			return nil, err
		}
		t := newSchemaRow(ds, table, schema)
		t.TableComment = comment
		t.RowEstimate = estimate
		if estimate < 0 {
			t.RowEstimate = 0 // 未 ANALYZE 时 reltuples 是 -1
		}
		out.Tables = append(out.Tables, t)
		reltuples[schema+"."+table] = estimate
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 列 + 注释（PG 的列注释在 pg_description）
	const colQ = `
		SELECT n.nspname,
		       c.relname,
		       a.attname,
		       COALESCE(format_type(a.atttypid, a.atttypmod), ''),
		       COALESCE(col_description(c.oid, a.attnum), '')
		FROM pg_attribute a
		JOIN pg_class c ON c.oid = a.attrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind = 'r'
		  AND n.nspname = current_schema()
		  AND a.attnum > 0
		  AND NOT a.attisdropped
		ORDER BY n.nspname, c.relname, a.attnum`

	colRows, err := db.QueryContext(ctx, colQ)
	if err != nil {
		return nil, fmt.Errorf("external schema (postgres columns): %w", err)
	}
	defer colRows.Close()
	for colRows.Next() {
		var schema, table, col, dataType, comment string
		if err := colRows.Scan(&schema, &table, &col, &dataType, &comment); err != nil {
			return nil, err
		}
		out.Columns = append(out.Columns,
			newColumnRow(ds, table, col, normalizeDataType(dataType), comment))
	}
	if err := colRows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// scanMySQLSchema 读当前库的表与列（含 COLUMN_COMMENT）。
func scanMySQLSchema(
	ctx context.Context, db *sql.DB, ds *types.ExternalDataSource,
) (*types.ExternalDBSchema, error) {
	const tableQ = `
		SELECT TABLE_SCHEMA, TABLE_NAME, COALESCE(TABLE_COMMENT, ''), COALESCE(TABLE_ROWS, 0)
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = DATABASE()
		  AND TABLE_TYPE = 'BASE TABLE'
		ORDER BY TABLE_NAME
		LIMIT ?`

	rows, err := db.QueryContext(ctx, tableQ, maxTablesPerScan)
	if err != nil {
		return nil, fmt.Errorf("external schema (mysql tables): %w", err)
	}
	out := &types.ExternalDBSchema{}
	for rows.Next() {
		var schema, table, comment string
		var estimate int64
		if err := rows.Scan(&schema, &table, &comment, &estimate); err != nil {
			rows.Close()
			return nil, err
		}
		t := newSchemaRow(ds, table, "")
		t.TableComment = comment
		t.RowEstimate = estimate
		out.Tables = append(out.Tables, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	const colQ = `
		SELECT TABLE_NAME, COLUMN_NAME, COALESCE(DATA_TYPE, ''), COALESCE(COLUMN_COMMENT, '')
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE()
		ORDER BY TABLE_NAME, ORDINAL_POSITION`

	colRows, err := db.QueryContext(ctx, colQ)
	if err != nil {
		return nil, fmt.Errorf("external schema (mysql columns): %w", err)
	}
	defer colRows.Close()
	for colRows.Next() {
		var table, col, dataType, comment string
		if err := colRows.Scan(&table, &col, &dataType, &comment); err != nil {
			return nil, err
		}
		out.Columns = append(out.Columns,
			newColumnRow(ds, table, col, normalizeDataType(dataType), comment))
	}
	if err := colRows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// normalizeDataType 把各种类型写法归一（去长度/精度、小写），
// 让 prompt 里的类型信息更简洁：varchar(255) → varchar。
func normalizeDataType(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if i := strings.IndexByte(s, '('); i > 0 {
		s = s[:i]
	}
	// PG 的 user-defined 类型写作 "character varying(64)" 之类，
	// format_type 已给出可读形式；这里只做长度剥离。
	return strings.TrimSpace(s)
}
