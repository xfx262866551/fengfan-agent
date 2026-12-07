package service

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// 任务190/A101（R1.3 / D1-4）：统一待办聚合。
//
// 把散落在五个业务域里的「待我处理」一次性汇总到 `GET /api/v1/me/todos`，
// 供首页「我的事」与个人控制台使用。设计要点：
//
//  1. **只读、并行**：五路来源各自只读，互不依赖，并发拉取后再统一排序；
//  2. **严格按权裁剪**：每路都调用既有服务自身的权限方法（它们内部已带
//     RBAC 与租户裁剪），本聚合器**不自行放宽**任何范围；
//  3. **白名单 DTO**：输出物理上不含 prompt / 回答正文 / 个人库名 / 路径，
//     只留 id / kind / urgency / title / summary / created_at / deep_link /
//     assistant_prompt；
//  4. **单路失败不影响整体**：某个来源报错时记一条 WARN 并跳过，不让
//     一个模块的故障清空整个待办列表（首页会因此全空）。
//
// 依赖面全部是**命名窄接口**（任务174 契约：容器零匿名断言）。

// MyTodoKind 是待办类别（前端按它选图标与文案）。
type MyTodoKind string

const (
	// MyTodoKindDirective：收到的未完结批示。
	MyTodoKindDirective MyTodoKind = "directive"
	// MyTodoKindDocumentReview：待我审批的文档工作流。
	MyTodoKindDocumentReview MyTodoKind = "document_review"
	// MyTodoKindAgentPrompt：待我确认的 Agent HITL 操作。
	MyTodoKindAgentPrompt MyTodoKind = "agent_prompt"
	// MyTodoKindAutomationApproval：待我授权的自动化审批。
	MyTodoKindAutomationApproval MyTodoKind = "automation_approval"
	// MyTodoKindWorkflowApproval：待我审批的 S1 可视化 Agent 工作流节点。
	MyTodoKindWorkflowApproval MyTodoKind = "workflow_approval"
	// MyTodoKindNotification：未读站内通知。
	MyTodoKindNotification MyTodoKind = "notification"
)

// MyTodoUrgency 是紧急度（排序主键，数值越小越紧急）。
type MyTodoUrgency string

const (
	// MyTodoUrgencyCritical：需要立刻处理（如待确认的破坏性操作）。
	MyTodoUrgencyCritical MyTodoUrgency = "critical"
	// MyTodoUrgencyHigh：当天应处理（批示、待审公文）。
	MyTodoUrgencyHigh MyTodoUrgency = "high"
	// MyTodoUrgencyNormal：常规（自动化授权、通知）。
	MyTodoUrgencyNormal MyTodoUrgency = "normal"
)

// todoUrgencyRank 把紧急度映射成排序权重（越小越靠前）。
func todoUrgencyRank(u MyTodoUrgency) int {
	switch u {
	case MyTodoUrgencyCritical:
		return 0
	case MyTodoUrgencyHigh:
		return 1
	default:
		return 2
	}
}

// MyTodo 是聚合后的单条待办（**白名单 DTO**）。
//
// 刻意不包含：prompt、回答正文、个人知识库名、文件夹路径、文件名。
// 需要更多细节时前端按 deep_link 跳转到原页面——本接口只负责"让用户知道
// 有这么一件事、有多急、点哪儿、以及可以怎么叫助手去做"。
type MyTodo struct {
	// ID 是来源对象的主键（便于前端去重与就地更新）。
	ID string `json:"id"`
	// Kind 见 MyTodoKind。
	Kind MyTodoKind `json:"kind"`
	// Urgency 见 MyTodoUrgency。
	Urgency MyTodoUrgency `json:"urgency"`
	// Title 是**脱敏短标题**（≤120 字，不含正文）。
	Title string `json:"title"`
	// Summary 是可选的一行补充（同样脱敏、≤200 字）。
	Summary string `json:"summary,omitempty"`
	// CreatedAt 是来源对象的创建时间（RFC3339）；零值表示来源未提供。
	CreatedAt string `json:"created_at,omitempty"`
	// DeepLink 是站内深链（以 `/` 开头的相对路径）。
	DeepLink string `json:"deep_link"`
	// AssistantPrompt 是「让助手处理」时预填到对话里的引导词。
	AssistantPrompt string `json:"assistant_prompt"`
}

// MyTodoList 是聚合响应。
type MyTodoList struct {
	// Items 已按「紧急度 → 创建时间倒序」排好。
	Items []*MyTodo `json:"items"`
	// Counts 是按 Kind 的计数（前端做角标）。
	Counts map[string]int `json:"counts"`
}

// ---------- 五路来源的命名窄接口 ----------

// MyTodoDirectiveSource 提供「我收到的未完结批示」。
type MyTodoDirectiveSource interface {
	Inbox(ctx context.Context, limit int) ([]*types.SupervisorDirective, error)
}

// MyTodoDocumentSource 提供「待我审批的文档工作流」。
type MyTodoDocumentSource interface {
	ListForScope(ctx context.Context, targetTenantID uint64, scopeAll bool, limit int) (
		[]*types.DocumentWorkflow, error)
}

// MyTodoAgentPromptSource 提供「待我确认的 Agent HITL 操作」。
type MyTodoAgentPromptSource interface {
	ListPendingPromptsForUser(ctx context.Context, limit int) ([]*types.AgentPrompt, error)
}

// MyTodoAutomationSource 提供「待我授权的自动化审批」。
type MyTodoAutomationSource interface {
	ListPendingRunsForUser(ctx context.Context, limit int) ([]*types.AutomationRun, error)
}

// MyTodoNotificationSource 提供「未读站内通知」。
type MyTodoNotificationSource interface {
	List(ctx context.Context, limit int, unreadOnly bool, cursor string) (*NotificationPage, error)
}

// MyTodoWorkflowApprovalSource 提供「待我审批的 S1 可视化工作流人工审批节点」。
type MyTodoWorkflowApprovalSource interface {
	ListPendingWorkflowApprovalsForUser(ctx context.Context, limit int) ([]WorkflowWaitingApprovalTodo, error)
}

// MyTodoAggregator 聚合多路待办。
type MyTodoAggregator struct {
	directives        MyTodoDirectiveSource
	documents         MyTodoDocumentSource
	agentPrompts      MyTodoAgentPromptSource
	automations       MyTodoAutomationSource
	workflowApprovals MyTodoWorkflowApprovalSource
	notifications     MyTodoNotificationSource
	now               func() time.Time
}

// myTodoPerSourceLimit 是每路的取数上限。
//
// 首屏只需要"最紧急的若干条"，每路取 50 条足够覆盖排序后的前 20；
// 取全量会把首页变成一个全表扫描接口。
const myTodoPerSourceLimit = 50

// myTodoTotalLimit 是最终返回条数上限。
const myTodoTotalLimit = 30

// NewMyTodoAggregator 构造聚合器（全部依赖 nil 安全：未装配的来源直接跳过）。
func NewMyTodoAggregator(
	directives MyTodoDirectiveSource,
	documents MyTodoDocumentSource,
	agentPrompts MyTodoAgentPromptSource,
	automations MyTodoAutomationSource,
	notifications MyTodoNotificationSource,
) *MyTodoAggregator {
	return &MyTodoAggregator{
		directives:    directives,
		documents:     documents,
		agentPrompts:  agentPrompts,
		automations:   automations,
		notifications: notifications,
		now:           time.Now,
	}
}

// WithWorkflowApprovals 挂载 S1 工作流人工审批节点待办源（保持原五参数构造函数兼容既有测试）。
func (a *MyTodoAggregator) WithWorkflowApprovals(src MyTodoWorkflowApprovalSource) *MyTodoAggregator {
	if a != nil {
		a.workflowApprovals = src
	}
	return a
}

// List 并发拉取五路待办并统一排序。
func (a *MyTodoAggregator) List(ctx context.Context) (*MyTodoList, error) {
	out := &MyTodoList{Items: []*MyTodo{}, Counts: map[string]int{}}
	if a == nil {
		return out, nil
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" {
		// 未认证：返回空列表而不是报错——首页对匿名调用应当静默降级。
		return out, nil
	}

	// 五路并发；每路的结果写进各自的槽位，避免共享 slice 加锁。
	type result struct {
		kind  MyTodoKind
		items []*MyTodo
		err   error
	}
	type sourceTask struct {
		kind MyTodoKind
		fn   func() ([]*MyTodo, error)
	}
	tasks := []sourceTask{
		{MyTodoKindDirective, func() ([]*MyTodo, error) { return a.listDirectives(ctx) }},
		{MyTodoKindDocumentReview, func() ([]*MyTodo, error) { return a.listDocuments(ctx) }},
		{MyTodoKindAgentPrompt, func() ([]*MyTodo, error) { return a.listAgentPrompts(ctx) }},
		{MyTodoKindAutomationApproval, func() ([]*MyTodo, error) { return a.listAutomations(ctx) }},
		{MyTodoKindWorkflowApproval, func() ([]*MyTodo, error) { return a.listWorkflowApprovals(ctx) }},
		{MyTodoKindNotification, func() ([]*MyTodo, error) { return a.listNotifications(ctx) }},
	}

	ch := make(chan result, len(tasks))
	for _, tk := range tasks {
		tk := tk
		go func() {
			items, err := tk.fn()
			ch <- result{kind: tk.kind, items: items, err: err}
		}()
	}

	// 必须在**固定次数**的接收之后才返回：任何一条路径提前 return 就会
	// 留下仍在跑的 goroutine，向已无接收者的 channel 写入会永久阻塞（泄漏）。
	for i := 0; i < len(tasks); i++ {
		res := <-ch
		if res.err != nil {
			// 单路失败只降级，不清空整页（首页全空比少一类更糟）。
			logger.Warnf(ctx, "my todos: source %s failed: %v", res.kind, res.err)
			continue
		}
		for _, item := range res.items {
			if item == nil || item.DeepLink == "" {
				// 没有站内深链的条目对用户无意义（点了没反应），直接丢。
				continue
			}
			out.Items = append(out.Items, item)
			out.Counts[string(item.Kind)]++
		}
	}

	sortMyTodos(out.Items)
	if len(out.Items) > myTodoTotalLimit {
		out.Items = out.Items[:myTodoTotalLimit]
	}
	return out, nil
}

// sortMyTodos 按「紧急度 → 创建时间倒序」排序。
//
// 同一紧急度内新事件优先：用户对"刚刚发生"的敏感度高于"积压很久"。
func sortMyTodos(items []*MyTodo) {
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := todoUrgencyRank(items[i].Urgency), todoUrgencyRank(items[j].Urgency)
		if ri != rj {
			return ri < rj
		}
		// createdAt 缺失的排后面（用零值比较即可：空串 < 任何 RFC3339）。
		return items[i].CreatedAt > items[j].CreatedAt
	})
}

// ---------- 各路实现 ----------

// listDirectives：「我收到的未完结批示」。
func (a *MyTodoAggregator) listDirectives(ctx context.Context) ([]*MyTodo, error) {
	if a.directives == nil {
		return nil, nil
	}
	rows, err := a.directives.Inbox(ctx, myTodoPerSourceLimit)
	if err != nil {
		return nil, err
	}
	out := make([]*MyTodo, 0, len(rows))
	for _, row := range rows {
		if row == nil || !isDirectiveOpen(row.Status) {
			continue
		}
		out = append(out, &MyTodo{
			ID:      row.ID,
			Kind:    MyTodoKindDirective,
			Urgency: MyTodoUrgencyHigh,
			// 标题只用批示的短标题/类型，绝不带正文。
			Title:           truncateMyTodoRunes(firstNonEmptyStr(row.Title, "上级批示"), 120),
			Summary:         truncateMyTodoRunes(row.ReplySummary, 200),
			CreatedAt:       formatTodoTime(row.CreatedAt),
			DeepLink:        "/platform/my-collaboration?directive_id=" + urlQueryEscape(row.ID),
			AssistantPrompt: "帮我看一下这条批示需要我做什么：" + truncateMyTodoRunes(firstNonEmptyStr(row.Title, row.ID), 60),
		})
	}
	return out, nil
}

// isDirectiveOpen 判断批示是否仍待收件人本人处理（PROD-P2-07：已回复/已完成/执行失败均移出收件人待办）。
func isDirectiveOpen(status types.DirectiveStatus) bool {
	switch status {
	case types.DirectiveStatusCompleted, types.DirectiveStatusReplied, types.DirectiveStatusFailed:
		return false
	default:
		return true
	}
}

// listDocuments：「待我审批的文档工作流」。
//
// 三重收口（任务190/A101 复核返工 190-P1）：
//
//  1. **只有管理员才有"待我审批"这件事**。普通员工能提交公文，但没有审批权——
//     原来无条件查询会把"我自己送审的稿"当成"待我审批"，是纯粹的错误信息；
//  2. **scopeAll = true**：公司根租户的 Owner/Admin 要能聚合本公司下属部门
//     子租户的待审稿（与 `DocumentWorkflowService.Review` 的
//     `reviewScopes` 口径一致）。传 false 只能看到调用者自己租户，
//     总公司管理员会漏掉所有部门稿件；
//  3. **过滤掉自己写的稿**：`Review` 里明确"作者不能批准自己的稿子"，
//     把自审稿放进待办等于给出一个点进去必然 403 的入口。
func (a *MyTodoAggregator) listDocuments(ctx context.Context) ([]*MyTodo, error) {
	if a.documents == nil {
		return nil, nil
	}
	caller := types.CallerFromContext(ctx)
	// 职责分离：无审批权者（普通员工/贡献者/viewer）不产生"待我审批"。
	if !caller.Role.HasPermission(types.TenantRoleAdmin) &&
		!types.IsSystemAdminFromContext(ctx) {
		return nil, nil
	}
	rows, err := a.documents.ListForScope(ctx, caller.TenantID, true, myTodoPerSourceLimit)
	if err != nil {
		return nil, err
	}
	out := make([]*MyTodo, 0, len(rows))
	for _, row := range rows {
		if row == nil || row.Status != types.DocWorkflowInReview {
			continue
		}
		// 自己的稿子自己批不了（Review 会 403），不进待办。
		if row.OwnerUserID != "" && row.OwnerUserID == caller.UserID {
			continue
		}
		out = append(out, &MyTodo{
			ID:              row.ID,
			Kind:            MyTodoKindDocumentReview,
			Urgency:         MyTodoUrgencyHigh,
			Title:           truncateMyTodoRunes(firstNonEmptyStr(row.Title, "待审公文"), 120),
			CreatedAt:       formatTodoTime(row.UpdatedAt),
			DeepLink:        "/platform/document-workflows?workflow_id=" + urlQueryEscape(row.ID),
			AssistantPrompt: "帮我看一下这份待审公文： " + truncateMyTodoRunes(firstNonEmptyStr(row.Title, row.ID), 60),
		})
	}
	return out, nil
}

// listAgentPrompts：「待我确认的 Agent HITL 操作」。
func (a *MyTodoAggregator) listAgentPrompts(ctx context.Context) ([]*MyTodo, error) {
	if a.agentPrompts == nil {
		return nil, nil
	}
	rows, err := a.agentPrompts.ListPendingPromptsForUser(ctx, myTodoPerSourceLimit)
	if err != nil {
		return nil, err
	}
	out := make([]*MyTodo, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		// 待确认的 Agent 操作多与写操作/高危动作相关 → 最高紧急度。
		out = append(out, &MyTodo{
			ID:              row.ID,
			Kind:            MyTodoKindAgentPrompt,
			Urgency:         MyTodoUrgencyCritical,
			Title:           truncateMyTodoRunes(agentPromptTitle(row.Kind), 120),
			CreatedAt:       formatTodoTime(row.CreatedAt),
			DeepLink:        "/platform/chat/" + urlQueryEscape(row.SessionID) + "?prompt_id=" + urlQueryEscape(row.ID),
			AssistantPrompt: "我有一个待确认的操作，帮我判断要不要继续",
		})
	}
	return out, nil
}

// agentPromptTitle 把 prompt kind 映射成人话标题（不含请求正文）。
func agentPromptTitle(kind string) string {
	switch kind {
	case types.AgentPromptKindToolApproval:
		return "有一个工具调用等待我确认"
	case types.AgentPromptKindMCPOAuth:
		return "有一个 MCP 授权等待我完成"
	case types.AgentPromptKindAskUser:
		return "助手有一个问题等待我回答"
	default:
		return "有一个助手操作等待我确认"
	}
}

// listAutomations：「待我授权的自动化审批」。
func (a *MyTodoAggregator) listAutomations(ctx context.Context) ([]*MyTodo, error) {
	if a.automations == nil {
		return nil, nil
	}
	rows, err := a.automations.ListPendingRunsForUser(ctx, myTodoPerSourceLimit)
	if err != nil {
		return nil, err
	}
	out := make([]*MyTodo, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		deepLink := "/platform/automations/" + url.PathEscape(row.AutomationID) + "?run=" + url.QueryEscape(row.ID)
		if strings.TrimSpace(row.AutomationID) == "" {
			deepLink = "/platform/automations?run=" + url.QueryEscape(row.ID)
		}
		out = append(out, &MyTodo{
			ID:              row.ID,
			Kind:            MyTodoKindAutomationApproval,
			Urgency:         MyTodoUrgencyNormal,
			Title:           "有一个自动化运行等待我授权",
			CreatedAt:       formatTodoTime(row.CreatedAt),
			DeepLink:        deepLink,
			AssistantPrompt: "帮我看看这个自动化运行为什么需要我授权",
		})
	}
	return out, nil
}

// listNotifications：「未读站内通知」。
func (a *MyTodoAggregator) listNotifications(ctx context.Context) ([]*MyTodo, error) {
	if a.notifications == nil {
		return nil, nil
	}
	page, err := a.notifications.List(ctx, myTodoPerSourceLimit, true, "")
	if err != nil {
		return nil, err
	}
	if page == nil {
		return nil, nil
	}
	out := make([]*MyTodo, 0, len(page.Items))
	for _, row := range page.Items {
		if row == nil || row.ReadAt != nil {
			continue
		}
		link := strings.TrimSpace(row.Link)
		if link == "" {
			// 通知没有深链时给一个站内兜底（保证 MyTodo.DeepLink 非空）。
			link = "/platform/office"
		}
		out = append(out, &MyTodo{
			ID:        row.ID,
			Kind:      MyTodoKindNotification,
			Urgency:   MyTodoUrgencyNormal,
			Title:     truncateMyTodoRunes(firstNonEmptyStr(row.Title, "未读通知"), 120),
			Summary:   truncateMyTodoRunes(row.Body, 200),
			CreatedAt: formatTodoTime(row.CreatedAt),
			DeepLink:  link,
			// 通知本身可能已含摘要，预填词保持泛化，避免把正文带进对话。
			AssistantPrompt: "帮我看看这条通知需要我做什么",
		})
	}
	return out, nil
}

func (a *MyTodoAggregator) listWorkflowApprovals(ctx context.Context) ([]*MyTodo, error) {
	if a.workflowApprovals == nil {
		return nil, nil
	}
	rows, err := a.workflowApprovals.ListPendingWorkflowApprovalsForUser(ctx, myTodoPerSourceLimit)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	out := make([]*MyTodo, 0, len(rows))
	for _, row := range rows {
		if row.ExecutionID == "" || row.WorkflowID == "" || row.RunID == "" {
			continue
		}
		summary := ""
		if strings.TrimSpace(row.NodeLabel) != "" {
			summary = "审批节点：" + strings.TrimSpace(row.NodeLabel)
		}
		out = append(out, &MyTodo{
			ID:              row.ExecutionID,
			Kind:            MyTodoKindWorkflowApproval,
			Urgency:         MyTodoUrgencyHigh,
			Title:           truncateMyTodoRunes(firstNonEmptyStr(row.Title, "工作流人工审批待处理"), 120),
			Summary:         truncateMyTodoRunes(summary, 200),
			CreatedAt:       formatTodoTime(row.CreatedAt),
			DeepLink:        "/platform/workflows?id=" + row.WorkflowID + "&run_id=" + row.RunID,
			AssistantPrompt: "帮我查看这条待审批的工作流运行状态",
		})
	}
	return out, nil
}

// ---------- 小工具 ----------

// truncateRunes 按**字符**截断（不是字节），避免中文被切成半个字。
func truncateMyTodoRunes(s string, limit int) string {
	s = strings.TrimSpace(s)
	if limit <= 0 || s == "" {
		return s
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}

// formatTodoTime 把时间格式化为 RFC3339（零值返回空串）。
func formatTodoTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
