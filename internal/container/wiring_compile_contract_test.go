package container

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	chatpipeline "github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
	"github.com/Tencent/WeKnora/internal/config"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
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

func TestContainerBatch1NarrowTargetsShareSingletonAndEnforceBudget(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.BudgetQuota{},
		&types.BudgetAlertEvent{},
		&types.LLMUsage{},
	))

	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "公司根租户", Status: types.DepartmentStatusActive}).Error)
	now := time.Now().UTC()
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
		UserID:      "staff-1",
		ModelID:     "m-chat",
		ModelType:   string(types.ModelTypeKnowledgeQA),
		Scene:       types.SceneChatRAG,
		InputTokens: 1500,
		CreatedAt:   now,
	}).Error)

	c := dig.New()
	require.NoError(t, c.Provide(func() (*gorm.DB, interfaces.LLMUsageRepository) {
		return db, repository.NewLLMUsageRepository(db)
	}))
	require.NoError(t, c.Provide(func(repo interfaces.LLMUsageRepository) (pool.UsageRecorder, service.UsageRecordedHook) {
		rec := service.NewWiredPoolUsageRecorder(repo, 16)
		t.Cleanup(rec.Close)
		return rec, rec
	}))
	require.NoError(t, c.Provide(func(recorder pool.UsageRecorder) (interfaces.ModelService, service.ModelBudgetTarget) {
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
	require.NoError(t, c.Provide(func() (*config.Config, interfaces.SessionRepository, interfaces.MessageRepository, interfaces.KnowledgeBaseService, interfaces.KnowledgeService, interfaces.ChunkService, interfaces.TenantService, *chatpipeline.EventManager, interfaces.AgentService, interfaces.WebSearchStateService, interfaces.WebSearchProviderRepository, interfaces.KBShareService, interfaces.MessageSuggestionRepository, sandbox.Manager, sandbox.TenantSandboxResolver, *service.SessionSandboxPinner, service.WorkspaceSandboxPolicy, service.HostSandboxManager, interfaces.MemoryService, repository.TenantSandboxConfigRepository, repository.TenantSkillRepository, *service.SessionBusyGate, *service.BackgroundWork) {
		return nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, service.HostSandboxManager{}, nil, nil, nil, nil, nil
	}))
	require.NoError(t, c.Provide(service.NewSessionServiceForContainer))

	budgetSvc := service.NewBudgetQuotaService(
		repository.NewBudgetQuotaRepository(db),
		repository.NewTenantRepository(db),
		nil, nil, nil, nil, nil,
	)
	t.Cleanup(func() { _ = budgetSvc.Close() })

	var (
		recorder      pool.UsageRecorder
		recorderHook  service.UsageRecordedHook
		models        interfaces.ModelService
		modelBudget   service.ModelBudgetTarget
		sessions      interfaces.SessionService
		sessionBudget service.SessionBudgetTarget
	)
	require.NoError(t, c.Invoke(func(
		r pool.UsageRecorder,
		rh service.UsageRecordedHook,
		m interfaces.ModelService,
		mb service.ModelBudgetTarget,
		s interfaces.SessionService,
		sb service.SessionBudgetTarget,
	) {
		recorder, recorderHook = r, rh
		models, modelBudget = m, mb
		sessions, sessionBudget = s, sb
	}))

	require.Equal(t, reflect.ValueOf(recorder).Pointer(), reflect.ValueOf(recorderHook).Pointer())
	require.Equal(t, reflect.ValueOf(models).Pointer(), reflect.ValueOf(modelBudget).Pointer())
	require.Equal(t, reflect.ValueOf(sessions).Pointer(), reflect.ValueOf(sessionBudget).Pointer())

	// 通过窄接口装配后，超限租户在 ModelService.GetChatModel 直接触发 429 阻断。
	recorderHook.SetOnRecorded(budgetSvc.RecordUsageDelta)
	modelBudget.SetBudgetService(budgetSvc)
	sessionBudget.SetBudgetService(budgetSvc)

	reqCtx := types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "staff-1"})
	_, err = models.GetChatModel(reqCtx, "m-chat")
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, 429, appErr.HTTPCode)
}
