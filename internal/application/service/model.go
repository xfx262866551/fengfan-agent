package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models"
	"github.com/Tencent/WeKnora/internal/models/asr"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/metering"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/models/providers"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/models/utils/ollama"
	"github.com/Tencent/WeKnora/internal/models/vlm"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
)

// ErrModelNotFound is returned when a model cannot be found in the repository
var ErrModelNotFound = errors.New("model not found")

// modelService implements the model service interface
type modelService struct {
	repo          interfaces.ModelRepository
	kbRepo        interfaces.KnowledgeBaseRepository
	agentRepo     interfaces.CustomAgentRepository
	ollamaService *ollama.OllamaService
	pooler        embedding.EmbedderPooler
	tenantService interfaces.TenantService
	// pools 解析「同类多供应商容灾池」（任务148）。nil = 未装配（单测/旧装配），
	// 全部走单模型路径，行为与升级前完全一致。
	pools *chatPoolResolver
	// meteringSink 是任务149 的全链路计量出口：Embedding / Rerank / VLM / ASR
	// 在构造处套装饰器上报（与聊天池共用同一个异步 recorder）。
	// nil = 不计量（单测/旧装配），行为与改动前一致。
	meteringSink  metering.Sink
	budgetMu      sync.RWMutex
	budgetService *BudgetQuotaService
	gateway       *ModelGateway
	memberLookup  CompanyRootMemberLookup
}

// NewModelService creates a new model service instance
//
// poolRepos 是任务148 的容灾池仓储，用变长参数接收以便既有单测（6 参数调用）
// 零改动。省略或传 nil 时 modelService 完全不看池，行为与升级前一致。
func NewModelService(repo interfaces.ModelRepository,
	kbRepo interfaces.KnowledgeBaseRepository,
	agentRepo interfaces.CustomAgentRepository,
	ollamaService *ollama.OllamaService,
	pooler embedding.EmbedderPooler,
	tenantService interfaces.TenantService,
	poolRepos ...repository.ModelPoolRepository,
) interfaces.ModelService {
	return NewModelServiceWithHealth(
		repo, kbRepo, agentRepo, ollamaService, pooler, tenantService, nil, nil, nil, poolRepos...)
}

// NewModelServiceWithHealth 与 NewModelService 相同，但允许注入共享的
// 健康状态存储（任务148：池管理面与发送路径必须看到同一份冷却状态）。
func NewModelServiceWithHealth(repo interfaces.ModelRepository,
	kbRepo interfaces.KnowledgeBaseRepository,
	agentRepo interfaces.CustomAgentRepository,
	ollamaService *ollama.OllamaService,
	pooler embedding.EmbedderPooler,
	tenantService interfaces.TenantService,
	health pool.HealthStore,
	recorder pool.UsageRecorder,
	alerter pool.Alerter,
	poolRepos ...repository.ModelPoolRepository,
) interfaces.ModelService {
	return newModelServiceWithHealth(
		repo, kbRepo, agentRepo, ollamaService, pooler, tenantService, health, recorder, alerter, poolRepos...,
	)
}

func newModelServiceWithHealth(repo interfaces.ModelRepository,
	kbRepo interfaces.KnowledgeBaseRepository,
	agentRepo interfaces.CustomAgentRepository,
	ollamaService *ollama.OllamaService,
	pooler embedding.EmbedderPooler,
	tenantService interfaces.TenantService,
	health pool.HealthStore,
	recorder pool.UsageRecorder,
	alerter pool.Alerter,
	poolRepos ...repository.ModelPoolRepository,
) *modelService {
	svc := &modelService{
		repo:          repo,
		kbRepo:        kbRepo,
		agentRepo:     agentRepo,
		ollamaService: ollamaService,
		pooler:        pooler,
		tenantService: tenantService,
	}
	// 任务149：非聊天模型（Embedding / Rerank / VLM / ASR）与聊天池共用同一个
	// 异步 recorder。在这里一次性取出来，后面每个 Get*Model 都用它套装饰器。
	if recorder != nil {
		svc.meteringSink = recorder
	}
	if len(poolRepos) > 0 && poolRepos[0] != nil {
		// 冷却状态必须与池管理接口共用同一份——否则「切备发生了但面板显示
		// 全绿」，管理员看不到真实健康态（真机实测抓到）。
		// recorder 是池内下沉计量的主通道：必须由池自己上报真实成员，
		// 否则调用方只能拿到 pool:<id>（任务148 铁律 2）。
		svc.pools = newChatPoolResolver(poolRepos[0], repo, recorder, func(cfg *chat.ChatConfig) (chat.Chat, error) {
			return chat.NewChat(cfg, ollamaService)
		}, health, alerter)
		svc.pools.setFactories(ollamaService, pooler, svc.resolveWeKnoraCloudCredentials)
	}
	return svc
}

// SetPricingSource 把本服务自身注册为池计量 recorder 的单价源。
//
// 为什么用回填而不是构造参数：recorder 需要 ModelService 查单价，而 ModelService
// 又需要 recorder 来归因——直接注入会成环。构造完成后再回填即可。
func (s *modelService) SetPricingSource(src PricingSource) {
	if s == nil {
		return
	}
	if s.pools != nil {
		if r, ok := s.pools.recorder.(*poolUsageRecorder); ok {
			r.WithPricingSource(src)
		}
	}
	if r, ok := s.meteringSink.(*poolUsageRecorder); ok {
		r.WithPricingSource(src)
	}
}

// SetBudgetService attaches FinOps BudgetQuotaService for ModelGateway pre-flight governance.
// Does not mutate an externally shared gateway installed via SetModelGateway.
func (s *modelService) SetBudgetService(b *BudgetQuotaService) {
	if s == nil {
		return
	}
	s.budgetMu.Lock()
	s.budgetService = b
	if b != nil {
		s.gateway = NewModelGateway(b, nil)
	} else {
		s.gateway = nil
	}
	s.budgetMu.Unlock()
}

// SetModelGateway injects a shared ModelGateway (Arch #5). Passing nil detaches governance.
func (s *modelService) SetModelGateway(g *ModelGateway) {
	if s == nil {
		return
	}
	s.budgetMu.Lock()
	s.gateway = g
	if g != nil {
		s.budgetService = g.BudgetService()
	} else {
		s.budgetService = nil
	}
	s.budgetMu.Unlock()
}

func (s *modelService) getModelGateway() *ModelGateway {
	if s == nil {
		return nil
	}
	s.budgetMu.RLock()
	g := s.gateway
	b := s.budgetService
	s.budgetMu.RUnlock()
	if g != nil {
		return g
	}
	if b != nil {
		return NewModelGateway(b, nil)
	}
	return nil
}

// modelScopeTenantID returns the tenant that owns company-wide model rows
// (PRD 7.2-52 / design D11): the company root tenant. Falls back to the
// active tenant when no root exists yet (single-tenant/legacy deployments).
func (s *modelService) modelScopeTenantID(ctx context.Context) uint64 {
	tenantID := types.MustTenantIDFromContext(ctx)
	if s.tenantService != nil {
		if root, err := s.tenantService.GetCompanyRootTenant(ctx); err == nil && root != nil {
			return root.ID
		}
	}
	return tenantID
}

// requireCompanyModelWrite ensures model configuration is only mutated from
// the company root tenant (or by a platform system administrator). A
// department/ordinary tenant gets a 403 instead of silently writing a
// tenant-scoped model row that nobody else can see (A64②).
// WithModelServiceMemberLookup attaches a root-membership lookup for unit tests
// where BudgetQuotaService / OrgStructureService are not wired.
func WithModelServiceMemberLookup(svc interfaces.ModelService, members CompanyRootMemberLookup) {
	if impl, ok := svc.(*modelService); ok && impl != nil {
		impl.budgetMu.Lock()
		impl.memberLookup = members
		impl.budgetMu.Unlock()
	}
}

func (s *modelService) resolveMemberLookup() CompanyRootMemberLookup {
	if s == nil {
		return nil
	}
	s.budgetMu.RLock()
	ml := s.memberLookup
	g := s.gateway
	b := s.budgetService
	s.budgetMu.RUnlock()
	if ml != nil {
		return ml
	}
	if g != nil {
		if gb := g.BudgetService(); gb != nil && gb.members != nil {
			return gb.members
		}
	}
	if b != nil && b.members != nil {
		return b.members
	}
	return LookupCompanyRootMemberReader(s.tenantService)
}

func (s *modelService) requireCompanyModelWrite(ctx context.Context) (uint64, error) {
	isSysAdmin := types.IsSystemAdminFromContext(ctx)
	current, hasCurrent := types.TenantIDFromContext(ctx)
	if !hasCurrent {
		current = types.CallerFromContext(ctx).TenantID
	}
	if s.tenantService == nil {
		if !hasCurrent && !isSysAdmin {
			current = types.MustTenantIDFromContext(ctx)
		}
		return current, nil
	}
	root, err := s.tenantService.GetCompanyRootTenant(ctx)
	if err != nil {
		return 0, err
	}
	if root == nil {
		if !hasCurrent && !isSysAdmin {
			current = types.MustTenantIDFromContext(ctx)
		}
		return current, nil
	}
	if current == root.ID || isSysAdmin {
		return root.ID, nil
	}
	if ok, err := hasActiveCompanyRootAdminMembership(ctx, s.resolveMemberLookup(), contextActorUserID(ctx), root.ID); err != nil {
		return 0, err
	} else if ok {
		return root.ID, nil
	}
	return 0, apperrors.NewForbiddenError("仅公司管理员可配置模型；请联系管理员")
}

// companyTenantIDs returns the company root plus all of its departments.
// Used by the model-deletion usage check so a model referenced by a
// department KB/agent is not deleted just because the root tenant has no
// direct references.
func (s *modelService) companyTenantIDs(ctx context.Context, rootID uint64) []uint64 {
	ids := []uint64{rootID}
	if s.tenantService == nil || rootID == 0 {
		return ids
	}
	tenants, err := s.tenantService.ListTenants(ctx)
	if err != nil {
		logger.Warnf(ctx, "list tenants for model usage check failed: %v", err)
		return ids
	}
	for _, t := range tenants {
		if t == nil || t.ID == rootID || t.ParentID == nil || *t.ParentID != rootID {
			continue
		}
		ids = append(ids, t.ID)
	}
	return ids
}

// decryptAppSecret 解密 AppSecret（如果为空或 cryptoSvc 为空则原样返回）
func (s *modelService) decryptAppSecret(encrypted string) string {
	if encrypted == "" {
		return encrypted
	}
	if key := utils.GetAESKey(); key != nil {
		if encrypted, err := utils.DecryptAESGCM(encrypted, key); err == nil {
			return encrypted
		}
	}
	return encrypted
}

// resolveWeKnoraCloudCredentials 为 WeKnoraCloud 厂商模型补全 AppID/AppSecret。
// 当模型自身参数中未存储凭证时，自动从空间配置中获取（SaveCredentials 保存的凭证）。
func (s *modelService) resolveWeKnoraCloudCredentials(ctx context.Context, params *types.ModelParameters) (appID, appSecret string) {
	appID = params.AppID
	appSecret = s.decryptAppSecret(params.AppSecret)

	if params.Provider != providers.WeKnoraCloudID {
		return
	}
	if appID != "" && appSecret != "" {
		return
	}

	if s.tenantService == nil {
		return
	}
	creds := s.tenantService.GetWeKnoraCloudCredentials(ctx)
	if creds == nil {
		return
	}
	if appID == "" {
		appID = creds.AppID
	}
	if appSecret == "" {
		appSecret = creds.AppSecret
	}
	return
}

// modelNameConflict returns the active model in the same company tenant with
// the same type and the same name, case-insensitive (任务84/A67：同租户 +
// 同类型 + 同名唯一，方案 A). excludeID skips the row being renamed. Names are
// compared trimmed: a name is a human-facing identifier, not a byte-exact key.
// The repo's List already filters soft-deleted rows, so a deleted model never
// blocks recreating the same name (unique index WHERE deleted_at IS NULL).
func (s *modelService) modelNameConflict(
	ctx context.Context, tenantID uint64, modelType types.ModelType, name, excludeID string,
) (*types.Model, error) {
	target := strings.ToLower(strings.TrimSpace(name))
	if target == "" {
		return nil, nil
	}
	models, err := s.repo.List(ctx, tenantID, modelType, "")
	if err != nil {
		return nil, err
	}
	for _, m := range models {
		if m == nil || (excludeID != "" && m.ID == excludeID) {
			continue
		}
		if strings.ToLower(strings.TrimSpace(m.Name)) == target {
			return m, nil
		}
	}
	return nil, nil
}

// modelNameConflictError is the readable 409 the UI can surface directly
// (acceptance ⑧: a readable message, never a 500 from the unique index).
func modelNameConflictError(conflict *types.Model) error {
	return apperrors.NewConflictError(fmt.Sprintf(
		"同类型下已存在名为「%s」的模型，请直接编辑已有模型或改名后再创建", conflict.Name))
}

// CreateModel creates a new model in the repository
// For local models, it initiates an asynchronous download process
// Remote models are immediately set to active status
func (s *modelService) CreateModel(ctx context.Context, model *types.Model) error {
	// PRD 7.2-52 / A64：模型是公司级配置，只允许公司管理员在根租户写。
	tenantID, err := s.requireCompanyModelWrite(ctx)
	if err != nil {
		return err
	}
	model.TenantID = tenantID
	logger.Infof(ctx, "Creating model: %s, type: %s, source: %s", model.Name, model.Type, model.Source)

	// 任务84/A67：同租户+同类型+同名唯一（大小写不敏感）。内置模型
	// （managed_by_yaml）同样参与约束——用户看到重复名字就是问题
	// （任务50 §3.2 决策：一律挡，无论来源）。
	if conflict, err := s.modelNameConflict(ctx, tenantID, model.Type, model.Name, ""); err != nil {
		return err
	} else if conflict != nil {
		return modelNameConflictError(conflict)
	}

	// Handle remote models (e.g., OpenAI, Azure)
	if model.Source == types.ModelSourceRemote {
		logger.Info(ctx, "Remote model detected, setting status to active")
		model.Status = types.ModelStatusActive

		logger.Info(ctx, "Saving remote model to repository")
		err := s.repo.Create(ctx, model)
		if err != nil {
			logger.ErrorWithFields(ctx, err, map[string]interface{}{
				"model_name": model.Name,
				"model_type": model.Type,
			})
			return err
		}

		logger.Infof(ctx, "Remote model created successfully: %s", model.ID)
		s.ensureDefaultImageGenPoolMember(ctx, model, false)
		return nil
	}

	// Handle local models (e.g., Ollama)
	logger.Info(ctx, "Local model detected, setting status to downloading")
	model.Status = types.ModelStatusDownloading

	logger.Info(ctx, "Saving local model to repository")
	err = s.repo.Create(ctx, model)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_name": model.Name,
			"model_type": model.Type,
		})
		return err
	}

	s.downloadModelAsync(ctx, model)

	logger.Infof(ctx, "Model creation initiated successfully: %s", model.ID)
	return nil
}

// CopyModel clones a tenant-owned model under a user-chosen name (任务85 方案 C).
// name is required and becomes both the row name and the provider model name;
// there is no automatic "-copy" suffix any more (任务84 的应急方案). Existing
// rows that still carry extra_config.remote_model_name keep working (the read
// compatibility is retained), but a new copy does not inherit that key: a copy
// calls the model the user named. displayName is the optional label; when empty
// it defaults to name. Credentials are copied from the source row because list
// responses never include them.
func (s *modelService) CopyModel(
	ctx context.Context, sourceID, displayName, name string,
) (*types.Model, error) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return nil, apperrors.NewBadRequestError("model ID cannot be empty")
	}
	name = strings.TrimSpace(utils.SanitizeForLog(name))
	if name == "" {
		// 方案 C：名字必须由用户输入，不再自动生成后缀。
		return nil, apperrors.NewBadRequestError("请指定新模型名")
	}
	if utf8.RuneCountInString(name) > types.ModelDisplayNameMaxLen {
		return nil, apperrors.NewBadRequestError("model name is too long")
	}
	displayName = strings.TrimSpace(utils.SanitizeForLog(displayName))
	if displayName == "" {
		displayName = name
	}
	if utf8.RuneCountInString(displayName) > types.ModelDisplayNameMaxLen {
		return nil, apperrors.NewBadRequestError("display name is too long")
	}

	tenantID, err := s.requireCompanyModelWrite(ctx)
	if err != nil {
		return nil, err
	}
	source, err := s.repo.GetByID(ctx, tenantID, sourceID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id": sourceID,
		})
		return nil, err
	}
	if source == nil {
		return nil, ErrModelNotFound
	}
	if source.IsBuiltin {
		return nil, apperrors.NewBadRequestError("builtin models cannot be copied")
	}

	params, err := cloneModelParameters(source.Parameters)
	if err != nil {
		return nil, err
	}
	// 任务85/A71：用户显式命名，行名即调用名。同名冲突走任务84 的 409
	// （同租户 + 同类型 + 同名，大小写不敏感）。
	if conflict, err := s.modelNameConflict(ctx, tenantID, source.Type, name, ""); err != nil {
		return nil, err
	} else if conflict != nil {
		return nil, modelNameConflictError(conflict)
	}
	// 源行若带有任务84 的旧别名键，不继承到新副本——否则用户输入的新名字
	// 不会成为实际调用名。源行自身的读取兼容不受影响。
	delete(params.ExtraConfig, models.ExtraRemoteModelName)
	model := &types.Model{
		TenantID:    tenantID,
		Name:        name,
		DisplayName: displayName,
		Type:        source.Type,
		Source:      source.Source,
		Description: source.Description,
		Parameters:  params,
	}
	logger.Infof(ctx, "Copying model %s as %q (row name %q)", source.ID, displayName, name)

	// Remote rows, and local rows that already finished downloading, are
	// configuration copies. Only a local row that is not active needs a pull.
	if model.Source != types.ModelSourceLocal || source.Status == types.ModelStatusActive {
		model.Status = types.ModelStatusActive
		if err := s.repo.Create(ctx, model); err != nil {
			logger.ErrorWithFields(ctx, err, map[string]interface{}{
				"model_id":   source.ID,
				"model_name": model.Name,
			})
			return nil, err
		}
		return model, nil
	}

	model.Status = types.ModelStatusDownloading
	if err := s.repo.Create(ctx, model); err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":   source.ID,
			"model_name": model.Name,
		})
		return nil, err
	}
	s.downloadModelAsync(ctx, model)
	return model, nil
}

func (s *modelService) downloadModelAsync(ctx context.Context, model *types.Model) {
	logger.Infof(ctx, "Starting background download for model: %s", model.Name)
	newCtx := logger.CloneContext(ctx)
	go func() {
		logger.Info(newCtx, "Background download started")
		// 行名可能与拉取名不同（复制时为满足同名唯一而改名），拉取跟
		// 线上调用一致地走 remote_model_name 覆盖。
		pullName := model.Name
		if override := strings.TrimSpace(model.Parameters.ExtraConfig[models.ExtraRemoteModelName]); override != "" {
			pullName = override
		}
		err := s.ollamaService.PullModel(newCtx, pullName)
		if err != nil {
			logger.ErrorWithFields(newCtx, err, map[string]interface{}{
				"model_name": model.Name,
			})
			model.Status = types.ModelStatusDownloadFailed
		} else {
			logger.Infof(newCtx, "Model download completed successfully: %s", model.Name)
			model.Status = types.ModelStatusActive
		}
		logger.Infof(newCtx, "Updating model status to: %s", model.Status)
		s.repo.Update(newCtx, model)
	}()
}

func cloneModelParameters(params types.ModelParameters) (types.ModelParameters, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return types.ModelParameters{}, err
	}
	var cloned types.ModelParameters
	if err := json.Unmarshal(raw, &cloned); err != nil {
		return types.ModelParameters{}, err
	}
	return cloned, nil
}

// GetModelByID retrieves a model by its ID
// Returns an error if the model is not found or is in a non-active state
func (s *modelService) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	// Check if ID is empty
	if id == "" {
		logger.Error(ctx, "Model ID is empty")
		return nil, errors.New("model ID cannot be empty")
	}

	tenantID := s.modelScopeTenantID(ctx)

	// Fetch model from repository (company root OR builtin).
	model, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":  id,
			"tenant_id": tenantID,
		})
		return nil, err
	}

	// Check if model exists
	if model == nil {
		logger.Error(ctx, "Model not found")
		return nil, ErrModelNotFound
	}

	logger.Infof(ctx, "Model found, name: %s, status: %s", model.Name, model.Status)

	// Check model status
	if model.Status == types.ModelStatusActive {
		return model, nil
	}

	if model.Status == types.ModelStatusDownloading {
		logger.Warn(ctx, "Model is currently downloading")
		return nil, errors.New("model is currently downloading")
	}

	if model.Status == types.ModelStatusDownloadFailed {
		logger.Error(ctx, "Model download failed")
		return nil, errors.New("model download failed")
	}

	logger.Error(ctx, "Model status is abnormal")
	return nil, errors.New("abnormal model status")
}

// ListModels returns all models belonging to the tenant
func (s *modelService) ListModels(ctx context.Context) ([]*types.Model, error) {
	logger.Info(ctx, "Start listing models")

	// PRD 7.2-52 / A64⑤：模型记录归公司根租户，部门/个人租户共用。
	modelTenantID := s.modelScopeTenantID(ctx)
	// 默认模型标记仍按当前空间解析（默认配置是空间级偏好）。
	currentTenantID := types.MustTenantIDFromContext(ctx)
	logger.Infof(ctx, "Listing models for company tenant ID: %d (active tenant %d)", modelTenantID, currentTenantID)

	models, err := s.repo.List(ctx, modelTenantID, "", "")
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"tenant_id": modelTenantID,
		})
		return nil, err
	}
	// GetModelByID is left alone: its result is written back by UpdateModel,
	// and this overlay must never be persisted.
	if settings := s.workspaceDefaultSettings(ctx, currentTenantID); settings != nil {
		settings.ApplyModelDefaults(models)
	}

	logger.Infof(ctx, "Retrieved %d models successfully", len(models))
	return models, nil
}

// workspaceDefaultSettings prefers the tenant the request already loaded, reads
// it from storage for background contexts, and falls back to the company root
// tenant when a department workspace has no DefaultSettings (or leaves fields empty).
func (s *modelService) workspaceDefaultSettings(ctx context.Context, tenantID uint64) *types.DefaultSettings {
	var local *types.DefaultSettings
	if tenant, ok := types.TenantInfoFromContext(ctx); ok && tenant != nil && tenant.ID == tenantID {
		local = tenant.DefaultSettings
	} else if s.tenantService != nil {
		if tenant, err := s.tenantService.GetTenantByID(ctx, tenantID); err == nil && tenant != nil {
			local = tenant.DefaultSettings
		}
	}
	if s.tenantService == nil {
		return local
	}
	root, err := s.tenantService.GetCompanyRootTenant(ctx)
	if err != nil || root == nil || root.DefaultSettings == nil || root.ID == tenantID {
		return local
	}
	if local == nil {
		return root.DefaultSettings
	}
	merged := *local
	if merged.ChatModelID == "" {
		merged.ChatModelID = root.DefaultSettings.ChatModelID
	}
	if merged.UtilityModelID == "" {
		merged.UtilityModelID = root.DefaultSettings.UtilityModelID
	}
	if merged.EmbeddingModelID == "" {
		merged.EmbeddingModelID = root.DefaultSettings.EmbeddingModelID
	}
	if merged.RerankModelID == "" {
		merged.RerankModelID = root.DefaultSettings.RerankModelID
	}
	if merged.VLMModelID == "" {
		merged.VLMModelID = root.DefaultSettings.VLMModelID
	}
	if merged.ASRModelID == "" {
		merged.ASRModelID = root.DefaultSettings.ASRModelID
	}
	return &merged
}

// UpdateModel updates an existing model in the repository
func (s *modelService) UpdateModel(ctx context.Context, model *types.Model) error {
	logger.Info(ctx, "Start updating model")
	logger.Infof(ctx, "Updating model ID: %s, name: %s", model.ID, model.Name)

	// Built-in models are platform-wide. Tenant administrators may view them,
	// but only a system administrator may change their shared configuration.
	tenantID, err := s.requireCompanyModelWrite(ctx)
	if err != nil {
		return err
	}
	existingModel, err := s.repo.GetByID(ctx, tenantID, model.ID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id": model.ID,
		})
		return err
	}
	if existingModel != nil && existingModel.IsBuiltin {
		if !types.IsSystemAdminFromContext(ctx) {
			logger.Warnf(ctx, "Non-system-admin attempted to update builtin model: %s", model.ID)
			return apperrors.NewForbiddenError("only system administrators can update builtin models")
		}
		// A UI edit is an explicit runtime override. Clear YAML ownership so
		// the startup reconciler does not silently replace the saved values.
		model.TenantID = existingModel.TenantID
		model.IsBuiltin = true
		model.ManagedBy = ""
	} else {
		// 非内置模型一律写回公司根租户，避免部门上下文写入部门行。
		model.TenantID = tenantID
	}

	// 任务84/A67：改名也不得撞同名——否则改名就是绕过唯一约束的后门。
	// 名字没变（或为空）时不检查，避免把默认切换等无关更新挡住。
	if existingModel != nil && strings.TrimSpace(model.Name) != "" &&
		!strings.EqualFold(strings.TrimSpace(model.Name), strings.TrimSpace(existingModel.Name)) {
		if conflict, err := s.modelNameConflict(ctx, tenantID, model.Type, model.Name, existingModel.ID); err != nil {
			return err
		} else if conflict != nil {
			return modelNameConflictError(conflict)
		}
	}

	// Update model in repository
	err = s.repo.Update(ctx, model)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":   model.ID,
			"model_name": model.Name,
		})
		return err
	}
	s.invalidatePricingCache(model.ID)

	logger.Infof(ctx, "Model updated successfully: %s", model.ID)
	return nil
}

func (s *modelService) invalidatePricingCache(modelID string) {
	if s == nil {
		return
	}
	if s.pools != nil {
		if inv, ok := s.pools.recorder.(interface{ InvalidatePriceCache(string) }); ok {
			inv.InvalidatePriceCache(modelID)
		}
	}
	if inv, ok := s.meteringSink.(interface{ InvalidatePriceCache(string) }); ok {
		inv.InvalidatePriceCache(modelID)
	}
}

// modelDefaultPurposesOrder fixes the purpose order so projections and audit
// payloads are stable (map iteration is not).
var modelDefaultPurposesOrder = []string{
	string(types.ModelTypeKnowledgeQA),
	types.ModelDefaultPurposeUtility,
	string(types.ModelTypeEmbedding),
	string(types.ModelTypeRerank),
	string(types.ModelTypeVLLM),
	string(types.ModelTypeASR),
}

// defaultSettingsSlot returns the DefaultSettings field that stores the
// workspace default for a purpose, or nil when the purpose is unknown.
func defaultSettingsSlot(settings *types.DefaultSettings, purpose string) *string {
	switch purpose {
	case string(types.ModelTypeKnowledgeQA):
		return &settings.ChatModelID
	case types.ModelDefaultPurposeUtility:
		return &settings.UtilityModelID
	case string(types.ModelTypeEmbedding):
		return &settings.EmbeddingModelID
	case string(types.ModelTypeRerank):
		return &settings.RerankModelID
	case string(types.ModelTypeVLLM):
		return &settings.VLMModelID
	case string(types.ModelTypeASR):
		return &settings.ASRModelID
	default:
		return nil
	}
}

// modelSupportsDefaultPurpose mirrors the DefaultSettings slot validation:
// a purpose slot only accepts a model that can serve that capability.
func modelSupportsDefaultPurpose(model *types.Model, purpose string) bool {
	if purpose == types.ModelDefaultPurposeUtility {
		return model.SupportsType(types.ModelTypeKnowledgeQA)
	}
	return model.SupportsType(types.ModelType(purpose))
}

// SetModelDefault makes or clears the workspace-default role of one model
// (任务83/A64⑦).
//
// A model can be made default for its own type (is_default, the model
// management "设为默认" action), for an explicit purpose set (default_for),
// or both. The write is coordinated on two layers so one type never has two
// defaults:
//
//   - the row's is_default flag, for the model's native type. Every other
//     model of that type in the company workspace is cleared.
//   - the company root workspace's DefaultSettings slots, the persisted form
//     of DefaultFor. The previous holder's slot is overwritten, so the
//     projected default_for cannot point back at the old model.
//
// defaultFor, when non-nil, is the complete desired purpose set and replaces
// what the model previously held. When nil, the model keeps its other
// purposes and only isDefault is applied.
func (s *modelService) SetModelDefault(
	ctx context.Context, id string, defaultFor []string, isDefault *bool,
) (*types.Model, error) {
	if defaultFor == nil && isDefault == nil {
		return nil, apperrors.NewBadRequestError("is_default or default_for is required")
	}

	tenantID, err := s.requireCompanyModelWrite(ctx)
	if err != nil {
		return nil, err
	}
	model, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if model == nil {
		return nil, ErrModelNotFound
	}
	if model.Status != types.ModelStatusActive {
		return nil, apperrors.NewBadRequestError("只有可用状态的模型可以设为默认")
	}

	// The workspace defaults are stored on the company root tenant; the
	// model rows live there too, so one update covers both layers.
	settings := types.DefaultSettings{}
	rootTenant, err := s.loadCompanyWorkspace(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if rootTenant != nil && rootTenant.DefaultSettings != nil {
		settings = *rootTenant.DefaultSettings
		settings.Normalize()
	}

	desired := make(map[string]bool, len(modelDefaultPurposesOrder))
	if defaultFor != nil {
		for _, raw := range defaultFor {
			purpose := strings.TrimSpace(raw)
			if purpose == "" {
				continue
			}
			if defaultSettingsSlot(&settings, purpose) == nil {
				return nil, apperrors.NewBadRequestError(fmt.Sprintf("unknown default purpose: %s", purpose))
			}
			desired[purpose] = true
		}
	} else {
		// Keep the model's current purposes and only flip its native type.
		for _, purpose := range modelDefaultPurposesOrder {
			if slot := defaultSettingsSlot(&settings, purpose); slot != nil && *slot == model.ID {
				desired[purpose] = true
			}
		}
		if model.IsDefault {
			desired[string(model.Type)] = true
		}
	}
	nativePurpose := string(model.Type)
	if isDefault != nil {
		if *isDefault {
			desired[nativePurpose] = true
		} else {
			delete(desired, nativePurpose)
		}
	}
	for purpose := range desired {
		if !modelSupportsDefaultPurpose(model, purpose) {
			return nil, apperrors.NewBadRequestError(fmt.Sprintf(
				"model %s cannot be the %s default", model.ID, purpose))
		}
	}

	// Layer 1: the row flag, with same-type siblings cleared.
	shouldBeRowDefault := desired[nativePurpose]
	if model.IsDefault != shouldBeRowDefault {
		model.IsDefault = shouldBeRowDefault
		if err := s.repo.Update(ctx, model); err != nil {
			return nil, err
		}
	}
	if shouldBeRowDefault {
		if err := s.clearOtherTypeDefaults(ctx, tenantID, model); err != nil {
			return nil, err
		}
	}

	// Layer 2: workspace default slots. Slots not in the desired set keep
	// their current model; a slot pointing at this model is cleared.
	next := settings
	settingsChanged := false
	for _, purpose := range modelDefaultPurposesOrder {
		slot := defaultSettingsSlot(&next, purpose)
		if slot == nil {
			continue
		}
		if desired[purpose] {
			if *slot != model.ID {
				*slot = model.ID
				settingsChanged = true
			}
			continue
		}
		if *slot == model.ID {
			*slot = ""
			settingsChanged = true
		}
	}
	if settingsChanged {
		if rootTenant == nil {
			logger.Warnf(ctx, "Workspace defaults not persisted for model %s: no tenant service", model.ID)
		} else {
			updated := *rootTenant
			updated.DefaultSettings = &next
			if _, err := s.tenantService.UpdateTenant(ctx, &updated); err != nil {
				return nil, err
			}
		}
	}

	if shouldBeRowDefault && model.Type == types.ModelTypeImageGen {
		s.ensureDefaultImageGenPoolMember(ctx, model, true)
	}

	model.DefaultFor = make([]string, 0, len(desired))
	for _, purpose := range modelDefaultPurposesOrder {
		if desired[purpose] {
			model.DefaultFor = append(model.DefaultFor, purpose)
		}
	}
	logger.Infof(ctx, "Model %s default roles updated: is_default=%v default_for=%v",
		model.ID, model.IsDefault, model.DefaultFor)
	return model, nil
}

const defaultImageGenPoolName = "默认出图模型池"

// ensureDefaultImageGenPoolMember keeps the company's default ImageGen failover
// pool ready as soon as an admin configures an ImageGen model from the Web UI:
//   - On first ImageGen model creation (or when the default pool has no enabled
//     members), it auto-creates/reuses "默认出图模型池" and enrolls the model so
//     skills and Canvas image generation work immediately without extra wiring.
//   - When promoteTop is true (SetModelDefault), it ensures the model is an
//     enabled member with strictly higher priority than other members while
//     preserving existing members as automatic failover backups.
func (s *modelService) ensureDefaultImageGenPoolMember(
	ctx context.Context, model *types.Model, promoteTop bool,
) {
	if s == nil || s.pools == nil || s.pools.repo == nil || model == nil {
		return
	}
	if model.Type != types.ModelTypeImageGen || model.Source != types.ModelSourceRemote {
		return
	}
	if strings.TrimSpace(model.Parameters.BaseURL) == "" {
		return
	}

	repo := s.pools.repo
	p, err := repo.GetDefault(ctx, model.TenantID, types.ModelTypeImageGen)
	if err != nil {
		logger.Warnf(ctx, "imagegen auto-pool lookup failed for model %s: %v", model.ID, err)
		return
	}

	if p == nil {
		// Reuse a previously created pool with the canonical name if present
		// so we never collide on (tenant_id, model_type, lower(name)).
		if existing, listErr := repo.List(ctx, model.TenantID, types.ModelTypeImageGen); listErr == nil {
			for _, candidate := range existing {
				if candidate != nil && strings.EqualFold(strings.TrimSpace(candidate.Name), defaultImageGenPoolName) {
					candidate.IsDefault = true
					candidate.Enabled = true
					if updErr := repo.Update(ctx, candidate); updErr != nil {
						logger.Warnf(ctx, "imagegen auto-pool reactivate failed: %v", updErr)
						return
					}
					p = candidate
					break
				}
			}
		}
	}

	if p == nil {
		p = &types.ModelPool{
			TenantID:         model.TenantID,
			Name:             defaultImageGenPoolName,
			ModelType:        types.ModelTypeImageGen,
			IsDefault:        true,
			Strategy:         types.ModelPoolStrategyPriorityWeighted,
			FailureThreshold: 2,
			CooldownSeconds:  60,
			Enabled:          true,
		}
		if err := repo.Create(ctx, p); err != nil {
			logger.Warnf(ctx, "imagegen auto-pool create failed for model %s: %v", model.ID, err)
			return
		}
	}

	members, err := repo.Members(ctx, p.ID)
	if err != nil {
		logger.Warnf(ctx, "imagegen auto-pool members read failed for pool %s: %v", p.ID, err)
		return
	}

	var selfMember *types.ModelPoolMember
	enabledCount := 0
	maxOtherPriority := 0
	for _, m := range members {
		if m == nil {
			continue
		}
		if m.Enabled {
			enabledCount++
		}
		if m.ModelID == model.ID {
			selfMember = m
		} else if m.Priority > maxOtherPriority {
			maxOtherPriority = m.Priority
		}
	}

	if promoteTop {
		targetPriority := 10
		if maxOtherPriority >= targetPriority {
			targetPriority = maxOtherPriority + 1
		}
		if selfMember != nil {
			if selfMember.Priority < targetPriority || !selfMember.Enabled {
				selfMember.Priority = targetPriority
				selfMember.Enabled = true
				if selfMember.Weight <= 0 {
					selfMember.Weight = 1
				}
				if err := repo.UpdateMember(ctx, p.ID, selfMember); err != nil {
					logger.Warnf(ctx, "imagegen auto-pool promote member failed for model %s: %v", model.ID, err)
				}
			}
			return
		}
		if err := repo.AddMember(ctx, p, &types.ModelPoolMember{
			PoolID:   p.ID,
			ModelID:  model.ID,
			Priority: targetPriority,
			Weight:   1,
			Enabled:  true,
		}); err != nil {
			logger.Warnf(ctx, "imagegen auto-pool add promoted member failed for model %s: %v", model.ID, err)
		}
		return
	}

	// On CreateModel: enroll automatically only if the default pool currently has
	// no enabled members (so adding a 2nd experimental model won't silently hijack traffic).
	if enabledCount == 0 && selfMember == nil {
		if err := repo.AddMember(ctx, p, &types.ModelPoolMember{
			PoolID:   p.ID,
			ModelID:  model.ID,
			Priority: 10,
			Weight:   1,
			Enabled:  true,
		}); err != nil {
			logger.Warnf(ctx, "imagegen auto-pool enroll failed for model %s: %v", model.ID, err)
			return
		}
		// 首次自动入默认池且同类型暂无其他默认模型时，同步落库 is_default=true，
		// 使「模型管理 → 出图」卡片直接点亮「默认」徽标。
		if !model.IsDefault && s.repo != nil {
			if siblings, listErr := s.repo.List(ctx, model.TenantID, types.ModelTypeImageGen, ""); listErr == nil {
				hasOtherDefault := false
				for _, sib := range siblings {
					if sib != nil && sib.ID != model.ID && sib.IsDefault {
						hasOtherDefault = true
						break
					}
				}
				if !hasOtherDefault {
					model.IsDefault = true
					if updErr := s.repo.Update(ctx, model); updErr != nil {
						logger.Warnf(ctx, "imagegen auto-default mark failed for model %s: %v", model.ID, updErr)
					}
				}
			}
		}
	}
}

// loadCompanyWorkspace returns the tenant that owns the workspace defaults.
// Nil means the deployment has no tenant service (tests/legacy single-tenant),
// in which case only the row flag can be written.
func (s *modelService) loadCompanyWorkspace(
	ctx context.Context, tenantID uint64,
) (*types.Tenant, error) {
	if s.tenantService == nil {
		return nil, nil
	}
	tenant, err := s.tenantService.GetTenantByID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if tenant == nil {
		return nil, apperrors.NewInternalServerError("company workspace not found")
	}
	return tenant, nil
}

// clearOtherTypeDefaults clears the persisted is_default flag of every other
// model of the same type in the company scope. The repository's
// ClearDefaultByType is tenant-scoped only, while the visible set also
// includes builtin rows owned by another tenant, so this walks the list.
func (s *modelService) clearOtherTypeDefaults(
	ctx context.Context, tenantID uint64, keep *types.Model,
) error {
	models, err := s.repo.List(ctx, tenantID, keep.Type, "")
	if err != nil {
		return err
	}
	for _, m := range models {
		if m == nil || m.ID == keep.ID || !m.IsDefault {
			continue
		}
		m.IsDefault = false
		if err := s.repo.Update(ctx, m); err != nil {
			return err
		}
		logger.Infof(ctx, "Cleared default flag of %s model %s (new default %s)", m.Type, m.ID, keep.ID)
	}
	return nil
}

// UpdateModelCredentials writes one or more credential fields on the model's
// Parameters jsonb. Models are not pooled per-instance the way MCP clients
// are (each call to GetEmbeddingModel/GetChatModel rebuilds the client from
// the current Parameters), so no explicit cache invalidation is required —
// the next call will pick up the new credential automatically.
func (s *modelService) UpdateModelCredentials(
	ctx context.Context, id string, apiKey, appSecret *string,
) (*types.Model, error) {
	tenantID, err := s.requireCompanyModelWrite(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrModelNotFound
	}
	if existing.IsBuiltin && !types.IsSystemAdminFromContext(ctx) {
		return nil, apperrors.NewForbiddenError(
			"only system administrators can modify builtin model credentials")
	}

	changed := false
	if apiKey != nil && *apiKey != "" && *apiKey != existing.Parameters.APIKey {
		existing.Parameters.APIKey = *apiKey
		changed = true
	}
	if appSecret != nil && *appSecret != "" && *appSecret != existing.Parameters.AppSecret {
		existing.Parameters.AppSecret = *appSecret
		changed = true
	}
	if !changed {
		return existing, nil
	}
	if existing.IsBuiltin {
		// Credential changes are also runtime overrides of YAML-managed data.
		existing.ManagedBy = ""
	}
	if err := s.repo.Update(ctx, existing); err != nil {
		return nil, err
	}
	logger.Infof(ctx, "Model credentials updated: id=%s", id)
	return existing, nil
}

// ClearModelCredential removes a single credential field. Idempotent.
func (s *modelService) ClearModelCredential(ctx context.Context, id, field string) error {
	tenantID, err := s.requireCompanyModelWrite(ctx)
	if err != nil {
		return err
	}
	existing, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrModelNotFound
	}
	if existing.IsBuiltin && !types.IsSystemAdminFromContext(ctx) {
		return apperrors.NewForbiddenError(
			"only system administrators can modify builtin model credentials")
	}

	changed := false
	switch field {
	case "api_key":
		if existing.Parameters.APIKey != "" {
			existing.Parameters.APIKey = ""
			changed = true
		}
	case "app_secret":
		if existing.Parameters.AppSecret != "" {
			existing.Parameters.AppSecret = ""
			changed = true
		}
	default:
		return errors.New("unknown credential field: " + field)
	}
	if !changed {
		return nil
	}
	if existing.IsBuiltin {
		existing.ManagedBy = ""
	}
	if err := s.repo.Update(ctx, existing); err != nil {
		return err
	}
	logger.Infof(ctx, "Model credential cleared by user: id=%s field=%s", id, field)
	return nil
}

// DeleteModel removes a model from the repository
func (s *modelService) DeleteModel(ctx context.Context, id string) error {
	logger.Info(ctx, "Start deleting model")
	logger.Infof(ctx, "Deleting model ID: %s", id)

	tenantID, err := s.requireCompanyModelWrite(ctx)
	if err != nil {
		return err
	}
	logger.Infof(ctx, "Tenant ID: %d", tenantID)

	// Check if the model is builtin - builtin models cannot be deleted
	existingModel, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id": id,
		})
		return err
	}
	if existingModel == nil {
		return ErrModelNotFound
	}
	if existingModel.IsBuiltin {
		logger.Warnf(ctx, "Attempted to delete builtin model: %s", id)
		return apperrors.NewBadRequestError("builtin models cannot be deleted")
	}

	usage, err := s.getModelUsageDetails(ctx, tenantID, id)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id": id,
		})
		return err
	}
	if usage.InUse() {
		kbCount := usage.KnowledgeBaseTotal
		if kbCount == 0 {
			kbCount = int64(len(usage.KnowledgeBases))
		}
		agentCount := usage.AgentTotal
		if agentCount == 0 {
			agentCount = int64(len(usage.Agents))
		}
		memoryInUse := len(usage.LongTermMemory.Bindings) > 0
		logger.Warnf(ctx, "Model %s is in use: kb=%d agent=%d memory=%t", id, kbCount, agentCount, memoryInUse)
		return apperrors.NewModelInUseError(
			formatModelInUseMessage(kbCount, agentCount, memoryInUse),
			usage,
		)
	}

	// Delete model from repository
	err = s.repo.Delete(ctx, tenantID, id)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":  id,
			"tenant_id": tenantID,
		})
		return err
	}

	logger.Infof(ctx, "Model deleted successfully: %s", id)
	return nil
}

func (s *modelService) getModelUsageDetails(
	ctx context.Context, tenantID uint64, modelID string,
) (types.ModelUsageDetails, error) {
	details := types.ModelUsageDetails{
		KnowledgeBases: make([]types.ModelUsageResource, 0),
		Agents:         make([]types.ModelUsageResource, 0),
		LongTermMemory: types.ModelUsageMemory{Bindings: make([]types.ModelUsageBinding, 0)},
	}

	// 公司级模型可能被根租户或任一部门的库/智能体引用。删除前必须把
	// 整个公司范围内的引用都算上，否则删掉一个仍被部门库使用的模型
	// 会让这些库在检索/问答时直接失败（A64⑤ 的删除侧安全网）。
	tenantIDs := s.companyTenantIDs(ctx, tenantID)
	memoryBindings := make(map[types.ModelUsageBinding]bool)
	for _, scopeTenantID := range tenantIDs {
		kbCount, err := s.kbRepo.CountByModelID(ctx, scopeTenantID, modelID)
		if err != nil {
			return details, err
		}
		details.KnowledgeBaseTotal += kbCount
		if kbCount > 0 && len(details.KnowledgeBases) < types.ModelUsageListLimit {
			kbUsages, err := s.kbRepo.ListModelUsages(ctx, scopeTenantID, modelID)
			if err != nil {
				return details, err
			}
			remaining := types.ModelUsageListLimit - len(details.KnowledgeBases)
			if len(kbUsages) > remaining {
				kbUsages = kbUsages[:remaining]
			}
			details.KnowledgeBases = append(details.KnowledgeBases, kbUsages...)
		}

		agentCount, err := s.agentRepo.CountByModelID(ctx, scopeTenantID, modelID)
		if err != nil {
			return details, err
		}
		details.AgentTotal += agentCount
		if agentCount > 0 && len(details.Agents) < types.ModelUsageListLimit {
			agentUsages, err := s.agentRepo.ListModelUsages(ctx, scopeTenantID, modelID)
			if err != nil {
				return details, err
			}
			remaining := types.ModelUsageListLimit - len(details.Agents)
			if len(agentUsages) > remaining {
				agentUsages = agentUsages[:remaining]
			}
			details.Agents = append(details.Agents, agentUsages...)
		}

		if s.tenantService == nil {
			continue
		}
		tenant, err := s.tenantService.GetTenantByID(ctx, scopeTenantID)
		if err != nil {
			return details, err
		}
		if tenant == nil || tenant.MemoryConfig == nil {
			continue
		}
		// Both memory model pins have to be checked. Deleting either one leaves
		// the workspace pointing at a model that no longer exists.
		if strings.TrimSpace(tenant.MemoryConfig.EmbeddingModelID) == modelID {
			memoryBindings[types.ModelUsageBindingEmbeddingModel] = true
		}
		if strings.TrimSpace(tenant.MemoryConfig.ExtractModelID) == modelID {
			memoryBindings[types.ModelUsageBindingExtractModel] = true
		}
	}
	if memoryBindings[types.ModelUsageBindingEmbeddingModel] {
		details.LongTermMemory.Bindings = append(details.LongTermMemory.Bindings, types.ModelUsageBindingEmbeddingModel)
	}
	if memoryBindings[types.ModelUsageBindingExtractModel] {
		details.LongTermMemory.Bindings = append(details.LongTermMemory.Bindings, types.ModelUsageBindingExtractModel)
	}
	return details, nil
}

// GetEmbeddingModel retrieves and initializes an embedding model instance
// Takes a model ID and returns an Embedder interface implementation
func (s *modelService) GetEmbeddingModel(ctx context.Context, modelId string) (embedding.Embedder, error) {
	if s.pools != nil {
		scopeTenantID := s.modelScopeTenantID(ctx)
		if pooled, err := s.pools.embedderForRef(ctx, scopeTenantID, 0, modelId); err != nil {
			return nil, err
		} else if pooled != nil {
			logger.Infof(ctx, "Serving embedding through model pool for ref=%q tenant=%d", modelId, scopeTenantID)
			return pooled, nil
		}
	}

	// Get the model details
	model, err := s.GetModelByID(ctx, modelId)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id": modelId,
		})
		return nil, err
	}

	logger.Infof(ctx, "Getting embedding model: %s, source: %s", model.Name, model.Source)

	appID, appSecret := s.resolveWeKnoraCloudCredentials(ctx, &model.Parameters)

	embedder, err := embedding.NewEmbedder(embedding.ConfigFromModel(model, appID, appSecret), s.pooler, s.ollamaService)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":   model.ID,
			"model_name": model.Name,
		})
		return nil, err
	}

	// 任务149：向量化计量（kb_ingest / 查询向量化）。装饰器套在最外层，
	// 每次真实供应商请求记一行；nil sink 时 WrapEmbedder 原样返回。
	embedder = metering.WrapEmbedder(embedder, metering.New(s.meteringSink, model, types.ModelTypeEmbedding))

	logger.Info(ctx, "Embedding model initialized successfully")
	return embedder, nil
}

// GetEmbeddingModelForTenant retrieves and initializes an embedding model for a specific tenant
// This is used for cross-tenant knowledge base sharing where the embedding model from
// the source tenant must be used to ensure vector compatibility
func (s *modelService) GetEmbeddingModelForTenant(ctx context.Context, modelId string, tenantID uint64) (embedding.Embedder, error) {
	// Check if model ID is empty
	if modelId == "" {
		logger.Error(ctx, "Model ID is empty")
		return nil, errors.New("model ID cannot be empty")
	}

	// 公司级模型归公司根租户；先按公司范围查，兼容历史部门自持模型
	// 的旧部署时再回退到调用方指定的 tenant。
	scopeTenantID := s.modelScopeTenantID(ctx)
	if s.pools != nil {
		if pooled, err := s.pools.embedderForRef(ctx, scopeTenantID, tenantID, modelId); err != nil {
			return nil, err
		} else if pooled != nil {
			logger.Infof(ctx, "Serving cross-tenant embedding through model pool for ref=%q scope=%d tenant=%d", modelId, scopeTenantID, tenantID)
			return pooled, nil
		}
	}
	model, err := s.repo.GetByID(ctx, scopeTenantID, modelId)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":  modelId,
			"tenant_id": scopeTenantID,
		})
		return nil, err
	}
	if model == nil && tenantID != scopeTenantID {
		model, err = s.repo.GetByID(ctx, tenantID, modelId)
		if err != nil {
			logger.ErrorWithFields(ctx, err, map[string]interface{}{
				"model_id":  modelId,
				"tenant_id": tenantID,
			})
			return nil, err
		}
	}

	if model == nil {
		logger.Error(ctx, "Model not found for specified tenant")
		return nil, ErrModelNotFound
	}

	if model.Status != types.ModelStatusActive {
		logger.Errorf(ctx, "Model is not active, status: %s", model.Status)
		return nil, errors.New("model is not active")
	}

	logger.Infof(ctx, "Getting cross-tenant embedding model: %s, source: %s, tenant: %d", model.Name, model.Source, tenantID)

	appID, appSecret := s.resolveWeKnoraCloudCredentials(ctx, &model.Parameters)

	embedder, err := embedding.NewEmbedder(embedding.ConfigFromModel(model, appID, appSecret), s.pooler, s.ollamaService)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":   model.ID,
			"model_name": model.Name,
			"tenant_id":  tenantID,
		})
		return nil, err
	}

	// 任务149：跨租户向量化同样计入计量（共享库的入库成本也算在用它的租户上）。
	embedder = metering.WrapEmbedder(embedder, metering.New(s.meteringSink, model, types.ModelTypeEmbedding))

	logger.Info(ctx, "Cross-tenant embedding model initialized successfully")
	return embedder, nil
}

// GetRerankModel retrieves and initializes a reranking model instance
// Takes a model ID and returns a Reranker interface implementation
func (s *modelService) GetRerankModel(ctx context.Context, modelId string) (rerank.Reranker, error) {
	if s.pools != nil && modelId != "" {
		tenantID := s.modelScopeTenantID(ctx)
		if pooled, err := s.pools.rerankerForRef(ctx, tenantID, modelId); err != nil {
			return nil, err
		} else if pooled != nil {
			logger.Infof(ctx, "Serving rerank through model pool for ref=%q tenant=%d", modelId, tenantID)
			return pooled, nil
		}
	}

	// Get the model details
	model, err := s.GetModelByID(ctx, modelId)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id": modelId,
		})
		return nil, err
	}

	logger.Infof(ctx, "Getting rerank model: %s, source: %s", model.Name, model.Source)

	appID, appSecret := s.resolveWeKnoraCloudCredentials(ctx, &model.Parameters)

	reranker, err := rerank.NewReranker(rerank.ConfigFromModel(model, appID, appSecret))
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":   model.ID,
			"model_name": model.Name,
		})
		return nil, err
	}

	// 任务149：重排计量（kb_rerank，unit_count = 片数）。
	reranker = metering.WrapReranker(reranker, metering.New(s.meteringSink, model, types.ModelTypeRerank))

	logger.Info(ctx, "Rerank model initialized successfully")
	return reranker, nil
}

// GetChatModel retrieves and initializes a chat model instance
// Takes a model ID and returns a Chat interface implementation
func (s *modelService) GetChatModel(ctx context.Context, modelId string) (chat.Chat, error) {
	// Check if model ID is empty
	if modelId == "" {
		logger.Error(ctx, "Model ID is empty")
		return nil, errors.New("model ID cannot be empty")
	}

	// 任务155/A81 + Arch #5：统一经 ModelGateway 执行预算预检、429 阻断、降级备池切换与在途预扣释放。
	var (
		gatewayDec         *ModelAccessDecision
		returnedChatHandle bool
	)
	releaseLocalBudget := func() {
		if gatewayDec != nil {
			gatewayDec.Release()
		}
	}
	defer func() {
		if !returnedChatHandle {
			releaseLocalBudget()
		}
	}()
	if gw := s.getModelGateway(); gw != nil {
		var gwErr error
		ctx, gatewayDec, gwErr = gw.PreFlight(ctx, ModelAccessRequest{
			ModelType:            types.ModelTypeKnowledgeQA,
			ModelID:              modelId,
			AllowDowngrade:       true,
			RespectDirectPinning: true,
		})
		if gwErr != nil {
			return nil, gwErr
		}
		modelId = gatewayDec.EffectiveModelID
	}

	tenantID := s.modelScopeTenantID(ctx)

	// 任务148/A74（设计 §4.2③）：先看这一轮是否该走容灾池。
	//   - "pool:<id>" 显式指定池；
	//   - 空引用时使用该类型的默认池；
	//   - 单模型 ID 优先级高于默认池（管理员可随时钉住某个渠道排障）。
	// 池未装配 / 未配置时返回 nil，落到下面的单模型路径，老部署零迁移。
	if s.pools != nil {
		if pooled, err := s.pools.chatForRef(ctx, tenantID, modelId); err != nil {
			return nil, err
		} else if pooled != nil {
			logger.Infof(ctx, "Serving chat through model pool for ref=%q tenant=%d", modelId, tenantID)
			returnedChatHandle = true
			if gatewayDec != nil && gatewayDec.OwnedInflight {
				return wrapChatWithBudgetRelease(pooled, releaseLocalBudget), nil
			}
			return pooled, nil
		}
	}

	// Get the model directly from repository to avoid status checks
	model, err := s.repo.GetByID(ctx, tenantID, modelId)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":  modelId,
			"tenant_id": tenantID,
		})
		return nil, err
	}

	if model == nil {
		logger.Error(ctx, "Chat model not found")
		return nil, ErrModelNotFound
	}

	logger.Infof(ctx, "Getting chat model: %s, source: %s", model.Name, model.Source)

	appID, appSecret := s.resolveWeKnoraCloudCredentials(ctx, &model.Parameters)

	chatModel, err := chat.NewChat(chat.ConfigFromModel(model, appID, appSecret), s.ollamaService)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":   model.ID,
			"model_name": model.Name,
		})
		return nil, err
	}

	// 任务149：直连（非池）chat 只在**调用方要求**时套计量。
	//
	// 为什么默认不套：普通问答管线自己调 RecordLLMUsage 落账，模型层再包一层
	// 会让同一通调用记两行（成本翻倍）。Agent 多轮 / 公文起草 / NL2SQL 没有
	// 自己的记账点，由入口用 types.WithChatMetering 显式声明。走池时由池内部
	// 上报真实成员，这里同样不包，避免重复。
	if types.ChatMeteringFromContext(ctx) {
		chatModel = metering.WrapChat(chatModel, metering.New(s.meteringSink, model, types.ModelTypeKnowledgeQA))
	}
	returnedChatHandle = true
	if gatewayDec != nil && gatewayDec.OwnedInflight {
		chatModel = wrapChatWithBudgetRelease(chatModel, releaseLocalBudget)
	}

	return chatModel, nil
}

type budgetReleasingChat struct {
	inner   chat.Chat
	release func()
}

func wrapChatWithBudgetRelease(inner chat.Chat, release func()) chat.Chat {
	if inner == nil || release == nil {
		return inner
	}
	return &budgetReleasingChat{inner: inner, release: release}
}

func (w *budgetReleasingChat) GetModelID() string   { return w.inner.GetModelID() }
func (w *budgetReleasingChat) GetModelName() string { return w.inner.GetModelName() }

func (w *budgetReleasingChat) Chat(
	ctx context.Context, messages []chat.Message, opts *chat.ChatOptions,
) (*types.ChatResponse, error) {
	defer w.release()
	return w.inner.Chat(ctx, messages, opts)
}

func (w *budgetReleasingChat) ChatStream(
	ctx context.Context, messages []chat.Message, opts *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	ch, err := w.inner.ChatStream(ctx, messages, opts)
	if err != nil {
		w.release()
		return nil, err
	}
	out := make(chan types.StreamResponse)
	go func() {
		defer close(out)
		defer w.release()
		for ev := range ch {
			out <- ev
		}
	}()
	return out, nil
}

// GetVLMModel retrieves and initializes a vision language model instance.
func (s *modelService) GetVLMModel(ctx context.Context, modelId string) (vlm.VLM, error) {
	if modelId == "" {
		return nil, errors.New("model ID cannot be empty")
	}
	if gw := s.getModelGateway(); gw != nil {
		var gwDec *ModelAccessDecision
		var gwErr error
		ctx, gwDec, gwErr = gw.PreFlight(ctx, ModelAccessRequest{
			ModelType:            types.ModelTypeVLLM,
			ModelID:              modelId,
			AllowDowngrade:       false,
			RespectDirectPinning: true,
		})
		if gwErr != nil {
			return nil, gwErr
		}
		defer gwDec.Release()
	}

	tenantID := s.modelScopeTenantID(ctx)
	if s.pools != nil {
		if pooled, err := s.pools.vlmForRef(ctx, tenantID, modelId); err != nil {
			return nil, err
		} else if pooled != nil {
			logger.Infof(ctx, "Serving VLM through model pool for ref=%q tenant=%d", modelId, tenantID)
			return pooled, nil
		}
	}

	model, err := s.repo.GetByID(ctx, tenantID, modelId)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":  modelId,
			"tenant_id": tenantID,
		})
		return nil, err
	}

	if model == nil {
		return nil, ErrModelNotFound
	}

	logger.Infof(ctx, "Getting VLM model: %s, source: %s", model.Name, model.Source)

	appID, appSecret := s.resolveWeKnoraCloudCredentials(ctx, &model.Parameters)

	vlmModel, err := vlm.NewVLM(vlm.ConfigFromModel(model, appID, appSecret), s.ollamaService)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":   model.ID,
			"model_name": model.Name,
		})
		return nil, err
	}

	// 任务149：看图理解计量（vlm_vision，unit_count = 图片张数）。
	return metering.WrapVLM(vlmModel, metering.New(s.meteringSink, model, types.ModelTypeVLLM)), nil
}

// GetASRModel retrieves and initializes an automatic speech recognition model instance.
func (s *modelService) GetASRModel(ctx context.Context, modelId string) (asr.ASR, error) {
	if modelId == "" {
		return nil, errors.New("model ID cannot be empty")
	}
	if gw := s.getModelGateway(); gw != nil {
		var gwDec *ModelAccessDecision
		var gwErr error
		ctx, gwDec, gwErr = gw.PreFlight(ctx, ModelAccessRequest{
			ModelType:            types.ModelTypeASR,
			ModelID:              modelId,
			AllowDowngrade:       false,
			RespectDirectPinning: true,
		})
		if gwErr != nil {
			return nil, gwErr
		}
		defer gwDec.Release()
	}

	tenantID := s.modelScopeTenantID(ctx)
	if s.pools != nil {
		if pooled, err := s.pools.asrForRef(ctx, tenantID, modelId); err != nil {
			return nil, err
		} else if pooled != nil {
			logger.Infof(ctx, "Serving ASR through model pool for ref=%q tenant=%d", modelId, tenantID)
			return pooled, nil
		}
	}

	model, err := s.repo.GetByID(ctx, tenantID, modelId)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":  modelId,
			"tenant_id": tenantID,
		})
		return nil, err
	}

	if model == nil {
		return nil, ErrModelNotFound
	}

	logger.Infof(ctx, "Getting ASR model: %s, source: %s", model.Name, model.Source)

	sttModel, err := asr.NewASR(asr.ConfigFromModel(model))
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"model_id":   model.ID,
			"model_name": model.Name,
		})
		return nil, err
	}

	// 任务149：语音转写计量（asr_voice，unit_count = 秒数）。
	return metering.WrapASR(sttModel, metering.New(s.meteringSink, model, types.ModelTypeASR)), nil
}

func formatModelInUseMessage(kbCount, agentCount int64, memory bool) string {
	var parts []string
	if kbCount > 0 {
		parts = append(parts, fmt.Sprintf("%d knowledge base(s)", kbCount))
	}
	if agentCount > 0 {
		parts = append(parts, fmt.Sprintf("%d agent(s)", agentCount))
	}
	if memory {
		parts = append(parts, "long-term memory")
	}
	joined := strings.Join(parts, " and ")
	return fmt.Sprintf(
		"model is used by %s; reconfigure or remove those references before deleting",
		joined,
	)
}
