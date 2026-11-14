package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubTool 是最小可注册工具，用来驱动 ExecuteTool 的三种结局。
type stubTool struct {
	name    string
	result  *types.ToolResult
	err     error
	panics  bool
	execNum int
}

func (s *stubTool) Name() string                 { return s.name }
func (s *stubTool) Description() string          { return "stub" }
func (s *stubTool) Parameters() json.RawMessage  { return json.RawMessage(`{"type":"object"}`) }
func (s *stubTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	s.execNum++
	if s.panics {
		panic("boom")
	}
	return s.result, s.err
}

type observed struct {
	name    string
	success bool
}

// 任务20/A10：工具调用审计必须覆盖成功 / 报错 / panic 三种结局，各记一次。
func TestToolInvocationObserverRecordsAllOutcomes(t *testing.T) {
	cases := []struct {
		name      string
		tool      *stubTool
		wantOK    bool
		wantCalls int
	}{
		{
			name:      "success",
			tool:      &stubTool{name: "search_knowledge", result: &types.ToolResult{Success: true}},
			wantOK:    true,
			wantCalls: 1,
		},
		{
			name:      "error result",
			tool:      &stubTool{name: "wiki_write_page", result: &types.ToolResult{Success: false}},
			wantOK:    false,
			wantCalls: 1,
		},
		{
			name:      "panic",
			tool:      &stubTool{name: "data_analysis", panics: true},
			wantOK:    false,
			wantCalls: 1,
		},
		{
			name:      "returned error",
			tool:      &stubTool{name: "read_document", err: errors.New("io")},
			wantOK:    false,
			wantCalls: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []observed
			r := NewToolRegistry()
			r.SetToolInvocationObserver(func(ctx context.Context, name string, success bool) {
				got = append(got, observed{name: name, success: success})
			})
			r.RegisterTool(tc.tool)

			_, _ = r.ExecuteTool(context.Background(), tc.tool.name, json.RawMessage(`{}`))

			require.Len(t, got, tc.wantCalls, "每次调用必须恰好记一条审计")
			assert.Equal(t, tc.tool.name, got[0].name)
			assert.Equal(t, tc.wantOK, got[0].success)
		})
	}
}

// 未安装 observer 时（nil）不得 panic，也不影响执行。
func TestToolInvocationObserverOptional(t *testing.T) {
	r := NewToolRegistry()
	tool := &stubTool{name: "thinking", result: &types.ToolResult{Success: true}}
	r.RegisterTool(tool)
	res, err := r.ExecuteTool(context.Background(), tool.name, json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.True(t, res.Success)
}

// 审计层记录的 tier 必须与实际工具分级一致（只读/写）。
func TestToolTierMatchesObserverExpectation(t *testing.T) {
	assert.Equal(t, ToolTierRead, ToolTierOf("search_knowledge"))
	assert.Equal(t, ToolTierWrite, ToolTierOf("wiki_write_page"))
	// 未知工具按写处理（fail-safe：宁可多审计）
	assert.Equal(t, ToolTierWrite, ToolTierOf("some_future_tool"))
}