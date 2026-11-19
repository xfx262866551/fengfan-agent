package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRunner struct {
	lastTenant uint64
	lastUser   string
	lastDS     string
	lastQ      string
	res        *ExternalDBRunResult
	err        error
}

func (f *fakeRunner) RunQuery(
	ctx context.Context, tenantID uint64, userID, dsID, question string,
) (*ExternalDBRunResult, error) {
	f.lastTenant, f.lastUser, f.lastDS, f.lastQ = tenantID, userID, dsID, question
	return f.res, f.err
}

func toolCtx(tenant uint64, user string) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenant)
	return context.WithValue(ctx, types.UserIDContextKey, user)
}

func callTool(t *testing.T, tl *ExternalDBQueryTool, args string) *types.ToolResult {
	t.Helper()
	res, err := tl.Execute(toolCtx(100, "u-1"), json.RawMessage(args))
	require.NoError(t, err, "Execute 不应返回 Go error（工具错误走 ToolResult）")
	return res
}

// 任务40/A25：结果里必须带数据来源，模型才能标注。
func TestExternalDBToolIncludesSource(t *testing.T) {
	r := &fakeRunner{res: &ExternalDBRunResult{
		Data:           "dept\tavg_days\n研发\t2.5\n",
		DataSourceName: "OA 生产库", Tables: []string{"approvals"},
		SQLDigest: "sha256:abc123", RowCount: 1,
	}}
	tl := NewExternalDBQueryTool(r)
	out := callTool(t, tl, `{"question":"研发部报销平均几天"}`)

	require.True(t, out.Success)
	assert.Contains(t, out.Output, "研发\t2.5")
	assert.Contains(t, out.Output, "OA 生产库", "必须标注数据源")
	assert.Contains(t, out.Output, "approvals", "必须标注表")
	assert.Contains(t, out.Output, "sha256:abc123", "必须有 SQL 摘要")

	// 问题原样传给 runner
	assert.Equal(t, uint64(100), r.lastTenant)
	assert.Equal(t, "u-1", r.lastUser)
	assert.Equal(t, "研发部报销平均几天", r.lastQ)
}

// 空结果要明确说"没有记录"，不能让模型编造。
func TestExternalDBToolEmptyResult(t *testing.T) {
	r := &fakeRunner{res: &ExternalDBRunResult{
		DataSourceName: "OA", Tables: []string{"approvals"}, RowCount: 0,
	}}
	out := callTool(t, NewExternalDBQueryTool(r), `{"question":"q"}`)
	require.True(t, out.Success)
	assert.Contains(t, out.Output, "没有符合条件的记录")
}

// 截断必须提示，否则模型会把部分数据当全量。
func TestExternalDBToolTruncationNotice(t *testing.T) {
	r := &fakeRunner{res: &ExternalDBRunResult{
		Data: "n\n1\n", DataSourceName: "OA", RowCount: 200,
		Truncated: true, TruncateReason: "rows",
	}}
	out := callTool(t, NewExternalDBQueryTool(r), `{"question":"q"}`)
	assert.Contains(t, out.Output, "截断")
	assert.Contains(t, out.Output, "前 200 行")
	assert.Contains(t, out.Output, "须说明", "要提醒模型在回答里说明截断")

	r.res.TruncateReason = "bytes"
	out = callTool(t, NewExternalDBQueryTool(r), `{"question":"q"}`)
	assert.Contains(t, out.Output, "结果体积上限")
}

// 拒绝原因要回给模型，让它能调整问题而不是盲目重试。
func TestExternalDBToolPropagatesRejectionReason(t *testing.T) {
	r := &fakeRunner{err: errors.New("sql rejected (sensitive-column): column is marked sensitive: salary")}
	out := callTool(t, NewExternalDBQueryTool(r), `{"question":"查薪资"}`)
	assert.False(t, out.Success)
	assert.Contains(t, out.Error, "sensitive")
}

// 缺 tenant / 缺 question / runner 未配置 → 明确的失败，不 panic。
func TestExternalDBToolGuards(t *testing.T) {
	tl := NewExternalDBQueryTool(&fakeRunner{})

	// 缺 question
	out, err := tl.Execute(toolCtx(100, "u"), json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.False(t, out.Success)
	assert.Contains(t, out.Error, "question is required")

	// 缺 tenant
	out, err = tl.Execute(context.Background(), json.RawMessage(`{"question":"q"}`))
	require.NoError(t, err)
	assert.False(t, out.Success)
	assert.Contains(t, out.Error, "tenant")

	// runner nil（未配置数据源）
	out, err = NewExternalDBQueryTool(nil).Execute(
		toolCtx(100, "u"), json.RawMessage(`{"question":"q"}`))
	require.NoError(t, err)
	assert.False(t, out.Success)
	assert.Contains(t, out.Error, "not configured")
}

// 工具必须标为 read 级（只读场景下仍可用；它不改数据）。
func TestExternalDBToolTier(t *testing.T) {
	assert.Equal(t, ToolTierRead, ToolTierOf(ToolQueryExternalDB))
}

// 工具名与目录一致（防止忘记登记导致分级判断落到 write）。
func TestExternalDBToolInCatalog(t *testing.T) {
	cat := ToolTierCatalog()
	_, ok := cat[ToolQueryExternalDB]
	assert.True(t, ok, "必须在分级目录里登记")
}

// 描述里必须出现"不要编造"类的约束（模型行为靠描述引导）。
func TestExternalDBToolDescriptionGuards(t *testing.T) {
	d := strings.ToLower(externalDBQueryTool.description)
	assert.Contains(t, d, "never invent", "描述必须禁止编造数字")
	assert.Contains(t, d, "read-only")
	assert.Contains(t, d, "truncated", "描述必须要求说明截断")
}
