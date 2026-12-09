package container

import (
	"context"
	"database/sql"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	chatpipeline "github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
	"github.com/Tencent/WeKnora/internal/application/service/sandboxalloc"
	"github.com/Tencent/WeKnora/internal/browserskill"
	"github.com/Tencent/WeKnora/internal/config"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/im/approvalcard"
	"github.com/Tencent/WeKnora/internal/mcp"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/models/utils/ollama"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// containerSourceFiles parses container.go plus the module_*.go files that
// BuildContainer was split into (P3-03), so the AST contracts keep exactly
// their original coverage of the dependency wiring code.
func containerSourceFiles(t *testing.T) (*token.FileSet, []*ast.File) {
	t.Helper()
	modules, err := filepath.Glob("module_*.go")
	require.NoError(t, err)
	paths := append([]string{"container.go"}, modules...)
	fset := token.NewFileSet()
	var files []*ast.File
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		require.NoError(t, err)
		files = append(files, f)
	}
	require.Len(t, files, 8, "expected container.go plus 7 module_*.go sources")
	return fset, files
}

// TestContainerHasZeroAnonymousInterfaceTypeAssertions 用 AST 永久锁死容器装配代码不再回流
// `x.(interface{ ... })` 匿名接口类型断言（任务 174）。
func TestContainerHasZeroAnonymousInterfaceTypeAssertions(t *testing.T) {
	fset, files := containerSourceFiles(t)

	var violations []string
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			ta, ok := n.(*ast.TypeAssertExpr)
			if !ok || ta.Type == nil {
				return true
			}
			if _, isAnonIface := ta.Type.(*ast.InterfaceType); isAnonIface {
				pos := fset.Position(ta.Pos())
				violations = append(violations, pos.String())
			}
			return true
		})
	}

	require.Empty(t, violations, "container sources must not use anonymous interface type assertions")
}

// TestContainerWiresMemberOrgRootResolver prevents the notifier from being
// installed without the company scope needed to deliver its broadcast.
func TestContainerWiresMemberOrgRootResolver(t *testing.T) {
	_, files := containerSourceFiles(t)
	calls := 0
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if ok && selector.Sel.Name == "SetCompanyRootTenantResolver" {
				calls++
			}
			return true
		})
	}
	require.Equal(t, 1, calls, "container must inject the member notifier's company-root resolver")
}

type stubOrgEnabledSettingsForWiring struct {
	interfaces.SystemSettingService
}

func (s *stubOrgEnabledSettingsForWiring) GetBool(_ context.Context, key, _ string, def bool) bool {
	if key == types.OrgStructureSettingKey {
		return true
	}
	return def
}

type recordingApprovalSender struct {
	mu        sync.Mutex
	cards     []string
	fallbacks []string
}

func (r *recordingApprovalSender) SendInteractiveCard(
	_ context.Context, ch string, _ types.IMApprovalCardSpec, _ map[string]any,
) error {
	r.mu.Lock()
	r.cards = append(r.cards, ch)
	r.mu.Unlock()
	return nil
}

func (r *recordingApprovalSender) SendPlainTextFallback(
	_ context.Context, ch string, _ types.IMApprovalCardSpec, _ string,
) error {
	r.mu.Lock()
	r.fallbacks = append(r.fallbacks, ch)
	r.mu.Unlock()
	return nil
}

func TestContainerNarrowTargetsShareSingletonInstances(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:t174_wiring_contract?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.TenantMember{},
		&types.User{},
		&types.DepartmentJoinRequest{},
		&types.IMApprovalCard{},
		&types.BudgetQuota{},
		&types.BudgetAlertEvent{},
		&types.LLMUsage{},
	))

	rootID := uint64(1)
	now := time.Now().UTC()
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "公司根租户", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{
		ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive,
	}).Error)
	require.NoError(t, db.Create(&types.User{
		ID: "new-staff", Username: "新员工", Email: "new-staff@fengfan.local", PasswordHash: "x", TenantID: 1, IsActive: true,
	}).Error)
	require.NoError(t, db.Create(&types.BudgetQuota{
		ID:                "q-block-company",
		RootTenantID:      1,
		ScopeType:         string(types.BudgetScopeCompany),
		ScopeID:           "1",
		MonthlyTokenLimit: 1000,
		OverLimitAction:   string(types.BudgetActionBlock),
		Enabled:           true,
		CreatedByUserID:   "admin",
		CreatedAt:         now,
		UpdatedAt:         now,
	}).Error)
	require.NoError(t, db.Create(&types.LLMUsage{
		ID:          "u-over-limit",
		TenantID:    1,
		UserID:      "new-staff",
		ModelID:     "m-chat",
		ModelType:   string(types.ModelTypeKnowledgeQA),
		Scene:       types.SceneChatRAG,
		InputTokens: 1500,
		// 预算按「自然月」统计，且 monthWindowFor 用**本地时区**取月窗。这条用量
		// 行必须落在本地时区的当月：直接用 now（UTC）在跨月那一刻会落到上月末，
		// 当月用量为 0、阻断不触发，测试随之走到未装配的仓库并 panic。
		// 取「本地当月 1 日 01:00」，既在月窗内也不贴边界。
		CreatedAt: time.Date(now.Local().Year(), now.Local().Month(), 1, 1, 0, 0, 0, time.Local),
	}).Error)

	c := dig.New()
	require.NoError(t, c.Provide(func() (
		*gorm.DB,
		*config.Config,
		interfaces.LLMUsageRepository,
		interfaces.TenantRepository,
		interfaces.UserRepository,
		interfaces.AuthTokenRepository,
		interfaces.TenantMemberRepository,
		interfaces.SystemSettingService,
		interfaces.AuditLogService,
		service.PersonalKBProvisioner,
		interfaces.TenantService,
		interfaces.TenantMemberService,
		repository.DocumentWorkflowRepository,
		service.MarketingBrandSearcher,
	) {
		tRepo := repository.NewTenantRepository(db)
		mRepo := repository.NewTenantMemberRepository(db)
		tSvc := service.NewTenantService(tRepo, nil, nil)
		mSvc := service.NewTenantMemberService(mRepo, nil, nil, nil)
		return db,
			nil,
			repository.NewLLMUsageRepository(db),
			tRepo,
			repository.NewUserRepository(db),
			repository.NewAuthTokenRepository(db),
			mRepo,
			&stubOrgEnabledSettingsForWiring{},
			nil,
			nil,
			tSvc,
			mSvc,
			repository.NewDocumentWorkflowRepository(db),
			nil
	}))
	require.NoError(t, c.Provide(func(repo interfaces.LLMUsageRepository) (pool.UsageRecorder, service.UsageRecordedHook) {
		rec := service.NewWiredPoolUsageRecorder(repo, 16)
		t.Cleanup(rec.Close)
		return rec, rec
	}))
	require.NoError(t, c.Provide(func(recorder pool.UsageRecorder) (interfaces.ModelService, service.ModelBudgetTarget, service.ModelPricingTarget) {
		var (
			repo      interfaces.ModelRepository
			kbRepo    interfaces.KnowledgeBaseRepository
			agentRepo interfaces.CustomAgentRepository
			ollamaSvc *ollama.OllamaService
			pooler    embedding.EmbedderPooler
			tenants   interfaces.TenantService
			health    pool.HealthStore
			alerter   pool.Alerter
		)
		return service.NewModelServiceWithHealthForContainer(
			repo, kbRepo, agentRepo, ollamaSvc, pooler, tenants, health, recorder, alerter,
		)
	}))
	require.NoError(t, c.Provide(func() (
		interfaces.KnowledgeBaseService,
		interfaces.KnowledgeService,
		interfaces.FileService,
		interfaces.ChunkService,
		interfaces.MCPServiceService,
		*mcp.MCPManager,
		*event.EventBus,
		interfaces.WebSearchService,
		*sql.DB,
		interfaces.WikiPageService,
		interfaces.MessageService,
		interfaces.MemoryService,
		interfaces.StorageBackendResolver,
		approval.MCPApproval,
		sandbox.Manager,
		sandbox.TenantSandboxResolver,
		*service.SessionSandboxPinner,
		service.WorkspaceSandboxPolicy,
		service.HostSandboxManager,
		*browserskill.Manager,
		interfaces.RetrieveGraphRepository,
		*service.BackgroundWork,
		*service.ShellJobService,
		*operations.HandlerDispatcher,
		interfaces.CustomAgentService,
		*service.AgentCollaboration,
	) {
		return nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, service.HostSandboxManager{}, nil, nil, nil, nil, nil, nil, nil
	}))
	require.NoError(t, c.Provide(func() (
		interfaces.SessionRepository,
		interfaces.MessageRepository,
		*chatpipeline.EventManager,
		interfaces.WebSearchStateService,
		interfaces.WebSearchProviderRepository,
		interfaces.KBShareService,
		interfaces.MessageSuggestionRepository,
		repository.TenantSandboxConfigRepository,
		repository.TenantSkillRepository,
		*service.SessionBusyGate,
	) {
		return nil, nil, nil, nil, nil, nil, nil, nil, nil, nil
	}))
	require.NoError(t, c.Provide(service.NewUserServiceForContainer))
	require.NoError(t, c.Provide(service.NewAgentServiceForContainer))
	require.NoError(t, c.Provide(service.NewSessionServiceForContainer))
	require.NoError(t, c.Provide(service.NewOrgStructureServiceForContainer))
	require.NoError(t, c.Provide(service.NewKBBorrowServiceForContainer))
	require.NoError(t, c.Provide(service.NewDocumentWorkflowServiceForContainer))
	require.NoError(t, c.Provide(func(
		models interfaces.ModelService, audit interfaces.AuditLogService, brand service.MarketingBrandSearcher,
	) (service.MarketingService, service.WiredMarketingService) {
		svc := service.NewWiredMarketingService(models, audit, brand)
		return svc, svc
	}))

	budgetSvc := service.NewBudgetQuotaService(
		repository.NewBudgetQuotaRepository(db),
		repository.NewTenantRepository(db),
		nil, nil, nil, nil, nil,
	)
	t.Cleanup(func() { _ = budgetSvc.Close() })

	var (
		recorder       pool.UsageRecorder
		recorderHook   service.UsageRecordedHook
		models         interfaces.ModelService
		modelBudget    service.ModelBudgetTarget
		modelPricing   service.ModelPricingTarget
		marketing      service.MarketingService
		marketingWired service.WiredMarketingService
		users          interfaces.UserService
		userReleaser   service.UserSandboxReleaserTarget
		agents         interfaces.AgentService
		agentSecrets   service.AgentSecretHandlesTarget
		sessions       interfaces.SessionService
		sessionBudget  service.SessionBudgetTarget
		sessionCleaner service.SessionWorkspaceCleanerTarget
		orgSvc         interfaces.OrgStructureService
		orgCards       service.OrgApprovalCardTarget
		borrowSvc      interfaces.KBBorrowService
		borrowCards    service.BorrowApprovalCardTarget
		borrowSettler  service.GrantExpirySettler
		docSvc         service.DocumentWorkflowService
		docWiring      service.DocWorkflowWiringTarget
		userRepo       interfaces.UserRepository
		tenantRepo     interfaces.TenantRepository
		memberSvc      interfaces.TenantMemberService
	)

	require.NoError(t, c.Invoke(func(
		r pool.UsageRecorder,
		rh service.UsageRecordedHook,
		m interfaces.ModelService,
		mb service.ModelBudgetTarget,
		mp service.ModelPricingTarget,
		mk service.MarketingService,
		mkw service.WiredMarketingService,
		u interfaces.UserService,
		ur service.UserSandboxReleaserTarget,
		a interfaces.AgentService,
		as service.AgentSecretHandlesTarget,
		s interfaces.SessionService,
		sb service.SessionBudgetTarget,
		sc service.SessionWorkspaceCleanerTarget,
		o interfaces.OrgStructureService,
		oc service.OrgApprovalCardTarget,
		b interfaces.KBBorrowService,
		bc service.BorrowApprovalCardTarget,
		bs service.GrantExpirySettler,
		d service.DocumentWorkflowService,
		dw service.DocWorkflowWiringTarget,
		uRepo interfaces.UserRepository,
		tRepo interfaces.TenantRepository,
		mSvc interfaces.TenantMemberService,
	) {
		recorder, recorderHook = r, rh
		models, modelBudget, modelPricing = m, mb, mp
		marketing, marketingWired = mk, mkw
		users, userReleaser = u, ur
		agents, agentSecrets = a, as
		sessions, sessionBudget, sessionCleaner = s, sb, sc
		orgSvc, orgCards = o, oc
		borrowSvc, borrowCards, borrowSettler = b, bc, bs
		docSvc, docWiring = d, dw
		userRepo, tenantRepo, memberSvc = uRepo, tRepo, mSvc
	}))

	// 1) 所有窄接口必须与主接口指向同一个底层实例。
	for _, pair := range []struct {
		name string
		a, b any
	}{
		{"recorder", recorder, recorderHook},
		{"modelBudget", models, modelBudget},
		{"modelPricing", models, modelPricing},
		{"marketing", marketing, marketingWired},
		{"userReleaser", users, userReleaser},
		{"agentSecrets", agents, agentSecrets},
		{"sessionBudget", sessions, sessionBudget},
		{"sessionCleaner", sessions, sessionCleaner},
		{"orgCards", orgSvc, orgCards},
		{"borrowCards", borrowSvc, borrowCards},
		{"borrowSettler", borrowSvc, borrowSettler},
		{"docWiring", docSvc, docWiring},
	} {
		require.Equal(t, reflect.ValueOf(pair.a).Pointer(), reflect.ValueOf(pair.b).Pointer(), pair.name)
	}

	// 2) 通过窄接口完成回填与装配。
	modelPricing.SetPricingSource(models)
	marketingWired.SetMetering(recorder)
	marketingWired.SetImagePoolSupport(nil, nil, nil, nil, nil)
	userReleaser.WithSandboxReleaser((*sandboxalloc.WorkspaceCleaner)(nil))
	agentSecrets.SetSecretHandles((tools.SecretHandles)(nil))
	sessionCleaner.WithWorkspaceCleaner((*sandboxalloc.WorkspaceCleaner)(nil))

	// 3) 批 1 预算阻断实效：超限租户直接 429 拦截。
	recorderHook.SetOnRecorded(budgetSvc.RecordUsageDelta)
	modelBudget.SetBudgetService(budgetSvc)
	sessionBudget.SetBudgetService(budgetSvc)
	// 真实请求路径上这个租户键由认证中间件写入；这里直接构造 ctx 必须一并补上，
	// 否则 modelScopeTenantID 的 MustTenantIDFromContext 会 panic。
	reqCtx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	reqCtx = types.WithCaller(reqCtx, types.Caller{TenantID: 1, UserID: "new-staff"})
	_, err = models.GetChatModel(reqCtx, "m-chat")
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, 429, appErr.HTTPCode)

	// 4) 批 2 IM 审批卡片分发器实效：经 OrgApprovalCardTarget 挂载后，发起入部申请真实触发卡片下发。
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", "wiring-secret")
	sender := &recordingApprovalSender{}
	cardSvc := service.NewIMApprovalCardService(
		db, repository.NewIMApprovalCardRepository(db), nil, userRepo, tenantRepo, memberSvc, orgSvc, borrowSvc, docSvc, nil,
	).WithSecretResolver(func(_ context.Context, ch string) (approvalcard.ApprovalChannelSecrets, error) {
		if ch == types.IMApprovalChannelDingTalk {
			return approvalcard.ApprovalChannelSecrets{DingTalkSecret: "wiring-secret"}, nil
		}
		return approvalcard.ApprovalChannelSecrets{}, nil
	}).WithCardSender(sender)
	orgCards.SetApprovalCardDispatcher(cardSvc)
	borrowCards.SetApprovalCardDispatcher(cardSvc)
	docWiring.SetUserRepository(userRepo)
	docWiring.SetApprovalCardDispatcher(cardSvc)

	_, err = orgSvc.CreateJoinRequest(reqCtx, types.Caller{TenantID: 1, UserID: "new-staff"}, 11, "加入研发部")
	require.NoError(t, err)
	cardSvc.WaitDeliveries()
	sender.mu.Lock()
	cards := append([]string(nil), sender.cards...)
	sender.mu.Unlock()
	require.Equal(t, []string{types.IMApprovalChannelDingTalk}, cards)
}
