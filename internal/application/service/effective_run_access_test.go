package service

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
)

// 自查发现：agent 上配置的 read_only 原先只设到 AgentConfig.AccessLevel，
// 从未进入 ctx 里的运行期等级，而 policy.Offered / MCP catalog / 工具分级
// 读的都是 ctx。结果「勾了只读仍能跑写工具」。这里锁住合并规则。
func TestEffectiveRunAccess(t *testing.T) {
	cases := []struct {
		name    string
		delegat types.AssistantAccessLevel // 协作/operations 腿
		config  types.AssistantAccessLevel // agent 上配置的上限
		want    types.AssistantAccessLevel
	}{
		{"both unset -> auto_write", "", "", types.AssistantAccessAutoWrite},
		{"config read_only wins", "", types.AssistantAccessReadOnly, types.AssistantAccessReadOnly},
		{"delegated read_only wins", types.AssistantAccessReadOnly, "", types.AssistantAccessReadOnly},
		{"strictest of both", types.AssistantAccessAutoWrite, types.AssistantAccessReadOnly, types.AssistantAccessReadOnly},
		{"confirm stays confirm", types.AssistantAccessConfirm, "", types.AssistantAccessConfirm},
		{"config cap lowers auto_write", types.AssistantAccessAutoWrite, types.AssistantAccessConfirm, types.AssistantAccessConfirm},
		{"read_only never widened", types.AssistantAccessReadOnly, types.AssistantAccessAutoWrite, types.AssistantAccessReadOnly},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &types.AgentConfig{AssistantAccess: tc.delegat, AccessLevel: tc.config}
			assert.Equal(t, tc.want, effectiveRunAccess(cfg))
		})
	}
	assert.Equal(t, types.AssistantAccessAutoWrite, effectiveRunAccess(nil))
}
