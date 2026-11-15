package service

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

// 阈值判断是"推不推"的唯一开关，必须逐算子钉死：
// 差一个等号就会在边界值上漏推或每天刷屏。
func TestAutomationThresholdMet(t *testing.T) {
	cases := []struct {
		name   string
		th     *types.AutomationThreshold
		metric float64
		want   bool
	}{
		{"nil always met", nil, 0, true},
		{"gt below", &types.AutomationThreshold{Operator: "gt", Value: 10}, 9.9, false},
		{"gt equal", &types.AutomationThreshold{Operator: "gt", Value: 10}, 10, false},
		{"gt above", &types.AutomationThreshold{Operator: "gt", Value: 10}, 10.1, true},
		{"gte equal", &types.AutomationThreshold{Operator: "gte", Value: 10}, 10, true},
		{"lt above", &types.AutomationThreshold{Operator: "lt", Value: 10}, 11, false},
		{"lte equal", &types.AutomationThreshold{Operator: "lte", Value: 10}, 10, true},
		{"eq met", &types.AutomationThreshold{Operator: "eq", Value: 3}, 3, true},
		{"eq missed", &types.AutomationThreshold{Operator: "eq", Value: 3}, 4, false},
		{"ne met", &types.AutomationThreshold{Operator: "ne", Value: 0}, 0, false},
		{"unknown operator never met", &types.AutomationThreshold{Operator: "between", Value: 1}, 5, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.th.Met(tc.metric); got != tc.want {
				t.Fatalf("Met(%v) = %v, want %v", tc.metric, got, tc.want)
			}
		})
	}
}

func TestAutomationThresholdValidate(t *testing.T) {
	valid := []*types.AutomationThreshold{
		nil,
		{Operator: "gt", Value: 1},
		{Column: "cnt", Operator: "lte", Value: 0},
	}
	for _, th := range valid {
		if err := th.Validate(); err != nil {
			t.Fatalf("expected valid, got %v", err)
		}
	}
	invalid := []*types.AutomationThreshold{
		{Operator: ""},
		{Operator: "gt_or_eq"},
		{Column: string(make([]rune, 129)), Operator: "gt"},
	}
	for _, th := range invalid {
		if err := th.Validate(); err == nil {
			t.Fatalf("expected invalid for %+v", th)
		}
	}
}
