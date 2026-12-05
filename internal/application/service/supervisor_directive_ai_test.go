package service

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务194/A105：AI 数字员工工位指令的全套 `-race` 集成测试。
//
// 真实 SQLite + 真实 SupervisorDirectiveRepository + 真实 OfficeAITargetValidator +
// 真实 TeamPresenceAggregator + 真实 OfficeAISeatReaderDB + 真实 RealDirectiveAIExecutor。

type testDirectiveSessionLauncher struct {
	mu             sync.Mutex
	createdCaller  []types.Caller
	qaCaller       []types.Caller
	createdSession []*types.Session
	qaBlock        chan struct{}
	qaDone         chan struct{}
	qaErr          error
	finalAnswer    string
}

func (l *testDirectiveSessionLauncher) CreateSession(ctx context.Context, session *types.Session) (*types.Session, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.createdCaller = append(l.createdCaller, types.CallerFromContext(ctx))
	cp := *session
	l.createdSession = append(l.createdSession, &cp)
	return &cp, nil
}

func (l *testDirectiveSessionLauncher) AgentQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	l.mu.Lock()
	l.qaCaller = append(l.qaCaller, types.CallerFromContext(ctx))
	block := l.qaBlock
	done := l.qaDone
	qaErr := l.qaErr
	ans := l.finalAnswer
	l.mu.Unlock()

	if block != nil {
		<-block
	}
	if qaErr == nil && bus != nil {
		_ = bus.Emit(ctx, event.Event{
			Type: event.EventAgentComplete,
			Data: event.AgentCompleteData{
				MessageID:   req.AssistantMessageID,
				FinalAnswer: ans,
			},
		})
	}
	if done != nil {
		close(done)
	}
	return qaErr
}

type testDirectiveMessageStore struct {
	mu      sync.Mutex
	created []*types.Message
	updated []*types.Message
}

func (m *testDirectiveMessageStore) CreateMessage(_ context.Context, msg *types.Message) (*types.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *msg
	if cp.ID == "" {
		cp.ID = "msg-" + strconvUint(uint64(len(m.created)+1))
	}
	m.created = append(m.created, &cp)
	return &cp, nil
}

func (m *testDirectiveMessageStore) UpdateMessage(_ context.Context, msg *types.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *msg
	m.updated = append(m.updated, &cp)
	return nil
}

type aiDirectiveTestEnv struct {
	db       *gorm.DB
	svc      *SupervisorDirectiveService
	presence *TeamPresenceAggregator
	audit    *directiveAuditRecorder
	sessions *testDirectiveSessionLauncher
	messages *testDirectiveMessageStore
}

func newAIDirectiveTestEnv(t *testing.T) *aiDirectiveTestEnv {
	t.Helper()
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "ai_directives.db")),
		&gorm.Config{Logger: gormlogger.Discard},
	)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.SupervisorDirective{},
		&types.DirectiveEvent{},
		&types.CustomAgent{},
		&types.Automation{},
		&types.AutomationRun{},
		&types.AgentTrajectory{},
	))

	rootID := uint64(1)
	for _, tenant := range []*types.Tenant{
		{ID: 1, Name: "风帆科技", Status: types.DepartmentStatusActive},
		{ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive},
		{ID: 12, Name: "市场部", ParentID: &rootID, Status: types.DepartmentStatusActive},
		{ID: 13, Name: "停用部", ParentID: &rootID, Status: types.DepartmentStatusDisabled},
	} {
		require.NoError(t, db.Create(tenant).Error)
	}

	// 部门共享 AI 工位与各类负对照目标。
	for _, ag := range []*types.CustomAgent{
		{ID: "ag-rd-shared", TenantID: 11, Name: "研发助手", Visibility: types.AgentVisibilityDepartment, IsBuiltin: false, OfficeSeatEnabled: true},
		{ID: "ag-rd-private", TenantID: 11, Name: "个人私有助手", Visibility: types.AgentVisibilityPrivate, IsBuiltin: false, OfficeSeatEnabled: true},
		{ID: "ag-rd-noseat", TenantID: 11, Name: "未启工位助手", Visibility: types.AgentVisibilityDepartment, IsBuiltin: false, OfficeSeatEnabled: false},
		{ID: "ag-mkt-shared", TenantID: 12, Name: "市场助手", Visibility: types.AgentVisibilityDepartment, IsBuiltin: false, OfficeSeatEnabled: true},
		{ID: "ag-disabled-dept", TenantID: 13, Name: "停用部助手", Visibility: types.AgentVisibilityDepartment, IsBuiltin: false, OfficeSeatEnabled: true},
	} {
		require.NoError(t, db.Create(ag).Error)
	}
	for _, au := range []*types.Automation{
		{ID: "auto-rd-on", TenantID: 11, Name: "研发日报", Enabled: true, OfficeSeatEnabled: true, OwnerUserID: "u-dept-admin"},
		{ID: "auto-rd-off", TenantID: 11, Name: "停用自动化", Enabled: false, OfficeSeatEnabled: true, OwnerUserID: "u-dept-admin"},
		{ID: "auto-mkt-on", TenantID: 12, Name: "市场日报", Enabled: true, OfficeSeatEnabled: true, OwnerUserID: "u-mkt-admin"},
	} {
		wantDisabled := !au.Enabled
		require.NoError(t, db.Create(au).Error)
		if wantDisabled {
			// GORM 对 default:true 的 bool 零值会省略列并在 Create 内回写内存字段，需先记录再显式落库为 false。
			require.NoError(t, db.Model(&types.Automation{}).Where("id = ?", au.ID).Update("enabled", false).Error)
		}
	}

	tenants := &directiveTenantStub{
		root: &types.Tenant{ID: 1, Name: "风帆科技", Status: types.DepartmentStatusActive},
		byID: map[uint64]*types.Tenant{
			1:  {ID: 1, Name: "风帆科技", Status: types.DepartmentStatusActive},
			11: {ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive},
			12: {ID: 12, Name: "市场部", ParentID: &rootID, Status: types.DepartmentStatusActive},
			13: {ID: 13, Name: "停用部", ParentID: &rootID, Status: types.DepartmentStatusDisabled},
		},
	}
	presence := NewTeamPresenceAggregatorForContainer()
	audit := &directiveAuditRecorder{}
	sessions := &testDirectiveSessionLauncher{finalAnswer: "真实 AI 产出结果"}
	messages := &testDirectiveMessageStore{}
	executor := &RealDirectiveAIExecutor{
		db:       db,
		sessions: sessions,
		messages: messages,
		now:      time.Now,
	}

	svc := &SupervisorDirectiveService{
		repo:              repository.NewSupervisorDirectiveRepository(db),
		tenants:           tenants,
		presence:          presence,
		audit:             audit,
		now:               time.Now,
		onlineChecker:     presence,
		aiTargetValidator: NewOfficeAITargetValidator(db),
		aiExecutor:        executor,
	}
	return &aiDirectiveTestEnv{
		db: db, svc: svc, presence: presence, audit: audit, sessions: sessions, messages: messages,
	}
}

func aiCallerCtx(tenantID uint64, userID string, role types.TenantRole) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: role,
	})
	return types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: userID})
}

// 用例 1：普通员工（viewer）本部门发令 + 在线本人确认 + 真实执行器以发起人身份创建会话并推进至 completed。
func TestAIDirectiveEmployeeSendOnlineConfirmAndRealExecutorIdentity(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	env.sessions.qaDone = make(chan struct{})
	lisiCtx := aiCallerCtx(11, "u-lisi", types.TenantRoleViewer)

	created, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		Title:          "整理本周研发进展",
		Content:        "请按模块汇总本周提交",
	})
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusPendingConfirmation, created.Status)
	assert.Equal(t, types.DirectiveTypeInstruct, created.DirectiveType)
	assert.Equal(t, uint64(11), created.TargetDeptTenantID)
	assert.Equal(t, "u-lisi", created.SenderUserID)

	// 发起人在线确认。
	env.presence.TouchUserActivity(11, "u-lisi")
	confirmed, err := env.svc.ConfirmAIDirective(lisiCtx, created.ID)
	require.NoError(t, err)
	assert.NotEmpty(t, confirmed.ExecutionSessionID)
	assert.Equal(t, types.DirectiveStatusExecuting, confirmed.Status)

	// 等待异步 AgentQA 完成并触发 CompleteAIDirective 回调。
	select {
	case <-env.sessions.qaDone:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for AgentQA goroutine")
	}

	// 轮询 DB 至终态 completed。
	require.Eventually(t, func() bool {
		row, getErr := env.svc.repo.GetDirective(context.Background(), created.ID)
		return getErr == nil && row != nil && row.Status == types.DirectiveStatusCompleted
	}, 2*time.Second, 20*time.Millisecond)

	// 校验真实执行器全程以发起人本人（u-lisi / viewer / tenant 11）身份运行，绝不提权。
	env.sessions.mu.Lock()
	require.Len(t, env.sessions.createdCaller, 1)
	assert.Equal(t, "u-lisi", env.sessions.createdCaller[0].UserID)
	assert.Equal(t, types.TenantRoleViewer, env.sessions.createdCaller[0].Role)
	assert.Equal(t, uint64(11), env.sessions.createdCaller[0].TenantID)
	require.Len(t, env.sessions.qaCaller, 1)
	assert.Equal(t, "u-lisi", env.sessions.qaCaller[0].UserID)
	env.sessions.mu.Unlock()

	// 校验落库消息满足 Postgres VARCHAR(36) 约束且携带共享智能体归属。
	env.messages.mu.Lock()
	require.Len(t, env.messages.created, 2)
	for _, m := range env.messages.created {
		assert.NotEmpty(t, m.RequestID)
		assert.LessOrEqual(t, len(m.RequestID), 36, "messages.request_id 不得超过 Postgres VARCHAR(36)")
	}
	assert.Equal(t, "ag-rd-shared", env.messages.created[1].AgentID)
	assert.Equal(t, uint64(11), env.messages.created[1].AgentTenantID)
	env.messages.mu.Unlock()

	// 校验真人 advance 路径无法触碰 AI 指令。
	_, err = env.svc.Complete(lisiCtx, created.ID)
	assert.ErrorIs(t, err, types.ErrDirectiveStateConflict)
}

// 用例 2：公司根管理员向子公司部门（tenant 11）共享 AI 工位发令。
func TestAIDirectiveCompanyAdminCanTargetDepartmentSeat(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	adminCtx := aiCallerCtx(1, "u-root-owner", types.TenantRoleOwner)

	row, err := env.svc.CreateAIDirective(adminCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		DirectiveType:  types.DirectiveTypeAssign,
		Title:          "跨部门总控发令",
		Content:        "请输出研发部月度风险清单",
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(11), row.TargetDeptTenantID)
	assert.Equal(t, types.DirectiveStatusPendingConfirmation, row.Status)
}

// 用例 3：他人（含公司根管理员与同部门管理员）代确认 → 403 + 审计 + 零执行。
func TestAIDirectiveNonSenderConfirmRejected(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	lisiCtx := aiCallerCtx(11, "u-lisi", types.TenantRoleViewer)
	created, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		Title:          "待确认指令",
		Content:        "只有我自己能确认",
	})
	require.NoError(t, err)

	// 即使管理员与部门管理员都在线，代确认也必须 403。
	env.presence.TouchUserActivity(1, "u-root-owner")
	env.presence.TouchUserActivity(11, "u-dept-admin")
	for _, ctx := range []context.Context{
		aiCallerCtx(1, "u-root-owner", types.TenantRoleOwner),
		aiCallerCtx(11, "u-dept-admin", types.TenantRoleAdmin),
	} {
		_, err = env.svc.ConfirmAIDirective(ctx, created.ID)
		assert.ErrorIs(t, err, types.ErrDirectiveConfirmForbidden)
	}

	// 指令仍挂在 pending_confirmation，且执行器 0 调用。
	stored, err := env.svc.repo.GetDirective(context.Background(), created.ID)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusPendingConfirmation, stored.Status)
	assert.Empty(t, stored.ExecutionSessionID)
	assert.Contains(t, env.audit.actions(), string(types.AuditActionAccessDenied))
	env.sessions.mu.Lock()
	assert.Empty(t, env.sessions.createdSession)
	env.sessions.mu.Unlock()
}

// 用例 4：发起人离线确认 → ErrDirectiveSenderOffline（409）+ 保持 pending_confirmation + 零执行。
func TestAIDirectiveOfflineSenderConfirmSuspended(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	lisiCtx := aiCallerCtx(11, "u-lisi", types.TenantRoleViewer)
	created, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		Title:          "离线测试",
		Content:        "不在线绝不能静默执行",
	})
	require.NoError(t, err)

	// 刻意不调 TouchUserActivity 也不建 SSE 订阅。
	_, err = env.svc.ConfirmAIDirective(lisiCtx, created.ID)
	assert.ErrorIs(t, err, types.ErrDirectiveSenderOffline)

	// 即使存在活跃记录，API Key 或自动化代理（ActingVia 非空）亦不得静默代确认。
	env.presence.TouchUserActivity(11, "u-lisi")
	apiKeyCtx := types.WithPrincipal(
		types.WithCaller(context.Background(), types.Caller{TenantID: 11, UserID: "u-lisi", Role: types.TenantRoleViewer}),
		types.Principal{Type: types.PrincipalAPITenant, ID: "key-1"},
	)
	_, err = env.svc.ConfirmAIDirective(apiKeyCtx, created.ID)
	assert.ErrorIs(t, err, types.ErrDirectiveSenderOffline)

	delegatedCtx := types.WithPrincipal(
		types.WithCaller(context.Background(), types.Caller{TenantID: 11, UserID: "u-lisi", Role: types.TenantRoleViewer}),
		types.Principal{Type: types.PrincipalWebUser, ID: "u-lisi", ActingVia: "automation:auto-rd-on"},
	)
	_, err = env.svc.ConfirmAIDirective(delegatedCtx, created.ID)
	assert.ErrorIs(t, err, types.ErrDirectiveSenderOffline)

	stored, err := env.svc.repo.GetDirective(context.Background(), created.ID)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusPendingConfirmation, stored.Status)
	env.sessions.mu.Lock()
	assert.Empty(t, env.sessions.createdSession)
	env.sessions.mu.Unlock()
}

// 用例 5：跨部门 AI / private 智能体 / 未启用工位 / 停用部门 / 停用自动化发令 → 全部 403 + 审计。
func TestAIDirectiveTargetValidationRejectsCrossDeptPrivateDisabled(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	lisiCtx := aiCallerCtx(11, "u-lisi", types.TenantRoleViewer)

	deniedCases := []struct {
		name string
		kind types.DirectiveTargetKind
		id   string
	}{
		{"cross_dept_agent", types.DirectiveTargetAIAgent, "ag-mkt-shared"},
		{"private_agent", types.DirectiveTargetAIAgent, "ag-rd-private"},
		{"seat_disabled_agent", types.DirectiveTargetAIAgent, "ag-rd-noseat"},
		{"disabled_dept_agent", types.DirectiveTargetAIAgent, "ag-disabled-dept"},
		{"cross_dept_automation", types.DirectiveTargetAIAutomation, "auto-mkt-on"},
		{"disabled_automation", types.DirectiveTargetAIAutomation, "auto-rd-off"},
	}

	for _, tc := range deniedCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
				TargetKind:     tc.kind,
				TargetEntityID: tc.id,
				Title:          "越权测试",
				Content:        "不应放行",
			})
			require.Error(t, err, "%s 必须被拒绝", tc.name)
			assert.Contains(t, env.audit.actions(), string(types.AuditActionAccessDenied))
		})
	}
}

type countingAIExecutor struct {
	calls atomic.Int32
}

func (c *countingAIExecutor) ExecuteAIDirective(
	_ context.Context, _ *types.SupervisorDirective, _ string, _ DirectiveAICompleteFunc,
) (string, error) {
	n := c.calls.Add(1)
	return "sess-cas-" + strconvUint(uint64(n)), nil
}

// 用例 6：并发双确认 CAS 幂等抢占——恰好 1 成功、1 冲突、执行器严格只调 1 次。
func TestAIDirectiveConcurrentDoubleConfirmRunsOnce(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	counter := &countingAIExecutor{}
	env.svc.WithDirectiveAIExecutor(counter)

	lisiCtx := aiCallerCtx(11, "u-lisi", types.TenantRoleViewer)
	created, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		Title:          "并发双确认",
		Content:        "只能触发一次执行",
	})
	require.NoError(t, err)
	env.presence.TouchUserActivity(11, "u-lisi")

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, errs[idx] = env.svc.ConfirmAIDirective(lisiCtx, created.ID)
		}(i)
	}
	close(start)
	wg.Wait()

	var okCount, conflictCount int
	for _, e := range errs {
		if e == nil {
			okCount++
		} else if errors.Is(e, types.ErrDirectiveStateConflict) {
			conflictCount++
		} else {
			t.Fatalf("unexpected error: %v", e)
		}
	}
	assert.Equal(t, 1, okCount, "并发双确认只能有 1 次成功")
	assert.Equal(t, 1, conflictCount, "另 1 次必须返回状态冲突")
	assert.Equal(t, int32(1), counter.calls.Load(), "AI 执行器必须严格只被调用 1 次")
}

// 用例 7：办公室态势/SSE 与台账/导出/事件流水零原文隐私隔离。
func TestAIDirectivePrivacyIsolationInPresenceLedgerExportEvents(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	// 让 AgentQA 阻塞在 executing 期间，以便验证运行中态势快照白名单。
	env.sessions.qaBlock = make(chan struct{})
	env.sessions.qaDone = make(chan struct{})

	secretPrompt := "SECRET-PROMPT-DO-NOT-LEAK"
	secretPath := `D:\secret\payroll.xlsx`
	lisiCtx := aiCallerCtx(11, "u-lisi", types.TenantRoleViewer)
	adminCtx := aiCallerCtx(1, "u-root-owner", types.TenantRoleOwner)

	created, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		Title:          "季度汇总任务",
		Content:        secretPrompt + " " + secretPath,
	})
	require.NoError(t, err)
	env.presence.TouchUserActivity(11, "u-lisi")

	confirmed, err := env.svc.ConfirmAIDirective(lisiCtx, created.ID)
	require.NoError(t, err)
	sessionID := confirmed.ExecutionSessionID
	require.NotEmpty(t, sessionID)

	// ① 办公室 Presence 快照：AI 工位显示为执行中，且整份 JSON 零原文/零路径/零会话 ID 泄露。
	officeSvc, _, _, _, _ := officeHarness(t)
	officeSvc.WithOfficeAISeatReader(NewOfficeAISeatReaderForContainer(env.db))
	scope, err := officeSvc.ResolveScope(adminCtx, 1, 11)
	require.NoError(t, err)
	snap, err := officeSvc.Presence(adminCtx, scope)
	require.NoError(t, err)
	snapRaw, err := json.Marshal(snap)
	require.NoError(t, err)
	snapStr := string(snapRaw)
	assert.NotContains(t, snapStr, secretPrompt)
	assert.NotContains(t, snapStr, secretPath)
	assert.NotContains(t, snapStr, sessionID)

	var foundSeat *types.PresenceItem
	for _, it := range snap.Items {
		if it.AIEntityID == "ag-rd-shared" {
			foundSeat = it
			break
		}
	}
	require.NotNil(t, foundSeat, "研发共享 AI 工位应出现在态势快照")
	assert.Equal(t, types.OfficeStatusDrafting, foundSeat.Status)
	assert.Equal(t, types.OfficeOnlineWorking, foundSeat.OnlineState)
	assert.Equal(t, "正在执行确认指令", foundSeat.TopicLabel)

	// 放行 AgentQA 完成执行。
	close(env.sessions.qaBlock)
	<-env.sessions.qaDone
	require.Eventually(t, func() bool {
		r, getErr := env.svc.repo.GetDirective(context.Background(), created.ID)
		return getErr == nil && r != nil && r.Status == types.DirectiveStatusCompleted
	}, 2*time.Second, 20*time.Millisecond)

	// ② 非发起人管理员查台账 & 导出（CSV/JSONL）& 事件流水：只见状态与目标，零正文/零会话 ID。
	adminRows, _, err := env.svc.ListDirectives(adminCtx, types.DirectiveListQuery{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
	})
	require.NoError(t, err)
	require.Len(t, adminRows, 1)
	assert.Equal(t, types.DirectiveStatusCompleted, adminRows[0].Status)
	assert.Empty(t, adminRows[0].Content)
	assert.Empty(t, adminRows[0].ReplySummary)
	assert.Empty(t, adminRows[0].ExecutionSessionID)

	exportedCSV, err := env.svc.ExportDirectives(adminCtx, types.DirectiveListQuery{
		TargetKind: types.DirectiveTargetAIAgent,
	}, true)
	require.NoError(t, err)
	require.Len(t, exportedCSV, 1)
	assert.Equal(t, "ai_agent:ag-rd-shared", exportedCSV[0].Target)
	assert.Empty(t, exportedCSV[0].Content)
	expRaw, _ := json.Marshal(exportedCSV)
	assert.NotContains(t, string(expRaw), secretPrompt)
	assert.NotContains(t, string(expRaw), secretPath)
	assert.NotContains(t, string(expRaw), sessionID)

	events, err := env.svc.ListEvents(adminCtx, created.ID)
	require.NoError(t, err)
	evRaw, _ := json.Marshal(events)
	assert.NotContains(t, string(evRaw), secretPrompt)
	assert.NotContains(t, string(evRaw), secretPath)

	// ③ 发起人本人查自己发出的 AI 指令：可见自己的正文与 execution_session_id。
	ownRows, _, err := env.svc.ListDirectives(lisiCtx, types.DirectiveListQuery{
		SenderUserID:   "u-lisi",
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
	})
	require.NoError(t, err)
	require.Len(t, ownRows, 1)
	assert.Contains(t, ownRows[0].Content, secretPrompt)
	assert.Equal(t, sessionID, ownRows[0].ExecutionSessionID)
}

func TestAIDirectiveTTLReaperExpiresPendingAndExecuting(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	lisiCtx := aiCallerCtx(11, "u-lisi", types.TenantRoleViewer)
	adminCtx := aiCallerCtx(11, "u-dept-admin", types.TenantRoleAdmin)

	baseNow := time.Now().UTC()

	// 1) Stale pending_confirmation (>24h)
	stalePending, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		Title:          "超时未确认标题",
		Content:        "超时未确认正文-不可篡改",
	})
	require.NoError(t, err)
	require.NoError(t, env.db.Table("supervisor_directives").
		Where("id = ?", stalePending.ID).
		Update("updated_at", baseNow.Add(-25*time.Hour)).Error)

	// 2) Stale executing (>30m)
	staleExec, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		Title:          "超时卡死标题",
		Content:        "超时卡死正文-不可篡改",
	})
	require.NoError(t, err)
	require.NoError(t, env.db.Table("supervisor_directives").
		Where("id = ?", staleExec.ID).
		Updates(map[string]any{
			"status":     string(types.DirectiveStatusExecuting),
			"updated_at": baseNow.Add(-35 * time.Minute),
		}).Error)

	// 3) Fresh pending_confirmation (5m old -> must NOT be reaped)
	freshPending, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		Title:          "新鲜待确认",
		Content:        "不应被回收",
	})
	require.NoError(t, err)

	reaped := env.svc.ReapExpiredAIDirectives(context.Background(), baseNow)
	assert.Equal(t, 2, reaped)

	// Idempotent second pass reaps 0.
	assert.Equal(t, 0, env.svc.ReapExpiredAIDirectives(context.Background(), baseNow))

	r1, err := env.svc.repo.GetDirective(context.Background(), stalePending.ID)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusFailed, r1.Status)
	assert.Equal(t, "超时未确认标题", r1.Title)
	assert.Equal(t, "超时未确认正文-不可篡改", r1.Content)
	ev1, err := env.svc.ListEvents(adminCtx, stalePending.ID)
	require.NoError(t, err)
	assert.Equal(t, "ai_confirmation_timeout", ev1[len(ev1)-1].Note)

	r2, err := env.svc.repo.GetDirective(context.Background(), staleExec.ID)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusFailed, r2.Status)
	assert.Equal(t, "超时卡死正文-不可篡改", r2.Content)
	ev2, err := env.svc.ListEvents(adminCtx, staleExec.ID)
	require.NoError(t, err)
	assert.Equal(t, "ai_execution_timeout", ev2[len(ev2)-1].Note)

	r3, err := env.svc.repo.GetDirective(context.Background(), freshPending.ID)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusPendingConfirmation, r3.Status)
}

func TestLifecycleClosesActiveHumanAndAIDirectives(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	lisiCtx := aiCallerCtx(11, "u-lisi", types.TenantRoleViewer)

	aiPending, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAgent,
		TargetEntityID: "ag-rd-shared",
		Title:          "离职前AI指令",
		Content:        "离职前AI正文",
	})
	require.NoError(t, err)

	sentAt := time.Now().UTC()
	humanRow := &types.SupervisorDirective{
		ID:                 "dir-human-lisi-1",
		CompanyTenantID:    1,
		SenderUserID:       "u-dept-admin",
		SenderRole:         string(types.TenantRoleAdmin),
		TargetUserID:       "u-lisi",
		TargetDeptTenantID: 11,
		DirectiveType:      types.DirectiveTypeUrge,
		Title:              "请交接研发文档",
		Content:            "本周五前完成交接",
		Status:             types.DirectiveStatusDelivered,
		TargetKind:         types.DirectiveTargetHuman,
		SentAt:             sentAt,
		CreatedAt:          sentAt,
		UpdatedAt:          sentAt,
	}
	require.NoError(t, env.svc.repo.CreateDirective(context.Background(), humanRow))

	cntBefore, err := env.svc.CountPendingForUser(context.Background(), "u-lisi")
	require.NoError(t, err)
	assert.Equal(t, 1, cntBefore)

	now := time.Now().UTC()
	require.NoError(t, env.db.Transaction(func(tx *gorm.DB) error {
		return closeActiveDirectivesOnLifecycle(tx, []uint64{11}, "u-lisi", now, "member offboarded")
	}))

	cntAfter, err := env.svc.CountPendingForUser(context.Background(), "u-lisi")
	require.NoError(t, err)
	assert.Equal(t, 0, cntAfter, "offboarded user must have 0 pending directives")

	gotAI, err := env.svc.repo.GetDirective(context.Background(), aiPending.ID)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusFailed, gotAI.Status)
	assert.Equal(t, "离职前AI正文", gotAI.Content)

	gotHuman, err := env.svc.repo.GetDirective(context.Background(), humanRow.ID)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusCompleted, gotHuman.Status)
	assert.Equal(t, "本周五前完成交接", gotHuman.Content)
	assert.Contains(t, gotHuman.ReplySummary, "member offboarded")
}

func TestAIAutomationDirectiveExecutesAsSenderNotOwnerAndDefaultLedgerIncludesOwnAI(t *testing.T) {
	env := newAIDirectiveTestEnv(t)
	env.sessions.qaDone = make(chan struct{})
	lisiCtx := aiCallerCtx(11, "u-lisi", types.TenantRoleViewer)
	adminCtx := aiCallerCtx(11, "u-dept-admin", types.TenantRoleAdmin)

	// auto-rd-on is owned by u-dept-admin, while u-lisi (viewer) sends & confirms the directive.
	created, err := env.svc.CreateAIDirective(lisiCtx, types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetAIAutomation,
		TargetEntityID: "auto-rd-on",
		Title:          "按指令汇总今日异常单",
		Content:        "AUTOMATION_SECRET_BODY_ONLY_FOR_LISI",
	})
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusPendingConfirmation, created.Status)

	env.presence.TouchUserActivity(11, "u-lisi")
	confirmed, err := env.svc.ConfirmAIDirective(lisiCtx, created.ID)
	require.NoError(t, err)
	assert.NotEmpty(t, confirmed.ExecutionSessionID)

	select {
	case <-env.sessions.qaDone:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for automation directive AgentQA")
	}

	require.Eventually(t, func() bool {
		r, gErr := env.svc.repo.GetDirective(context.Background(), created.ID)
		return gErr == nil && r != nil && r.Status == types.DirectiveStatusCompleted
	}, 2*time.Second, 20*time.Millisecond)

	// 1) Must execute strictly as u-lisi (viewer), NEVER escalating to u-dept-admin (automation owner).
	env.sessions.mu.Lock()
	require.NotEmpty(t, env.sessions.createdSession)
	lastSess := env.sessions.createdSession[len(env.sessions.createdSession)-1]
	lastCaller := env.sessions.qaCaller[len(env.sessions.qaCaller)-1]
	env.sessions.mu.Unlock()
	assert.Equal(t, "u-lisi", lastSess.UserID)
	assert.Equal(t, "u-lisi", lastCaller.UserID)
	assert.Equal(t, types.TenantRoleViewer, lastCaller.Role)

	// 2) Directive content must be included in user message, and hidden from non-sender admin.
	env.messages.mu.Lock()
	require.NotEmpty(t, env.messages.created)
	assert.Contains(t, env.messages.created[0].Content, "AUTOMATION_SECRET_BODY_ONLY_FOR_LISI")
	env.messages.mu.Unlock()

	adminRows, _, err := env.svc.ListDirectives(adminCtx, types.DirectiveListQuery{
		TargetKind:     types.DirectiveTargetAIAutomation,
		TargetEntityID: "auto-rd-on",
	})
	require.NoError(t, err)
	require.Len(t, adminRows, 1)
	assert.Empty(t, adminRows[0].Content)
	assert.Empty(t, adminRows[0].ExecutionSessionID)

	// 3) Employee opening default ledger (no filters) sees both human directives to them AND their own AI directives.
	defaultRows, _, err := env.svc.ListDirectives(lisiCtx, types.DirectiveListQuery{})
	require.NoError(t, err)
	require.Len(t, defaultRows, 1)
	assert.Equal(t, created.ID, defaultRows[0].ID)
	assert.Contains(t, defaultRows[0].Content, "AUTOMATION_SECRET_BODY_ONLY_FOR_LISI")
}
