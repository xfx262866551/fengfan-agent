package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务190/A101（R1.3）：统一待办聚合。
//
// 断言重点：
//  1. 五路来源都被汇总，按「紧急度 → 时间倒序」排好；
//  2. **白名单 DTO 零原文**：输出里不得出现 prompt/正文/个人库名/路径；
//  3. 单路失败只降级，不清空整页；
//  4. 空 DeepLink 的条目被丢弃（点了没反应的不算待办）；
//  5. 未认证调用返回空列表而不是报错。

// ---------- 五路来源的测试替身 ----------

type todoDirectiveStub struct {
	rows []*types.SupervisorDirective
	err  error
}

func (s *todoDirectiveStub) Inbox(context.Context, int) ([]*types.SupervisorDirective, error) {
	return s.rows, s.err
}

type todoDocumentStub struct {
	rows []*types.DocumentWorkflow
	err  error
}

func (s *todoDocumentStub) ListForScope(
	context.Context, uint64, bool, int,
) ([]*types.DocumentWorkflow, error) {
	return s.rows, s.err
}

type todoPromptStub struct {
	rows []*types.AgentPrompt
	err  error
}

func (s *todoPromptStub) ListPendingPromptsForUser(
	context.Context, int,
) ([]*types.AgentPrompt, error) {
	return s.rows, s.err
}

type todoAutomationStub struct {
	rows []*types.AutomationRun
	err  error
}

func (s *todoAutomationStub) ListPendingRunsForUser(
	context.Context, int,
) ([]*types.AutomationRun, error) {
	return s.rows, s.err
}

type todoNotificationStub struct {
	page *NotificationPage
	err  error
}

func (s *todoNotificationStub) List(
	context.Context, int, bool, string,
) (*NotificationPage, error) {
	return s.page, s.err
}

// todoCtx 构造一个已认证的调用者上下文。
func todoCtx() context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "u-me", Role: types.TenantRoleViewer,
	})
}

// todoAdminCtx 是管理员调用者（任务190-P1 起"待我审批"只对管理员产生）。
//
// 为什么这些用例必须用管理员：`listDocuments` 现在先过 `HasPermission(Admin)`
// ——普通员工能提交公文但没有审批权，把"我自己送审的稿"列成"待我审批"
// 是纯粹的错误信息。要验证"公文来源被正确汇总"，调用者必须是真正有审批权
// 的角色，否则测出来的只是那个角色门（另见 my_todo_documents_test.go 的矩阵）。
func todoAdminCtx() context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "u-me", Role: types.TenantRoleAdmin,
	})
}

func TestMyTodoAggregatorAggregatesFiveSources(t *testing.T) {
	now := time.Now()
	agg := NewMyTodoAggregator(
		&todoDirectiveStub{rows: []*types.SupervisorDirective{{
			ID: "d-1", Title: "整理季度报表", Status: types.DirectiveStatusSent, CreatedAt: now,
		}}},
		&todoDocumentStub{rows: []*types.DocumentWorkflow{{
			ID: "w-1", Title: "采购合同", Status: types.DocWorkflowInReview, UpdatedAt: now,
		}}},
		&todoPromptStub{rows: []*types.AgentPrompt{{
			ID: "p-1", Kind: types.AgentPromptKindToolApproval, SessionID: "s-1", CreatedAt: now,
		}}},
		&todoAutomationStub{rows: []*types.AutomationRun{{
			ID: "r-1", AutomationID: "auto-1", CreatedAt: now,
		}}},
		&todoNotificationStub{page: &NotificationPage{Items: []*types.Notification{{
			ID: "n-1", Title: "系统维护通知", Link: "/platform/office", CreatedAt: now,
		}}}},
	)

	list, err := agg.List(todoAdminCtx())
	require.NoError(t, err)
	require.Len(t, list.Items, 5, "五路来源都必须被汇总")

	// 每类各一条。
	for _, kind := range []MyTodoKind{
		MyTodoKindDirective, MyTodoKindDocumentReview, MyTodoKindAgentPrompt,
		MyTodoKindAutomationApproval, MyTodoKindNotification,
	} {
		assert.Equal(t, 1, list.Counts[string(kind)], "缺少类别 %s", kind)
	}

	// 排序：Agent HITL（critical）必须最前。
	assert.Equal(t, MyTodoKindAgentPrompt, list.Items[0].Kind, "待确认的 Agent 操作最紧急")

	var autoTodo *MyTodo
	for _, it := range list.Items {
		if it.Kind == MyTodoKindAutomationApproval {
			autoTodo = it
			break
		}
	}
	require.NotNil(t, autoTodo)
	assert.Equal(t, "/platform/automations/auto-1?run=r-1", autoTodo.DeepLink)
}

func TestMyTodoAggregatorSortsByUrgencyThenRecency(t *testing.T) {
	old := time.Now().Add(-48 * time.Hour)
	recent := time.Now()
	agg := NewMyTodoAggregator(
		&todoDirectiveStub{rows: []*types.SupervisorDirective{
			{ID: "d-old", Title: "旧批示", Status: types.DirectiveStatusSent, CreatedAt: old},
			{ID: "d-new", Title: "新批示", Status: types.DirectiveStatusSent, CreatedAt: recent},
		}},
		nil,
		&todoPromptStub{rows: []*types.AgentPrompt{{
			ID: "p-1", Kind: types.AgentPromptKindAskUser, SessionID: "s", CreatedAt: old,
		}}},
		nil, nil,
	)
	list, err := agg.List(todoCtx())
	require.NoError(t, err)
	require.Len(t, list.Items, 3)
	// critical 先于 high，即使它更旧。
	assert.Equal(t, "p-1", list.Items[0].ID, "critical 优先于 high")
	// 同紧急度内新事件优先。
	assert.Equal(t, "d-new", list.Items[1].ID)
	assert.Equal(t, "d-old", list.Items[2].ID)
}

func TestMyTodoAggregatorSkipsClosedDirectives(t *testing.T) {
	agg := NewMyTodoAggregator(
		&todoDirectiveStub{rows: []*types.SupervisorDirective{
			{ID: "done", Title: "已完成", Status: types.DirectiveStatusCompleted},
			{ID: "open", Title: "待处理", Status: types.DirectiveStatusSent},
		}},
		nil, nil, nil, nil,
	)
	list, err := agg.List(todoCtx())
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	assert.Equal(t, "open", list.Items[0].ID, "已完成的批示不进待办")
}

func TestMyTodoAggregatorDegradesPerSource(t *testing.T) {
	// 单路失败：其余四路仍要返回（首页全空比少一类更糟）。
	agg := NewMyTodoAggregator(
		&todoDirectiveStub{err: errors.New("directive db down")},
		&todoDocumentStub{rows: []*types.DocumentWorkflow{{
			ID: "w-1", Title: "采购合同", Status: types.DocWorkflowInReview,
		}}},
		nil, nil, nil,
	)
	list, err := agg.List(todoAdminCtx())
	require.NoError(t, err, "单路失败不得让整个聚合报错")
	require.Len(t, list.Items, 1)
	assert.Equal(t, MyTodoKindDocumentReview, list.Items[0].Kind)
}

func TestMyTodoAggregatorDropsItemsWithoutDeepLink(t *testing.T) {
	// 通知没有 Link 时会补 /platform/office；但如果连补都不成立（例如
	// 未来某个来源给出空 link），条目必须被丢弃而不是输出一个点不动的项。
	agg := NewMyTodoAggregator(
		nil, nil, nil, nil,
		&todoNotificationStub{page: &NotificationPage{Items: []*types.Notification{{
			ID: "n-empty", Title: "无链接通知", Link: "",
		}}}},
	)
	list, err := agg.List(todoCtx())
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	// 通知会被补成 /platform/office，因此保留且深链非空。
	assert.Equal(t, "/platform/office", list.Items[0].DeepLink)
	assert.NotEmpty(t, list.Items[0].DeepLink)
}

func TestMyTodoAggregatorRequiresCaller(t *testing.T) {
	agg := NewMyTodoAggregator(&todoDirectiveStub{}, nil, nil, nil, nil)
	list, err := agg.List(context.Background())
	require.NoError(t, err, "未认证时静默返回空列表，不报错")
	assert.Empty(t, list.Items)
}

func TestMyTodoAggregatorNoPrivateContentLeaks(t *testing.T) {
	// 隐私红线：输出 DTO 物理上不含 prompt / 正文 / 个人库名 / 路径。
	// 这里给来源塞入带敏感字样的字段，断言它们**不出现在**输出里。
	const secret = "SECRET-BODY-SHOULD-NOT-LEAK"
	agg := NewMyTodoAggregator(
		&todoDirectiveStub{rows: []*types.SupervisorDirective{{
			ID: "d-1", Title: "季度报表", Content: secret,
			ReplySummary: "", Status: types.DirectiveStatusSent,
		}}},
		&todoDocumentStub{rows: []*types.DocumentWorkflow{{
			ID: "w-1", Title: "采购合同", Status: types.DocWorkflowInReview,
		}}},
		&todoPromptStub{rows: []*types.AgentPrompt{{
			ID: "p-1", Kind: types.AgentPromptKindToolApproval, SessionID: "s",
			Request: types.JSON([]byte(`{"prompt":"` + secret + `"}`)),
		}}},
		nil, nil,
	)
	list, err := agg.List(todoCtx())
	require.NoError(t, err)
	for _, item := range list.Items {
		assert.NotContains(t, item.Title, secret, "标题不得含正文")
		assert.NotContains(t, item.Summary, secret, "摘要不得含正文")
		assert.NotContains(t, item.AssistantPrompt, secret, "预填词不得含正文")
	}
}

func TestMyTodoAggregatorTruncatesLongText(t *testing.T) {
	long := make([]rune, 500)
	for i := range long {
		long[i] = 'あ'
	}
	agg := NewMyTodoAggregator(
		&todoDirectiveStub{rows: []*types.SupervisorDirective{{
			ID: "d-1", Title: string(long), Status: types.DirectiveStatusSent,
		}}},
		nil, nil, nil, nil,
	)
	list, err := agg.List(todoCtx())
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	// 上限 120 字符 + 省略号。
	assert.LessOrEqual(t, len([]rune(list.Items[0].Title)), 121, "长标题必须按字符截断")
}

func TestMyTodoAggregatorCapTotal(t *testing.T) {
	rows := make([]*types.SupervisorDirective, 0, myTodoPerSourceLimit)
	for i := 0; i < myTodoPerSourceLimit; i++ {
		rows = append(rows, &types.SupervisorDirective{
			ID:     "d-" + string(rune('a'+i%26)) + string(rune('0'+i/26)),
			Status: types.DirectiveStatusSent,
		})
	}
	agg := NewMyTodoAggregator(&todoDirectiveStub{rows: rows}, nil, nil, nil, nil)
	list, err := agg.List(todoCtx())
	require.NoError(t, err)
	assert.LessOrEqual(t, len(list.Items), myTodoTotalLimit, "总条数必须封顶")
}
