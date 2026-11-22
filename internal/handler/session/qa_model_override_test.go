package session

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent"
	"github.com/Tencent/WeKnora/internal/agent/hitl"
	"github.com/Tencent/WeKnora/internal/stream"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// 任务147/A73②：Web 对话入口无条件清空 summary_model_id。
//
// 前端已全员去选模（任务147 模块一），但请求体仍可被手工构造。后端必须忽略
// 客户端指定值，且**不为此多查一次库/多判一次角色**——权威模型由服务端默认
// 链解析。内部评测 eval-runner 走服务层（resolveChatModelID），不经此入口。
type overrideSessionStub struct {
	interfaces.SessionService
	lookupCalls int
}

func (s *overrideSessionStub) GetOwnedSession(context.Context, string) (*types.Session, error) {
	s.lookupCalls++
	return &types.Session{ID: "session-1", TenantID: 1}, nil
}

func TestParseQARequestClearsClientSummaryModelID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sessions := &overrideSessionStub{}
	h := &Handler{sessionService: sessions}

	for _, endpoint := range []string{"knowledge-chat", "agent-chat"} {
		t.Run(endpoint, func(t *testing.T) {
			sessions.lookupCalls = 0
			body, err := json.Marshal(CreateKnowledgeQARequest{
				Query:          "谁在用哪个模型",
				SummaryModelID: "client-chosen-model",
			})
			require.NoError(t, err)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/"+endpoint+"/session-1", bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Params = gin.Params{{Key: "session_id", Value: "session-1"}}
			c.Set(types.TenantIDContextKey.String(), uint64(1))
			ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(1))
			c.Request = c.Request.WithContext(ctx)

			_, request, err := h.parseQARequest(c, endpoint)
			require.NoError(t, err)
			require.NotNil(t, request)
			require.Empty(t, request.SummaryModelID,
				"client-supplied summary_model_id must be dropped at the HTTP entry")

			// 0 额外查库：解析路径只做一次会话归属查询（原有），不因清空模型多查。
			require.Equal(t, 1, sessions.lookupCalls,
				"clearing summary_model_id must not add a session lookup")
		})
	}
}

// 任务147/A73②：HITL resume 同样属于 Web 对话入口。即使服务端快照里存着
// 上一轮的 summary_model_id（旧版本录下来的），恢复时也必须丢弃。
func TestBuildResumeRequestClearsSnapshotSummaryModelID(t *testing.T) {
	c, ctx := newResolveAgentTestContext(1)
	messages := &resumeMessages{rows: map[string]*types.Message{
		"m": {ID: "m", SessionID: "s", RunState: types.MessageRunStateAwaitingInput},
	}}
	b := hitl.NewBroker(nil, nil)
	request, err := json.Marshal(types.ResumableAgentRequest{
		AgentID:         "a",
		SummaryModelID:  "stale-model-from-old-snapshot",
		ReasoningEffort: "high",
	})
	require.NoError(t, err)
	snapshot, err := json.Marshal(agent.RunSnapshot{Version: agent.RunSnapshotVersion, Request: request})
	require.NoError(t, err)
	require.NoError(t, b.Suspensions().Save(ctx, &types.AgentRunSuspension{
		AssistantMessageID: "m", PromptID: "p", Snapshot: types.JSON(snapshot),
	}))
	h := &Handler{
		promptBroker: b, messageService: messages, streamManager: stream.NewMemoryStreamManager(),
		sessionService:     &resumeSessionService{},
		customAgentService: &resolveOwnAgentStub{agent: &types.CustomAgent{ID: "a"}},
	}
	reqCtx, _, err := h.buildResumeRequest(ctx, c, &types.AgentPrompt{
		ID: "p", SessionID: "s", AssistantMessageID: "m",
	})
	require.NoError(t, err)
	require.Empty(t, reqCtx.summaryModelID,
		"resume must not reuse a model id saved by an older snapshot")
	require.Empty(t, reqCtx.buildQARequest().SummaryModelID)
	// 思考档位不受影响：它与选模无关，属于独立的用户表达。
	require.Equal(t, "high", reqCtx.reasoningEffort)
}
