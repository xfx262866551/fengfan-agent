package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStreamingOutputSanitizer_UTF8ChineseRuneBoundariesNoMojibake(t *testing.T) {
	// P2-05 CRITICAL UTF-8 PITFALL TEST:
	// Feed multi-byte 3-byte Chinese characters + 4-byte emoji interleaved with split sensitive tokens
	// (phone, GB11643 ID card, sk- API key, credentialed DB URI) across 1-rune and 2-rune boundaries,
	// plus a 12-digit normal business number negative control.
	rawStream := []string{
		"尊敬的张", "三先生🔒，您的联", "系手机是138", "1234", "5678，身份",
		"证号为110105", "194912", "31002X；系统密", "钥sk-abcdefgh", "ij12345678",
		"90abcdEFGH，数据", "库连接postgres://ad", "min:P@ssw0rd@db.in", "ternal:5432/app，",
		"正常业务流水号138123", "456789与订单SO2026", "1118000123保持原样输出完毕。",
	}

	san := NewStreamingOutputSanitizer(true)
	var emitted strings.Builder
	for i, chunk := range rawStream {
		out := san.Push(chunk)
		assert.True(t, utf8.ValidString(out), "chunk %d emitted invalid UTF-8: %q", i, out)
		assert.False(t, strings.ContainsRune(out, utf8.RuneError), "chunk %d emitted \\uFFFD mojibake: %q", i, out)
		assert.NotContains(t, out, "13812345678 ")
		assert.NotContains(t, out, "11010519491231002X")
		assert.NotContains(t, out, "sk-abcdefghij1234567890abcdEFGH")
		assert.NotContains(t, out, "P@ssw0rd")
		emitted.WriteString(out)
	}
	tail := san.Flush()
	assert.True(t, utf8.ValidString(tail))
	assert.False(t, strings.ContainsRune(tail, utf8.RuneError))
	emitted.WriteString(tail)

	final := emitted.String()
	assert.Contains(t, final, "尊敬的张三先生🔒")
	assert.Contains(t, final, "[已脱敏:phone]")
	assert.Contains(t, final, "[已脱敏:id_card]")
	assert.Contains(t, final, "[已脱敏:secret_key]")
	assert.Contains(t, final, "[已脱敏:connection_string]")
	// Negative controls: 12-digit serial and SO order number are preserved intact!
	assert.Contains(t, final, "138123456789")
	assert.Contains(t, final, "SO20261118000123")
	assert.NotContains(t, final, "11010519491231002X")
	assert.NotContains(t, final, "sk-abcdefghij1234567890abcdEFGH")
	assert.NotContains(t, final, "P@ssw0rd")
}

type stubGuardrailSettings struct {
	interfaces.SystemSettingService
	bools   map[string]bool
	strings map[string]string
}

func (s *stubGuardrailSettings) GetBool(_ context.Context, key, _ string, def bool) bool {
	if v, ok := s.bools[key]; ok {
		return v
	}
	return def
}

func (s *stubGuardrailSettings) GetString(_ context.Context, key, _ string, def string) string {
	if v, ok := s.strings[key]; ok {
		return v
	}
	return def
}

type stubDummyTool struct {
	name string
}

func (d stubDummyTool) Name() string                { return d.name }
func (d stubDummyTool) Description() string         { return d.name }
func (d stubDummyTool) Parameters() json.RawMessage { return json.RawMessage(`{}`) }
func (d stubDummyTool) Execute(context.Context, json.RawMessage) (*types.ToolResult, error) {
	return &types.ToolResult{Success: true}, nil
}

func TestGuardrailDefaultModes_MaskAndEnforceWhenUnset(t *testing.T) {
	ctx := context.Background()

	// 1. Output guard enabled + _mode unset => defaults to "mask" (not "record")!
	t.Setenv("ENTERPRISE_AGENT_OUTPUT_GUARD", "true")
	t.Setenv("ENTERPRISE_AGENT_OUTPUT_GUARD_MODE", "")
	assert.Equal(t, "mask", ResolveAgentOutputGuardMode(ctx, nil))
	out, masked := ApplyAgentOutputGuardrail(ctx, nil, nil, "联系人手机 13812345678", "sess-1", "msg-1")
	assert.True(t, masked)
	assert.Contains(t, out, "[已脱敏:phone]")
	assert.NotContains(t, out, "13812345678")

	// Explicit "record" still observes without masking.
	t.Setenv("ENTERPRISE_AGENT_OUTPUT_GUARD_MODE", "record")
	outRec, maskedRec := ApplyAgentOutputGuardrail(ctx, nil, nil, "联系人手机 13812345678", "sess-1", "msg-1")
	assert.False(t, maskedRec)
	assert.Equal(t, "联系人手机 13812345678", outRec)

	// 2. Tool whitelist enabled + _mode unset => defaults to "enforce" and strips ungranted risky tools!
	settings := &stubGuardrailSettings{
		bools:   map[string]bool{"enterprise.agent_tool_whitelist": true},
		strings: map[string]string{}, // _mode unset
	}
	reg := tools.NewToolRegistry()
	reg.RegisterTool(stubDummyTool{name: tools.ToolSearchKnowledge})
	reg.RegisterTool(stubDummyTool{name: tools.ToolShellExec})
	reg.RegisterTool(stubDummyTool{name: tools.ToolQueryExternalDB})

	svc := &agentService{settings: settings}
	svc.applyToolWhitelist(ctx, reg, &types.AgentConfig{AllowedTools: nil}, "sess-wl")
	assert.ElementsMatch(t, []string{tools.ToolSearchKnowledge}, reg.ListTools(),
		"unset _mode must default to enforce and prune sensitive tools")

	// Explicit "record" keeps sensitive tools registered.
	settingsRecord := &stubGuardrailSettings{
		bools:   map[string]bool{"enterprise.agent_tool_whitelist": true},
		strings: map[string]string{"enterprise.agent_tool_whitelist_mode": "record"},
	}
	regRec := tools.NewToolRegistry()
	regRec.RegisterTool(stubDummyTool{name: tools.ToolSearchKnowledge})
	regRec.RegisterTool(stubDummyTool{name: tools.ToolShellExec})
	svcRec := &agentService{settings: settingsRecord}
	svcRec.applyToolWhitelist(ctx, regRec, &types.AgentConfig{AllowedTools: nil}, "sess-wl-rec")
	assert.ElementsMatch(t, []string{tools.ToolSearchKnowledge, tools.ToolShellExec}, regRec.ListTools())
}

type capturingToolChat struct {
	gotMessages []chat.Message
	gotOpts     *chat.ChatOptions
	streamEvts  []types.StreamResponse
	syncResp    *types.ChatResponse
}

func (c *capturingToolChat) GetModelID() string   { return "m-tool" }
func (c *capturingToolChat) GetModelName() string { return "m-tool" }

func (c *capturingToolChat) Chat(
	_ context.Context, messages []chat.Message, opts *chat.ChatOptions,
) (*types.ChatResponse, error) {
	c.gotMessages = append([]chat.Message(nil), messages...)
	if opts != nil {
		cp := *opts
		c.gotOpts = &cp
	}
	if c.syncResp != nil {
		return c.syncResp, nil
	}
	return &types.ChatResponse{Content: "综合工具结果后的最终回答"}, nil
}

func (c *capturingToolChat) ChatStream(
	_ context.Context, messages []chat.Message, opts *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	c.gotMessages = append([]chat.Message(nil), messages...)
	if opts != nil {
		cp := *opts
		c.gotOpts = &cp
	}
	ch := make(chan types.StreamResponse, len(c.streamEvts))
	for _, ev := range c.streamEvts {
		ch <- ev
	}
	close(ch)
	return ch, nil
}

type stubSingleCustomAgentSvc struct {
	interfaces.CustomAgentService
	ag *types.CustomAgent
}

func (s stubSingleCustomAgentSvc) GetAgentByID(_ context.Context, id string) (*types.CustomAgent, error) {
	if s.ag != nil && s.ag.ID == id {
		cp := *s.ag
		return &cp, nil
	}
	return nil, ErrOpenAIAgentNotFound
}

func (s stubSingleCustomAgentSvc) GetAgentByIDAndTenant(
	_ context.Context, id string, tenantID uint64,
) (*types.CustomAgent, error) {
	if s.ag != nil && s.ag.ID == id && s.ag.TenantID == tenantID {
		cp := *s.ag
		return &cp, nil
	}
	return nil, ErrOpenAIAgentNotFound
}

func TestSimpleChatService_ToolCallingHistoryS4PromptAndSlidingWindowDeltaMask(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`
		CREATE TABLE custom_agents (
			id VARCHAR(36) NOT NULL, name VARCHAR(255) NOT NULL, description TEXT, avatar VARCHAR(64),
			is_builtin INTEGER DEFAULT 0, tenant_id INTEGER NOT NULL, created_by VARCHAR(36),
			visibility VARCHAR(32) NOT NULL DEFAULT 'department', office_seat_enabled INTEGER NOT NULL DEFAULT 0,
			active_prompt_version INTEGER NULL, ab_test_config TEXT NULL, config TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME NULL, PRIMARY KEY (id, tenant_id)
		);
		CREATE TABLE agent_prompt_versions (
			id VARCHAR(36) PRIMARY KEY, agent_id VARCHAR(36) NOT NULL, tenant_id INTEGER NOT NULL,
			version_number INTEGER NOT NULL, content TEXT NOT NULL, description VARCHAR(500) DEFAULT '',
			created_by VARCHAR(36) NOT NULL DEFAULT '', created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (agent_id, version_number)
		);
		INSERT INTO custom_agents (id, name, tenant_id, active_prompt_version, config)
		VALUES ('ag-tool-1', '工具智能体', 10, 2, '{"system_prompt":"旧静态提示词","model_id":"m-tool"}');
		INSERT INTO agent_prompt_versions (id, agent_id, tenant_id, version_number, content)
		VALUES ('pv-2', 'ag-tool-1', 10, 2, 'S4激活版提示词v2');
	`).Error)

	pvs := NewAgentPromptVersionService(
		repository.NewAgentPromptVersionRepository(db),
		NewDBAgentPromptStore(db),
	)
	agentDef := &types.CustomAgent{
		ID:       "ag-tool-1",
		Name:     "工具智能体",
		TenantID: 10,
		Config:   types.CustomAgentConfig{SystemPrompt: "旧静态提示词", ModelID: "m-tool"},
	}

	t.Setenv("ENTERPRISE_AGENT_OUTPUT_GUARD", "true")
	t.Setenv("ENTERPRISE_AGENT_OUTPUT_GUARD_MODE", "")

	// Part A (P1-11 + P2-03): Follow-up turn with assistant(tool_calls) + role=tool and tool_choice="none"
	// preserves tool conversation history AND resolves S4 v2 prompt while stripping callable tools!
	capChat := &capturingToolChat{}
	scs := NewSimpleChatService(nil, nil, stubSingleCustomAgentSvc{ag: agentDef}, nil).
		WithPromptVersionService(pvs)
	scs.SetChatFactoryForTest(func(context.Context, string) (chat.Chat, error) {
		return capChat, nil
	})

	ctxNone := WithOpenAIChatOptions(context.Background(), OpenAIChatOptions{
		Tools: []types.OpenAIToolSpec{{
			Type:     "function",
			Function: types.OpenAIToolFunctionDef{Name: "lookup_order"},
		}},
		ToolChoice: "none",
	})
	historyMsgs := []types.OpenAIChatMessage{
		{Role: "user", Content: "查一下订单 SO100"},
		{
			Role: "assistant",
			ToolCalls: []types.OpenAIToolCall{{
				ID:       "call_99",
				Type:     "function",
				Function: types.OpenAIToolCallFunction{Name: "lookup_order", Arguments: `{"id":"SO100"}`},
			}},
		},
		{Role: "tool", ToolCallID: "call_99", Content: `{"status":"shipped"}`},
	}
	res, err := scs.ExecuteChat(ctxNone, 10, "ag-tool-1", historyMsgs, nil)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Len(t, capChat.gotMessages, 4, "system + user + assistant(tool_calls) + tool must all reach LLM")
	assert.Equal(t, "S4激活版提示词v2", capChat.gotMessages[0].Content)
	assert.Equal(t, "assistant", capChat.gotMessages[1+1].Role)
	require.Len(t, capChat.gotMessages[2].ToolCalls, 1)
	assert.Equal(t, "call_99", capChat.gotMessages[2].ToolCalls[0].ID)
	assert.Equal(t, "tool", capChat.gotMessages[3].Role)
	assert.Equal(t, "call_99", capChat.gotMessages[3].ToolCallID)
	require.NotNil(t, capChat.gotOpts)
	assert.Empty(t, capChat.gotOpts.Tools, "tool_choice=none must not pass active callable tools")

	// Part B (P2-05): Streaming delta.tool_calls masks split phone + Chinese text across tiny chunks with 0 \uFFFD!
	streamChat := &capturingToolChat{
		streamEvts: []types.StreamResponse{
			{ToolCalls: []types.LLMToolCall{{
				ID:       "call_sms",
				Type:     "function",
				Function: types.FunctionCall{Name: "send_sms", Arguments: `{"recipient":"王小明","phone":"139`},
			}}},
			{ToolCalls: []types.LLMToolCall{{
				Function: types.FunctionCall{Arguments: `8765`},
			}}},
			{ToolCalls: []types.LLMToolCall{{
				Function: types.FunctionCall{Arguments: `4321","msg":"您好"}`},
			}}},
		},
	}
	scs.SetChatFactoryForTest(func(context.Context, string) (chat.Chat, error) {
		return streamChat, nil
	})

	var streamedArgs strings.Builder
	ctxStream := WithOpenAIChatOptions(context.Background(), OpenAIChatOptions{
		Tools: []types.OpenAIToolSpec{{
			Type:     "function",
			Function: types.OpenAIToolFunctionDef{Name: "send_sms"},
		}},
		OnToolCallsDelta: func(calls []types.OpenAIToolCall) {
			for _, tc := range calls {
				assert.True(t, utf8.ValidString(tc.Function.Arguments))
				assert.False(t, strings.ContainsRune(tc.Function.Arguments, utf8.RuneError))
				assert.NotContains(t, tc.Function.Arguments, "13987654321")
				streamedArgs.WriteString(tc.Function.Arguments)
			}
		},
	})
	streamRes, err := scs.ExecuteChat(ctxStream, 10, "ag-tool-1", []types.OpenAIChatMessage{
		{Role: "user", Content: "发通知给王小明"},
	}, func(string) {})
	require.NoError(t, err)
	assert.Equal(t, `{"recipient":"王小明","phone":"[已脱敏:phone]","msg":"您好"}`, streamedArgs.String())
	require.Len(t, streamRes.ToolCalls, 1)
	assert.Equal(t, `{"recipient":"王小明","phone":"[已脱敏:phone]","msg":"您好"}`, streamRes.ToolCalls[0].Function.Arguments)
}

func TestStreamingOutputSanitizerForLocaleEnglish(t *testing.T) {
	// NewStreamingOutputSanitizerForLocale(true, "en-US") must emit
	// English "[REDACTED:<kind>]" placeholders in both Push and Flush.
	san := NewStreamingOutputSanitizerForLocale(true, "en-US")
	var emitted strings.Builder

	chunks := []string{
		"Secret: sk-abcdefgh", "ij12345678",
		"90abcdEFGH and phone 138", "1234", "5678 done",
	}
	for _, chunk := range chunks {
		out := san.Push(chunk)
		assert.True(t, utf8.ValidString(out))
		emitted.WriteString(out)
	}
	emitted.WriteString(san.Flush())

	final := emitted.String()
	assert.Contains(t, final, "[REDACTED:secret_key]", "must use English placeholder")
	assert.Contains(t, final, "[REDACTED:phone]", "must use English placeholder")
	assert.NotContains(t, final, "[已脱敏:", "Chinese placeholder must not appear")
	assert.NotContains(t, final, "sk-abcdefghij1234567890abcdEFGH")
	assert.NotContains(t, final, "13812345678")
}

func TestStreamingOutputSanitizerForLocaleChineseDefault(t *testing.T) {
	// Empty locale (backward compatible) must emit Chinese placeholders.
	san := NewStreamingOutputSanitizerForLocale(true, "")
	san2 := NewStreamingOutputSanitizer(true) // legacy constructor

	text := "密钥 sk-abcdefghij1234567890abcdEFGH 手机 13812345678 结束"
	out1 := san.Push(text) + san.Flush()
	out2 := san2.Push(text) + san2.Flush()

	assert.Equal(t, out1, out2, "empty locale and legacy constructor must produce identical output")
	assert.Contains(t, out1, "[已脱敏:secret_key]")
	assert.Contains(t, out1, "[已脱敏:phone]")
}

