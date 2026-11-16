package chatpipeline

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// fakeRecorder captures metering / no-answer / audit calls from the pipeline.
type fakeRecorder struct {
	mu             sync.Mutex
	usages         []*types.LLMUsage
	noAnswer       []noAnswerCall
	qaAudits       []QAAuditEvent
	retrievalAudits []RetrievalAuditEvent
}

type noAnswerCall struct {
	tenantID                          uint64
	userID, question, sessionID       string
	channel, reason                   string
}

func (r *fakeRecorder) RecordLLMUsage(_ context.Context, usage *types.LLMUsage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.usages = append(r.usages, usage)
}

func (r *fakeRecorder) RecordNoAnswer(
	_ context.Context, tenantID uint64, userID, question, sessionID, channel, reason string,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.noAnswer = append(r.noAnswer, noAnswerCall{
		tenantID: tenantID, userID: userID, question: question,
		sessionID: sessionID, channel: channel, reason: reason,
	})
}

// RecordQAAudit satisfies RecordingPort since 任务20/A10 added the QA-audit
// event to the port; the fake only needs to accept and store it.
func (r *fakeRecorder) RecordQAAudit(_ context.Context, event QAAuditEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.qaAudits = append(r.qaAudits, event)
}

// RecordRetrievalAudit satisfies RecordingPort alongside RecordQAAudit;
// retrieval audits fire per retrieval, not once per turn.
func (r *fakeRecorder) RecordRetrievalAudit(_ context.Context, event RetrievalAuditEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.retrievalAudits = append(r.retrievalAudits, event)
}

func (r *fakeRecorder) snapshot() ([]*types.LLMUsage, []noAnswerCall) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*types.LLMUsage(nil), r.usages...), append([]noAnswerCall(nil), r.noAnswer...)
}

// streamChatManage builds a chatManage that needs KB retrieval with no results.
func streamChatManage(results []*types.SearchResult) *types.ChatManage {
	cm := &types.ChatManage{}
	cm.SessionID = "sess-record"
	cm.TenantID = 100
	cm.UserID = "user-1"
	cm.Query = "报销标准？"
	cm.MergeResult = results
	buses := &syncEventBus{}
	cm.EventBus = buses
	return cm
}

// TestRecordingStreamUsageAndNoAnswer 流式计量与无答案登记接线：
// 最后一个非 nil usage 记录一次；检索为空记 no_results。
func TestRecordingStreamUsageAndNoAnswer(t *testing.T) {
	rec := &fakeRecorder{}
	model := &openStreamChat{closeStream: true, chunks: []types.StreamResponse{
		{ResponseType: types.ResponseTypeAnswer, Content: "answer"},
		{ResponseType: types.ResponseTypeAnswer, Done: true, Usage: &types.TokenUsage{
			PromptTokens: 100, CompletionTokens: 50,
			CacheReadTokens: 10, CacheWriteTokens: 5,
		}},
	}}
	cm := streamChatManage(nil)
	plugin := &PluginChatCompletionStream{
		modelService: &stubModelService{model: model}, recorder: rec,
	}
	require.Nil(t, plugin.OnEvent(
		context.Background(), types.CHAT_COMPLETION_STREAM, cm,
		func() *PluginError { return nil },
	))

	require.Eventually(t, func() bool {
		usages, _ := rec.snapshot()
		return len(usages) == 1
	}, 2*time.Second, 5*time.Millisecond)

	usages, noAnswers := rec.snapshot()
	u := usages[0]
	require.Equal(t, uint64(100), u.TenantID)
	require.Equal(t, "user-1", u.UserID)
	require.Equal(t, "mock", u.Model)
	require.Equal(t, int64(100), u.InputTokens)
	require.Equal(t, int64(50), u.OutputTokens)
	require.Equal(t, int64(10), u.CacheReadTokens)
	require.Equal(t, int64(5), u.CacheCreationTokens)
	require.Equal(t, meteringScene, u.Scene)
	require.Equal(t, "sess-record", u.SessionID)

	require.Len(t, noAnswers, 1)
	require.Equal(t, noAnswerCall{
		tenantID: 100, userID: "user-1", question: "报销标准？",
		sessionID: "sess-record", channel: "web", reason: "no_results",
	}, noAnswers[0])
}

// TestRecordingNoAnswerSkippedWhenResultsExist 有引用时不登记无答案。
func TestRecordingNoAnswerSkippedWhenResultsExist(t *testing.T) {
	rec := &fakeRecorder{}
	model := &openStreamChat{closeStream: true, chunks: []types.StreamResponse{
		{ResponseType: types.ResponseTypeAnswer, Done: true, Usage: &types.TokenUsage{
			PromptTokens: 1, CompletionTokens: 1,
		}},
	}}
	cm := streamChatManage([]*types.SearchResult{{ID: "chunk-1"}})
	plugin := &PluginChatCompletionStream{
		modelService: &stubModelService{model: model}, recorder: rec,
	}
	require.Nil(t, plugin.OnEvent(
		context.Background(), types.CHAT_COMPLETION_STREAM, cm,
		func() *PluginError { return nil },
	))

	require.Eventually(t, func() bool {
		usages, _ := rec.snapshot()
		return len(usages) == 1
	}, 2*time.Second, 5*time.Millisecond)
	_, noAnswers := rec.snapshot()
	require.Empty(t, noAnswers)
}

// TestRecordingZeroUsageSkipped 供货商未报 usage 时不落全零行。
func TestRecordingZeroUsageSkipped(t *testing.T) {
	rec := &fakeRecorder{}
	model := &openStreamChat{closeStream: true, chunks: []types.StreamResponse{
		{ResponseType: types.ResponseTypeAnswer, Done: true},
	}}
	cm := streamChatManage([]*types.SearchResult{{ID: "chunk-1"}})
	plugin := &PluginChatCompletionStream{
		modelService: &stubModelService{model: model}, recorder: rec,
	}
	require.Nil(t, plugin.OnEvent(
		context.Background(), types.CHAT_COMPLETION_STREAM, cm,
		func() *PluginError { return nil },
	))
	// 等事件循环结束后断言没有计量
	require.Eventually(t, func() bool {
		return len(cm.EventBus.(*syncEventBus).finalAnswerEvents()) == 1
	}, 2*time.Second, 5*time.Millisecond)
	usages, _ := rec.snapshot()
	require.Empty(t, usages)
}

// TestRecordingNilRecorderSafe nil 端口 = 完全不记录（向后兼容）。
func TestRecordingNilRecorderSafe(t *testing.T) {
	model := &openStreamChat{closeStream: true, chunks: []types.StreamResponse{
		{ResponseType: types.ResponseTypeAnswer, Done: true, Usage: &types.TokenUsage{
			PromptTokens: 5,
		}},
	}}
	cm := streamChatManage(nil)
	plugin := &PluginChatCompletionStream{modelService: &stubModelService{model: model}}
	require.Nil(t, plugin.OnEvent(
		context.Background(), types.CHAT_COMPLETION_STREAM, cm,
		func() *PluginError { return nil },
	))
	require.Eventually(t, func() bool {
		return len(cm.EventBus.(*syncEventBus).finalAnswerEvents()) == 1
	}, 2*time.Second, 5*time.Millisecond)
}

// fakeEphemeralSource 临时文件上下文打桩。
type fakeEphemeralSource struct {
	block string
	err   error
}

func (f fakeEphemeralSource) BuildContextBlock(
	_ context.Context, _ uint64, _ string,
) (string, error) {
	return f.block, f.err
}

// A20 注入：临时文件块追加到用户内容；nil 源/空块/出错都不改原文。
func TestIntoChatMessageInjectsEphemeralBlock(t *testing.T) {
	cm := &types.ChatManage{}
	cm.SessionID = "s1"

	plugin := &PluginIntoChatMessage{ephemeral: fakeEphemeralSource{
		block: "[临时会话文件: 合同.txt]\n付款周期 30 天",
	}}
	out := plugin.appendEphemeralContext(context.Background(), cm, "问题")
	require.Contains(t, out, "临时会话文件")
	require.Contains(t, out, "付款周期 30 天")

	nilPlugin := &PluginIntoChatMessage{}
	require.Equal(t, "问题", nilPlugin.appendEphemeralContext(context.Background(), cm, "问题"))

	emptyPlugin := &PluginIntoChatMessage{ephemeral: fakeEphemeralSource{block: "  "}}
	require.Equal(t, "问题", emptyPlugin.appendEphemeralContext(context.Background(), cm, "问题"))

	errPlugin := &PluginIntoChatMessage{ephemeral: fakeEphemeralSource{err: context.Canceled}}
	require.Equal(t, "问题", errPlugin.appendEphemeralContext(context.Background(), cm, "问题"))
}