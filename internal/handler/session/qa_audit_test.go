package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAudit 记录调用次数与最近一条 entry，用来断言审计真的被写。
type fakeAudit struct {
	entries []*types.AuditLog
	err     error
}

func (f *fakeAudit) Log(ctx context.Context, entry *types.AuditLog) error {
	if f.err != nil {
		return f.err
	}
	f.entries = append(f.entries, entry)
	return nil
}

func (f *fakeAudit) LogDenied(
	ctx context.Context, c interface{}, tenantID uint64,
	actorUserID, actorRole string, requiredRole types.TenantRole,
) error {
	return nil
}

// 其余接口方法不会被本测试触达；用嵌入 nil 接口的方式省略实现。
type auditStub struct {
	interfaces.AuditLogService
	inner *fakeAudit
}

func (a auditStub) Log(ctx context.Context, entry *types.AuditLog) error {
	return a.inner.Log(ctx, entry)
}

func newQAReqCtx(assistant *types.Message) *qaRequestContext {
	return &qaRequestContext{
		ctx:              context.Background(),
		sessionID:        "sess-1",
		query:            "报销流程是什么",
		session:          &types.Session{ID: "sess-1", TenantID: 100, UserID: "user-1"},
		assistantMessage: assistant,
		knowledgeBaseIDs: []string{"kb-1"},
		channel:          "web",
		assistantAccess:  types.AssistantAccessReadOnly,
	}
}

// 任务20/A10：成功的问答必须留一条 qa.answered，且详情只含元数据。
func TestRecordQAAuditTurnSuccess(t *testing.T) {
	f := &fakeAudit{}
	h := &Handler{audit: auditStub{inner: f}}
	reqCtx := newQAReqCtx(&types.Message{Content: "报销需在 30 天内提交。"})
	reqCtx.qaSucceeded = true

	h.recordQAAuditTurn(reqCtx, qaModeNormal, time.Now().Add(-120*time.Millisecond))

	require.Len(t, f.entries, 1)
	e := f.entries[0]
	assert.Equal(t, types.AuditActionQAAnswered, e.Action)
	assert.Equal(t, uint64(100), e.TenantID)
	assert.Equal(t, "user-1", e.ActorUserID)
	assert.Equal(t, "session", e.ScopeType)
	assert.Equal(t, "sess-1", e.ScopeID)
	assert.Equal(t, types.AuditOutcomeSuccess, e.Outcome)

	d := string(e.Details)
	assert.Contains(t, d, `"path":"knowledge_qa"`)
	assert.Contains(t, d, `"kb_count":1`)
	// 正文绝不入库：问题与回答都不能出现在审计详情里。
	assert.NotContains(t, d, "报销流程是什么")
	assert.NotContains(t, d, "30 天内提交")
}

// 任务20/A10：失败的回合同样留痕，Outcome=failed。
// 这是排障与异常率的关键——只记成功会让审计看起来一切正常。
func TestRecordQAAuditTurnFailed(t *testing.T) {
	cases := []struct {
		name      string
		assistant *types.Message
	}{
		{"no answer text", &types.Message{Content: ""}},
		{"fallback answer", &types.Message{Content: "抱歉，无法回答", IsFallback: true}},
		{"no assistant row", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeAudit{}
			h := &Handler{audit: auditStub{inner: f}}
			reqCtx := newQAReqCtx(tc.assistant)
			reqCtx.qaFailed = true
			h.recordQAAuditTurn(reqCtx, qaModeAgent, time.Now())
			require.Len(t, f.entries, 1)
			assert.Equal(t, types.AuditOutcomeFailed, f.entries[0].Outcome)
			assert.Contains(t, string(f.entries[0].Details), `"path":"agent_qa"`)
		})
	}
}

// 回归：失败回合的 Content 里含着错误文本，绝不能被判成 success。
// 现场复现过的 bug：82 字符的错误串让"未配置模型"被记成一次成功问答。
func TestRecordQAAuditTurnErrorTextIsNotSuccess(t *testing.T) {
	f := &fakeAudit{}
	h := &Handler{audit: auditStub{inner: f}}
	// 与失败处理器写入 Content 的形态一致
	reqCtx := newQAReqCtx(&types.Message{
		Content: "no chat model ID available: no accessible knowledge base model or available models",
	})
	reqCtx.qaFailed = true // 失败处理器标记

	h.recordQAAuditTurn(reqCtx, qaModeNormal, time.Now())

	require.Len(t, f.entries, 1)
	assert.Equal(t, types.AuditOutcomeFailed, f.entries[0].Outcome,
		"错误文本写入 Content 后仍必须是 failed")
}

// 没有任何标记时保守地记 failed（宁可少报成功，不可虚报）。
func TestRecordQAAuditTurnUnmarkedIsFailed(t *testing.T) {
	f := &fakeAudit{}
	h := &Handler{audit: auditStub{inner: f}}
	h.recordQAAuditTurn(newQAReqCtx(&types.Message{Content: "有内容但没标记"}), qaModeNormal, time.Now())
	require.Len(t, f.entries, 1)
	assert.Equal(t, types.AuditOutcomeFailed, f.entries[0].Outcome)
}

// 未接入审计（nil）时必须静默跳过，不能 panic。
func TestRecordQAAuditTurnNilAudit(t *testing.T) {
	h := &Handler{}
	assert.NotPanics(t, func() {
		h.recordQAAuditTurn(newQAReqCtx(&types.Message{Content: "x"}), qaModeNormal, time.Now())
	})
}

// 审计写入失败不得影响已完成的问答（best-effort）。
func TestRecordQAAuditTurnWriteError(t *testing.T) {
	f := &fakeAudit{err: errors.New("audit db down")}
	h := &Handler{audit: auditStub{inner: f}}
	assert.NotPanics(t, func() {
		h.recordQAAuditTurn(newQAReqCtx(&types.Message{Content: "ok"}), qaModeNormal, time.Now())
	})
}
