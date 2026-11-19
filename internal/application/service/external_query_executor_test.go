package service

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务39/A26：执行器的限制必须是有效的，而不是"配置了但没生效"。
// 这些测试需要真实数据库，通过环境变量启用：
//
//	WEKNORA_TEST_PG_DSN="postgres://user:pass@127.0.0.1:5432/db?sslmode=disable"
//
// 未设置时跳过——避免把"没跑"伪装成"通过"。
func testPGDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("WEKNORA_TEST_PG_DSN"))
	if dsn == "" {
		t.Skip("WEKNORA_TEST_PG_DSN not set; skipping real-database executor test")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.Ping())
	return db
}

func TestQueryExecutorRejectsEmptyAndNil(t *testing.T) {
	e := NewExternalDBQueryExecutor()
	_, err := e.Execute(context.Background(), nil, "SELECT 1", 10, time.Second)
	require.Error(t, err)

	db := testPGDB(t)
	_, err = e.Execute(context.Background(), db, "   ", 10, time.Second)
	require.Error(t, err)
}

// 行数上限必须真的生效，且显式标记截断。
func TestQueryExecutorEnforcesMaxRows(t *testing.T) {
	db := testPGDB(t)
	e := NewExternalDBQueryExecutor()

	res, err := e.Execute(context.Background(), db,
		"SELECT generate_series(1, 100) AS n", 10, 5*time.Second)
	require.NoError(t, err)
	assert.Equal(t, 10, res.RowCount(), "必须只返回 10 行")
	assert.True(t, res.Truncated, "必须标记截断")
	assert.Equal(t, "rows", res.TruncateReason)
	require.Len(t, res.Columns, 1)
	assert.Equal(t, "n", res.Columns[0])
}

// 行数上限的天花板：即使调用方要 100000 也只给 MaxRowsCeiling。
func TestQueryExecutorCapsMaxRowsCeiling(t *testing.T) {
	db := testPGDB(t)
	e := NewExternalDBQueryExecutor()

	res, err := e.Execute(context.Background(), db,
		"SELECT generate_series(1, 2000) AS n", 100000, 10*time.Second)
	require.NoError(t, err)
	assert.Equal(t, MaxRowsCeiling, res.RowCount(), "不得超过天花板")
	assert.True(t, res.Truncated)
}

// 字节上限：行数不多但每行很宽时也要截断。
func TestQueryExecutorEnforcesByteBudget(t *testing.T) {
	db := testPGDB(t)
	e := NewExternalDBQueryExecutor()

	// 200 行 × 4KB 文本 ≈ 800KB，远超 256KB 预算
	res, err := e.Execute(context.Background(), db,
		`SELECT repeat('x', 4000) AS wide FROM generate_series(1, 200)`, 200, 20*time.Second)
	require.NoError(t, err)
	assert.True(t, res.Truncated, "宽行必须触发字节截断")
	assert.Equal(t, "bytes", res.TruncateReason,
		"截断原因应是字节而非行数，实际原因=%q 行数=%d", res.TruncateReason, res.RowCount())
	assert.Less(t, res.RowCount(), 200)
}

// 超时必须中断查询，并给出可识别的超时错误。
func TestQueryExecutorTimesOut(t *testing.T) {
	db := testPGDB(t)
	e := NewExternalDBQueryExecutor()

	start := time.Now()
	_, err := e.Execute(context.Background(), db,
		"SELECT pg_sleep(10)", 10, 800*time.Millisecond)
	elapsed := time.Since(start)

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrExternalDBQueryTimeout, "应识别为超时")
	assert.Less(t, elapsed, 5*time.Second, "必须比 10s 的睡眠早返回")
}

// 结果格式化：TSV、截断说明、单元格转义。
func TestQueryResultFormatForModel(t *testing.T) {
	r := &ExternalQueryResult{
		Columns: []string{"id", "name"},
		Rows: [][]any{
			{int64(1), "alice"},
			{int64(2), "bob\twith\ttabs"},
			{int64(3), nil},
		},
	}
	out := r.FormatForModel()
	assert.Contains(t, out, "id\tname")
	assert.Contains(t, out, "1\talice")
	// 制表符被替换，不破坏 TSV 结构
	assert.NotContains(t, out, "bob\twith")
	assert.Contains(t, out, "bob with tabs")
	// NULL 明确标注
	assert.Contains(t, out, "NULL")
}

func TestQueryResultFormatTruncationNotice(t *testing.T) {
	r := &ExternalQueryResult{
		Columns: []string{"n"}, Rows: [][]any{{int64(1)}},
		Truncated: true, TruncateReason: "rows",
	}
	assert.Contains(t, r.FormatForModel(), "行数上限")

	r.TruncateReason = "bytes"
	assert.Contains(t, r.FormatForModel(), "结果体积上限")
}

// 空结果不能返回空字符串后让调用方以为是"没数据可显示"——
// 至少要有表头，回答才能说"查询成功但无记录"。
func TestQueryResultFormatEmptyRows(t *testing.T) {
	r := &ExternalQueryResult{Columns: []string{"id"}}
	out := r.FormatForModel()
	assert.Equal(t, "id\n", out, "空结果至少要有表头")
}

// 宽单元格被截断，避免单列撑爆上下文。
func TestFormatCellTruncatesLongValues(t *testing.T) {
	long := strings.Repeat("y", 500)
	got := formatCell(long, 200)
	assert.LessOrEqual(t, len(got), 200+len("…"))
	assert.True(t, strings.HasSuffix(got, "…"))
}

// 无结果集（如 SELECT 无列）时 FormatForModel 返回空串而非 panic。
func TestQueryResultFormatNoColumns(t *testing.T) {
	var r *ExternalQueryResult
	assert.Equal(t, "", r.FormatForModel())
	assert.Equal(t, "", (&ExternalQueryResult{}).FormatForModel())
	assert.Zero(t, r.RowCount())
}

// estimateRowBytes 是高估而非低估（安全侧）。
func TestEstimateRowBytes(t *testing.T) {
	vals := []any{nil, int64(1), "abc", []byte("de")}
	got := estimateRowBytes(vals)
	// nil(4)+num(24)+str(3)+bytes(2)+分隔(4) = 37
	assert.GreaterOrEqual(t, got, 37)
}
