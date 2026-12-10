package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestNumericColumnValue(t *testing.T) {
	res := &ExternalQueryResult{
		Columns: []string{"cnt", "name", "ratio"},
		Rows:    [][]any{{int64(42), []byte("x"), float64(0.5)}},
	}
	cases := []struct {
		column string
		want   float64
		ok     bool
	}{
		{"cnt", 42, true},
		{"CNT", 42, true}, // 列名大小写不敏感
		{"ratio", 0.5, true},
		{"name", 0, false}, // 文本列不能当阈值
		{"missing", 0, false},
	}
	for _, tc := range cases {
		got, ok := numericColumnValue(res, tc.column)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("numericColumnValue(%q) = (%v, %v), want (%v, %v)",
				tc.column, got, ok, tc.want, tc.ok)
		}
	}
	// 字符串数字也要能解析：部分驱动把 numeric 当 string 返回。
	res2 := &ExternalQueryResult{Columns: []string{"cnt"}, Rows: [][]any{{"7"}}}
	if v, ok := numericColumnValue(res2, "cnt"); !ok || v != 7 {
		t.Fatalf("string numeric: got (%v,%v)", v, ok)
	}
	// 有列无行：按 0 处理。
	res3 := &ExternalQueryResult{Columns: []string{"cnt"}}
	if v, ok := numericColumnValue(res3, "cnt"); !ok || v != 0 {
		t.Fatalf("empty rows: got (%v,%v)", v, ok)
	}
}

func TestFormatAutomationAnswer(t *testing.T) {
	a := &types.Automation{Threshold: &types.AutomationThreshold{Operator: "gt", Value: 3}}
	res := &ExternalDBAutomationResult{
		Result: &tools.ExternalDBRunResult{
			Data: "cnt\n5\n", DataSourceName: "OA", Tables: []string{"tenants"},
			SQLDigest: "abc123", RowCount: 5,
		},
		Metric: 5,
	}
	answer := formatAutomationAnswer(context.Background(), a, res)
	for _, want := range []string{"数据源：OA", "命中 5 行", "阈值：行数 gt 3", "满足"} {
		if !strings.Contains(answer, want) {
			t.Fatalf("answer missing %q:\n%s", want, answer)
		}
	}
}
