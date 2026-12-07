package session

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/stream"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubSessionGuardrailSettings struct {
	interfaces.SystemSettingService
	guardEnabled bool
	mode         string
}

func (s stubSessionGuardrailSettings) GetBool(_ context.Context, key, _ string, def bool) bool {
	if key == "enterprise.agent_output_guard" {
		return s.guardEnabled
	}
	return def
}

func (s stubSessionGuardrailSettings) GetString(_ context.Context, key, _ string, def string) string {
	if key == "enterprise.agent_output_guard_mode" {
		if s.mode != "" {
			return s.mode
		}
	}
	return def
}

func TestAgentStreamHandler_RealTimeSlidingWindowMasksChineseAndSensitiveChunks(t *testing.T) {
	ctx := context.Background()
	bus := event.NewEventBus()
	sm := stream.NewMemoryStreamManager()
	msg := &types.Message{ID: "msg-sse-1", SessionID: "sess-sse-1"}

	settings := stubSessionGuardrailSettings{
		guardEnabled: true,
		mode:         "", // unset => must default to "mask"!
	}
	h := NewAgentStreamHandler(
		ctx, "sess-sse-1", "msg-sse-1", "req-sse-1", 1, time.Now(),
		msg, sm, bus, nil, nil, nil,
	).WithSystemSettings(settings)
	h.Subscribe()

	// Stream Chinese multi-byte text + split phone + split ID card across small chunks.
	chunks := []string{
		"客户李四（测试中文边界不截断）联系手",
		"机 13612",
		"345678，证件号 11010519",
		"491231002X，后续跟进说明文字足够超过三十二个字符滑窗阈值以便实时推送。",
	}
	for i, c := range chunks {
		isDone := i == len(chunks)-1
		require.NoError(t, bus.Emit(ctx, event.Event{
			ID:        "ans-1",
			Type:      event.EventAgentFinalAnswer,
			SessionID: "sess-sse-1",
			Data: event.AgentFinalAnswerData{
				Content: c,
				Done:    isDone,
			},
		}))
	}

	evts, _, err := sm.GetEvents(ctx, "sess-sse-1", "msg-sse-1", 0)
	require.NoError(t, err)
	require.NotEmpty(t, evts)

	var combined strings.Builder
	for idx, ev := range evts {
		if ev.Type != types.ResponseTypeAnswer {
			continue
		}
		assert.True(t, utf8.ValidString(ev.Content), "SSE event %d must be valid UTF-8", idx)
		assert.False(t, strings.ContainsRune(ev.Content, utf8.RuneError), "SSE event %d must not contain \\uFFFD", idx)
		assert.NotContains(t, ev.Content, "13612345678", "raw phone leaked in SSE event %d", idx)
		assert.NotContains(t, ev.Content, "11010519491231002X", "raw ID card leaked in SSE event %d", idx)
		combined.WriteString(ev.Content)
	}
	assert.Contains(t, combined.String(), "客户李四（测试中文边界不截断）")
	assert.Contains(t, combined.String(), "[已脱敏:phone]")
	assert.Contains(t, combined.String(), "[已脱敏:id_card]")
}

func TestExecuteQA_ReleasesFinOpsInflightOnEarlySessionConflict(t *testing.T) {
	var released atomic.Int32
	var once sync.Once
	ctx := types.WithCaller(context.Background(), types.Caller{
		UserID:   "u-1",
		TenantID: 10,
		Role:     types.TenantRoleContributor,
	})
	ctx = types.WithBudgetDecision(ctx, &types.BudgetDecision{
		Release: func() {
			once.Do(func() {
				released.Add(1)
			})
		},
	})
	sm := stream.NewMemoryStreamManager()
	// Mark another live run active in sess-conflict so rejectIfOtherAgentRunLive returns 409 immediately.
	require.NoError(t, sm.SetLiveRun(ctx, "sess-conflict", "other-msg-running", "req-other"))

	h := &Handler{
		streamManager: sm,
	}
	reqCtx := &qaRequestContext{
		ctx:       ctx,
		sessionID: "sess-conflict",
		session:   &types.Session{ID: "sess-conflict", TenantID: 10, UserID: "u-1"},
		skipSSE:   true,
	}

	h.executeQA(reqCtx, qaModeAgent, false)
	assert.Equal(t, int32(1), released.Load(),
		"4000-token reservation must be released immediately on 409 session conflict")
}
