package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
)

// 营销工具组（阶段2）：提示词增强 + 出图。
//
// 出图走 OpenAI 兼容的 /images/generations（gpt-image-1 / dall-e-3 等），
// 端点、密钥、模型全部来自环境变量，代码里不存任何凭据：
//
//	MARKETING_IMAGE_BASE_URL  例如 https://api.openai.com/v1
//	MARKETING_IMAGE_API_KEY
//	MARKETING_IMAGE_MODEL     默认 gpt-image-1
//	MARKETING_IMAGE_SIZE      默认 1024x1024
//
// 未配置时出图端点返回明确的 400（提示词增强仍可用）。

var (
	// ErrMarketingInvalid 入参/配置不合法。
	ErrMarketingInvalid = errors.New("marketing: invalid input")
	// ErrMarketingUnavailable 出图服务未配置或不可用。
	ErrMarketingUnavailable = errors.New("marketing: image service is unavailable")
)

// MarketingBrandSearcher 是品牌规范检索（窄接口，便于测试替换）。
// interfaces.KnowledgeBaseService 天然满足它。
type MarketingBrandSearcher interface {
	HybridSearch(ctx context.Context, id string, params types.SearchParams) ([]*types.SearchResult, error)
}

// MarketingService 提示词增强与出图。
type MarketingService interface {
	EnhancePrompt(ctx context.Context, in types.MarketingPromptInput) (*types.MarketingPromptResult, error)
	GenerateImage(ctx context.Context, in types.MarketingImageInput) (*types.MarketingImageResult, error)
	// ImageConfigured reports whether the image API is configured.
	ImageConfigured() bool
	// ImageCapabilities reports the declared model capabilities
	// (text2image / image2image / multi_image). 任务81/A70。
	ImageCapabilities() []string
}

// Marketing image capability names（任务81/A70）。
const (
	MarketingCapabilityText2Image  = "text2image"
	MarketingCapabilityImage2Image = "image2image"
	MarketingCapabilityMultiImage  = "multi_image"
)

// parseMarketingCapabilities 读取 MARKETING_IMAGE_CAPABILITIES（逗号分隔）。
// 未配置时默认只有 text2image（最保守，A70③）：「继续改」这类依赖图生图的
// 入口默认禁用，部署方显式声明后才打开。
func parseMarketingCapabilities(raw string) []string {
	defaultCaps := []string{MarketingCapabilityText2Image}
	if strings.TrimSpace(raw) == "" {
		return defaultCaps
	}
	seen := make(map[string]bool)
	out := make([]string, 0, 3)
	for _, part := range strings.Split(raw, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name == "" || seen[name] {
			continue
		}
		switch name {
		case MarketingCapabilityText2Image, MarketingCapabilityImage2Image, MarketingCapabilityMultiImage:
			seen[name] = true
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return defaultCaps
	}
	return out
}

func newMarketingService(
	models interfaces.ModelService, audit interfaces.AuditLogService, brand MarketingBrandSearcher,
) *marketingService {
	config := utils.DefaultSSRFSafeHTTPClientConfig()
	// 出图耗时实测 1K 约 10-30s，官方说最长 60-360s（4K 更慢）——
	// 90s 会把正常请求掐死（交付单风险表）。放宽到 6 分钟。
	config.Timeout = 6 * time.Minute
	config.MaxRedirects = 0
	svc := &marketingService{
		models: models, audit: audit, brand: brand,
		client:  utils.NewSSRFSafeHTTPClient(config),
		baseURL: strings.TrimRight(strings.TrimSpace(os.Getenv("MARKETING_IMAGE_BASE_URL")), "/"),
		apiKey:  strings.TrimSpace(os.Getenv("MARKETING_IMAGE_API_KEY")),
		model:   firstNonEmpty(os.Getenv("MARKETING_IMAGE_MODEL"), "gpt-image-1"),
		size:    firstNonEmpty(os.Getenv("MARKETING_IMAGE_SIZE"), "1024x1024"),
		// 任务81/A70：能力声明（逗号分隔），默认 text2image。
		capabilities: parseMarketingCapabilities(os.Getenv("MARKETING_IMAGE_CAPABILITIES")),
		health:       pool.NewMemoryHealth(),
		alerter:      pool.NoopAlerter{},
	}
	// 任务148：环境变量通道作为兜底通道；未配 ImageGen 池时作为唯一通道，保持与改动前一致。
	if svc.baseURL != "" {
		envCh := imageChannel{
			baseURL: svc.baseURL, apiKey: svc.apiKey, model: svc.model,
			priority: 10, weight: 1, name: "env:MARKETING_IMAGE",
		}
		svc.envChannels = []imageChannel{envCh}
		svc.channels = []imageChannel{envCh}
	}
	return svc
}

type marketingService struct {
	models        interfaces.ModelService
	audit         interfaces.AuditLogService
	brand         MarketingBrandSearcher
	poolRepo      repository.ModelPoolRepository
	modelRepo     interfaces.ModelRepository
	tenantService interfaces.TenantService
	client        *http.Client
	baseURL       string
	apiKey        string
	model         string
	size          string
	// capabilities 是声明出的模型能力（任务81/A70）；未配置 = 仅 text2image。
	capabilities []string
	// mu guards channels & envChannels.
	mu sync.RWMutex
	// channels 是静态回退/单测注入通道列表；有 poolRepo 时运行时实时读库组装。
	channels    []imageChannel
	envChannels []imageChannel
	// health 记录各通道的连续失败与冷却（容器装配期注入共享 HealthStore）。
	health  pool.HealthStore
	alerter pool.Alerter
	// metering 是任务149 的出图计量出口。nil = 不计量（单测/旧装配）。
	metering pool.UsageRecorder
	// budget 是 PROD-P1-11 的 FinOps 月度预算门禁；gateway 为 Arch #5 统一模型入口。
	budget  *BudgetQuotaService
	gateway *ModelGateway
}

// SetBudgetService injects the FinOps monthly budget quota guard (PROD-P1-11).
// Does not mutate an externally shared gateway installed via SetModelGateway.
func (s *marketingService) SetBudgetService(b *BudgetQuotaService) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.budget = b
	if b != nil {
		s.gateway = NewModelGateway(b, nil)
	} else {
		s.gateway = nil
	}
	s.mu.Unlock()
}

// SetModelGateway injects a shared ModelGateway (Arch #5). Passing nil detaches governance.
func (s *marketingService) SetModelGateway(g *ModelGateway) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.gateway = g
	if g != nil {
		s.budget = g.BudgetService()
	} else {
		s.budget = nil
	}
	s.mu.Unlock()
}

func (s *marketingService) getModelGateway() *ModelGateway {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	g := s.gateway
	b := s.budget
	s.mu.RUnlock()
	if g != nil {
		return g
	}
	if b != nil {
		return NewModelGateway(b, nil)
	}
	return nil
}

// SetImagePoolSupport injects shared live ImageGen pool dependencies (任务152/P0-4).
func (s *marketingService) SetImagePoolSupport(
	poolRepo repository.ModelPoolRepository,
	modelRepo interfaces.ModelRepository,
	tenantService interfaces.TenantService,
	health pool.HealthStore,
	alerter pool.Alerter,
) {
	if s == nil {
		return
	}
	s.poolRepo = poolRepo
	s.modelRepo = modelRepo
	s.tenantService = tenantService
	if health != nil {
		s.health = health
	}
	if alerter != nil {
		s.alerter = alerter
	}
}

// SetMetering attaches the usage sink for image generation (任务149).
//
// 出图是非 Token 计量（unit_count = 张数），无法复用聊天的池内上报——那条
// 路径的返回值只有 chat 响应。这里在通道调用前后计时上报，成本按 PerImage
// 单价折算（见 service.EstimateCostMicros）。
func (s *marketingService) SetMetering(sink pool.UsageRecorder) {
	if s == nil {
		return
	}
	s.metering = sink
}

// SetImagePoolChannels replaces the image channel list with the members of the
// workspace's ImageGen pool (任务148).
//
// 装配期调用一次，之后只读——出图是低频操作，不值得每次请求都查库。
// envChannels 是环境变量兜底通道（通常 1 条），排在池成员之后：池配好了就优先
// 用池；池为空则退回环境变量，行为与改动前一致。
//
// 每个成员的 baseURL/apiKey 来自 models.parameters，因此池成员是真实的
// provider 配置，而不是别名——切备后仍然直连该厂商的官方公网地址。
func (s *marketingService) SetImagePoolChannels(envFallback []ImageChannel, poolMembers []ImageChannel) {
	channels := make([]imageChannel, 0, len(poolMembers)+len(envFallback))
	envCopy := make([]imageChannel, 0, len(envFallback))
	for _, ch := range poolMembers {
		channels = append(channels, imageChannel{
			modelID: ch.ModelID, name: ch.Name, provider: ch.Provider,
			baseURL: ch.BaseURL, apiKey: ch.APIKey, model: ch.Upstream,
			priority: ch.Priority, weight: ch.Weight, upstream: ch.Upstream,
		})
	}
	for _, ch := range envFallback {
		envCh := imageChannel{
			modelID: ch.ModelID, name: ch.Name, provider: ch.Provider,
			baseURL: ch.BaseURL, apiKey: ch.APIKey, model: ch.Upstream,
			priority: ch.Priority, weight: ch.Weight, upstream: ch.Upstream,
		}
		channels = append(channels, envCh)
		envCopy = append(envCopy, envCh)
	}
	s.mu.Lock()
	s.channels = channels
	if len(envCopy) > 0 {
		s.envChannels = envCopy
	}
	s.mu.Unlock()
}

// ImageChannel 是一个可出图的上游通道（base_url + key + 模型名）。
//
// 导出是为了让容器在装配期把 ImageGen 池成员传进来（任务148）。字段与内部
// imageChannel 一一对应；服务内部仍用未导出的别名以保持既有调用点不变。
type ImageChannel struct {
	// ModelID 是 models.id；环境变量兜底通道为空。
	ModelID  string
	Name     string
	Provider string
	BaseURL  string
	APIKey   string
	Upstream string
	Priority int
	Weight   int
}

// imageChannel 是一个可出图的上游通道（base_url + key + 模型名）。
type imageChannel struct {
	// modelID 是 models.id（池成员）；环境变量通道为空——它不对应 models 行，
	// 因此它不会出现在计量里，也不会被写成 pool:<id>。
	modelID  string
	name     string
	provider string
	baseURL  string
	apiKey   string
	model    string
	priority int
	weight   int
	upstream string
}

func firstNonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func (s *marketingService) ImageConfigured() bool {
	if s == nil {
		return false
	}
	// 自建/兼容网关可能不需要 key：只要配了 base_url 就认为可用。
	if s.baseURL != "" {
		return true
	}
	s.mu.RLock()
	hasStatic := len(s.channels) > 0
	s.mu.RUnlock()
	if hasStatic {
		return true
	}
	if s.poolRepo != nil && s.modelRepo != nil && s.tenantService != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if chans, _, _, _, _, ok := s.livePoolConfig(ctx); ok && len(chans) > 0 {
			return true
		}
	}
	return false
}

// ImageCapabilities returns the declared capability list (任务81/A70)。
func (s *marketingService) ImageCapabilities() []string {
	if len(s.capabilities) > 1 {
		return append([]string(nil), s.capabilities...)
	}
	// 当部署方未通过 MARKETING_IMAGE_CAPABILITIES 显式覆盖、且改由 Web UI
	// 默认 ImageGen 模型池驱动出图时，默认开放 text2image + image2image，
	// 以便画布「继续改」与文生图技能可直接工作；无池/单测零值场景仍保守返回 text2image（A70③）。
	if strings.TrimSpace(os.Getenv("MARKETING_IMAGE_CAPABILITIES")) == "" &&
		s.baseURL == "" &&
		s.poolRepo != nil && s.modelRepo != nil && s.tenantService != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if chans, _, _, _, _, ok := s.livePoolConfig(ctx); ok && len(chans) > 0 {
			return []string{MarketingCapabilityText2Image, MarketingCapabilityImage2Image}
		}
	}
	if len(s.capabilities) == 0 {
		return []string{MarketingCapabilityText2Image}
	}
	return append([]string(nil), s.capabilities...)
}

// HasImageCapability reports whether a capability is declared.
func (s *marketingService) HasImageCapability(name string) bool {
	for _, c := range s.ImageCapabilities() {
		if c == name {
			return true
		}
	}
	return false
}

func (s *marketingService) EnhancePrompt(
	ctx context.Context, in types.MarketingPromptInput,
) (*types.MarketingPromptResult, error) {
	if err := in.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrMarketingInvalid, err.Error())
	}
	// Arch #5: Enforce FinOps budget pre-flight BEFORE brand KB search and model resolution.
	if gw := s.getModelGateway(); gw != nil {
		var gwDec *ModelAccessDecision
		var gwErr error
		ctx, gwDec, gwErr = gw.PreFlight(ctx, ModelAccessRequest{
			Scene:          types.SceneMarketingImage,
			ModelType:      types.ModelTypeKnowledgeQA,
			ModelID:        strings.TrimSpace(in.ModelID),
			AllowDowngrade: true,
		})
		if gwErr != nil {
			return nil, gwErr
		}
		defer gwDec.Release()
		if gwDec.EffectiveModelID != "" {
			in.ModelID = gwDec.EffectiveModelID
		}
	}
	// 品牌规范：可以从部门知识库检索，也可以由调用方直接给文本；两者合并。
	if strings.TrimSpace(in.BrandKBID) != "" {
		brandText, err := s.brandGuidelines(ctx, in.BrandKBID)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.BrandText) != "" {
			in.BrandText += "\n\n"
		}
		in.BrandText += brandText
	}
	if s.models == nil {
		return nil, fmt.Errorf("%w: the model service is unavailable", ErrMarketingInvalid)
	}
	modelID := strings.TrimSpace(in.ModelID)
	if modelID == "" {
		modelID = firstActiveChatModel(ctx, s.models)
	}
	if modelID == "" {
		return nil, fmt.Errorf("%w: no chat model is available; configure one or pass model_id",
			ErrMarketingInvalid)
	}
	model, err := s.models.GetChatModel(ctx, modelID)
	if err != nil {
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: cannot load chat model %q", ErrMarketingInvalid, modelID)
	}
	if model == nil {
		return nil, fmt.Errorf("%w: cannot load chat model %q", ErrMarketingInvalid, modelID)
	}
	resp, err := model.Chat(ctx, []chat.Message{
		{Role: "system", Content: marketingPromptSystem},
		{Role: "user", Content: marketingPromptBrief(&in)},
	}, &chat.ChatOptions{Temperature: 0.4})
	if err != nil {
		return nil, fmt.Errorf("%w: prompt enhancement failed: %s", ErrMarketingInvalid, err.Error())
	}
	prompt, rationale := parseMarketingPrompt(resp.Content)
	if prompt == "" {
		return nil, fmt.Errorf("%w: the model returned an empty prompt", ErrMarketingInvalid)
	}
	result := &types.MarketingPromptResult{
		Prompt: prompt, Rationale: rationale,
		BrandApplied: strings.TrimSpace(in.BrandText) != "",
		ModelID:      modelID,
	}
	s.logAudit(ctx, types.AuditActionMarketingPromptEnhanced, map[string]any{
		"channel": in.Channel, "model_id": modelID,
		"brief_chars": len([]rune(in.Brief)), "brand_chars": len([]rune(in.BrandText)),
		"brand_kb_id": in.BrandKBID, "prompt_chars": len([]rune(prompt)),
	})
	return result, nil
}

// 品牌检索参数：品牌规范是短文档，关键词命中足够，且不要求该库配向量模型。
const (
	brandSearchQuery = "品牌规范 视觉识别 色彩 字体 logo 使用规范"
	brandMatchCount  = 5
	brandMaxRunes    = 4000
)

// brandGuidelines 从部门知识库取品牌规范文本。
// 访问控制由路由的 KBAccessRead 守卫完成（跨部门/共享库走同一套授权），
// 服务层只负责检索与裁剪。
func (s *marketingService) brandGuidelines(ctx context.Context, kbID string) (string, error) {
	if s.brand == nil {
		return "", fmt.Errorf("%w: brand knowledge base search is unavailable", ErrMarketingInvalid)
	}
	results, err := s.brand.HybridSearch(ctx, kbID, types.SearchParams{
		QueryText: brandSearchQuery, MatchCount: brandMatchCount, DisableVectorMatch: true,
	})
	if err != nil {
		return "", fmt.Errorf("%w: brand knowledge base search failed: %s",
			ErrMarketingInvalid, err.Error())
	}
	var parts []string
	total := 0
	for _, r := range results {
		if r == nil || total >= brandMaxRunes {
			continue
		}
		runes := []rune(strings.TrimSpace(r.Content))
		if len(runes) == 0 {
			continue
		}
		if remain := brandMaxRunes - total; len(runes) > remain {
			runes = runes[:remain]
		}
		parts = append(parts, string(runes))
		total += len(runes)
	}
	if len(parts) == 0 {
		return "", fmt.Errorf(
			"%w: the brand knowledge base has no matching guidelines; index a brand document first",
			ErrMarketingInvalid)
	}
	return strings.Join(parts, "\n---\n"), nil
}

func (s *marketingService) livePoolConfig(ctx context.Context) (
	channels []imageChannel,
	poolID string,
	poolName string,
	failureThreshold int,
	cooldown time.Duration,
	ok bool,
) {
	if s == nil || s.poolRepo == nil || s.modelRepo == nil || s.tenantService == nil {
		return nil, "", "", 0, 0, false
	}
	root, err := s.tenantService.GetCompanyRootTenant(ctx)
	if err != nil || root == nil {
		return nil, "", "", 0, 0, false
	}
	p, err := s.poolRepo.GetDefault(ctx, root.ID, types.ModelTypeImageGen)
	if err != nil || p == nil || !p.Enabled {
		return nil, "", "", 0, 0, false
	}
	members, err := s.poolRepo.Members(ctx, p.ID)
	if err != nil || len(members) == 0 {
		return nil, "", "", 0, 0, false
	}
	for _, member := range members {
		if !member.Enabled {
			continue
		}
		model, err := s.modelRepo.GetByID(ctx, p.TenantID, member.ModelID)
		if err != nil || model == nil || strings.TrimSpace(model.Parameters.BaseURL) == "" {
			continue
		}
		channels = append(channels, imageChannel{
			modelID:  model.ID,
			name:     model.Name,
			provider: model.Parameters.Provider,
			baseURL:  strings.TrimRight(strings.TrimSpace(model.Parameters.BaseURL), "/"),
			apiKey:   strings.TrimSpace(model.Parameters.APIKey),
			model:    model.EffectiveUpstreamModel(),
			upstream: model.EffectiveUpstreamModel(),
			priority: member.Priority,
			weight:   member.Weight,
		})
	}
	if len(channels) == 0 {
		return nil, "", "", 0, 0, false
	}
	threshold := p.FailureThreshold
	if threshold <= 0 {
		threshold = 2
	}
	cooldownSec := p.CooldownSeconds
	if cooldownSec <= 0 {
		cooldownSec = 60
	}
	return channels, p.ID, p.Name, threshold, time.Duration(cooldownSec) * time.Second, true
}

func (s *marketingService) GenerateImage(
	ctx context.Context, in types.MarketingImageInput,
) (*types.MarketingImageResult, error) {
	if err := in.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrMarketingInvalid, err.Error())
	}
	// PROD-P1-11 + Arch #5: Enforce FinOps budget governance via unified ModelGateway.
	if gw := s.getModelGateway(); gw != nil {
		var gwDec *ModelAccessDecision
		var gwErr error
		ctx, gwDec, gwErr = gw.PreFlight(ctx, ModelAccessRequest{
			Scene:          types.SceneMarketingImage,
			ModelType:      types.ModelTypeImageGen,
			AllowDowngrade: false,
		})
		if gwErr != nil {
			return nil, gwErr
		}
		defer gwDec.Release()
	}
	// 实时解析 ImageGen 默认池；无池/无可用成员时退回静态/环境变量通道。
	var (
		poolID      string
		poolName    string
		threshold   = 2
		cooldown    = 60 * time.Second
		ordered     []imageChannel
		sched       *pool.Scheduler
		liveEnabled bool
	)
	if liveChans, pID, pName, th, cd, ok := s.livePoolConfig(ctx); ok && len(liveChans) > 0 {
		liveEnabled = true
		poolID, poolName, threshold, cooldown = pID, pName, th, cd
		s.mu.RLock()
		envFallback := append([]imageChannel(nil), s.envChannels...)
		s.mu.RUnlock()
		combined := make([]imageChannel, 0, len(liveChans)+len(envFallback))
		combined = append(combined, liveChans...)
		for _, envCh := range envFallback {
			// 环境变量兜底排在所有池成员之后
			envCh.priority = -1
			combined = append(combined, envCh)
		}
		poolMembers := make([]pool.Member, 0, len(combined))
		byKey := make(map[string]imageChannel, len(combined))
		for _, ch := range combined {
			key := ch.healthKey()
			byKey[key] = ch
			poolMembers = append(poolMembers, pool.Member{
				ID:            key,
				Name:          ch.name,
				Provider:      ch.provider,
				UpstreamModel: firstNonEmpty(ch.upstream, ch.model),
				Priority:      ch.priority,
				Weight:        ch.weight,
			})
		}
		sched = pool.NewScheduler(pool.Config{
			PoolID:           poolID,
			PoolName:         poolName,
			Members:          poolMembers,
			FailureThreshold: threshold,
			CooldownSeconds:  int(cooldown / time.Second),
			Health:           s.health,
			Alerter:          s.alerter,
		})
		for _, m := range sched.Order(ctx, "") {
			if ch, exists := byKey[m.ID]; exists {
				ordered = append(ordered, ch)
			}
		}
	} else {
		if !s.ImageConfigured() {
			return nil, fmt.Errorf("%w: set MARKETING_IMAGE_BASE_URL and MARKETING_IMAGE_API_KEY",
				ErrMarketingUnavailable)
		}
		ordered = s.orderedChannels(ctx)
	}

	var (
		lastErr      error
		failoverFrom string
	)
	for _, ch := range ordered {
		started := time.Now()
		result, err := s.generateOnChannel(ctx, ch, in)
		// 任务149：每次真实出图尝试都记一行（失败也记），unit_count 记张数。
		s.recordImageUsage(ctx, ch, poolID, failoverFrom, time.Since(started), err)
		if err == nil {
			if liveEnabled && sched != nil {
				sched.RecordSuccess(ctx, ch.healthKey())
			} else if s.health != nil {
				s.health.RecordSuccess(ctx, ch.healthKey())
			}
			return result, nil
		}
		lastErr = err
		outcome := classifyImageError(err)
		if outcome == pool.OutcomeFatal {
			// 调用方参数错或请求取消：不触发冷却也不切备
			return nil, err
		}
		if liveEnabled && sched != nil {
			sched.RecordFailure(ctx, ch.healthKey(), outcome, err.Error())
		} else if s.health != nil {
			s.health.RecordFailure(ctx, ch.healthKey(), outcome, err.Error(), threshold, cooldown)
		}
		if failoverFrom == "" && ch.modelID != "" {
			failoverFrom = ch.modelID
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%w: no image channel is configured", ErrMarketingUnavailable)
	}
	return nil, lastErr
}

// healthKey 是冷却状态的键：池成员用 models.id，环境变量通道用固定前缀。
// 两者都不含 "pool:<id>"——池本身从不作为计量或冷却单位。
func (c imageChannel) healthKey() string {
	if c.modelID != "" {
		return c.modelID
	}
	return "env:" + c.baseURL
}

// recordImageUsage 上报一次出图尝试（任务149：marketing_image，unit_count = 张数）。
//
// 环境变量兜底通道不对应 models 行（modelID 为空），跳过——没有 models.id
// 的归因等于编造。池成员的归属与成本按成员自己的单价计算。
func (s *marketingService) recordImageUsage(
	ctx context.Context, ch imageChannel, poolID, failoverFrom string, duration time.Duration, err error,
) {
	if s == nil || s.metering == nil || ch.modelID == "" {
		return
	}
	units := int64(0)
	if err == nil {
		units = 1 // 一次成功调用出一张图（payload 里固定 n=1）
	}
	if types.SceneFromContext(ctx) == "" {
		ctx = types.WithUsageScene(ctx, types.SceneMarketingImage)
	}
	s.metering.RecordUsage(ctx, pool.UsageRecord{
		MemberID:      ch.modelID,
		MemberName:    ch.name,
		Provider:      ch.provider,
		UpstreamModel: firstNonEmpty(ch.upstream, ch.model),
		PoolID:        poolID,
		FailoverFrom:  failoverFrom,
		Duration:      duration,
		ModelType:     types.ModelTypeImageGen,
		UnitCount:     units,
		Err:           err,
	})
}

// orderedChannels 返回本轮应尝试的通道顺序（用于静态注入/测试）。
func (s *marketingService) orderedChannels(ctx context.Context) []imageChannel {
	s.mu.RLock()
	channels := append([]imageChannel(nil), s.channels...)
	s.mu.RUnlock()
	if len(channels) == 0 {
		if s.baseURL != "" {
			return []imageChannel{{
				baseURL: s.baseURL, apiKey: s.apiKey, model: s.model,
				priority: 10, weight: 1, name: "env:MARKETING_IMAGE",
			}}
		}
		return nil
	}
	if len(channels) == 1 {
		return channels
	}
	healthy := make([]imageChannel, 0, len(channels))
	var cooling []imageChannel
	var snapshot map[string]pool.Health
	if s.health != nil {
		ids := make([]string, 0, len(channels))
		for _, ch := range channels {
			ids = append(ids, ch.healthKey())
		}
		snapshot = s.health.Snapshot(ctx, ids)
	}
	for _, ch := range channels {
		if snapshot != nil && snapshot[ch.healthKey()].Cooling {
			cooling = append(cooling, ch)
			continue
		}
		healthy = append(healthy, ch)
	}
	if len(healthy) == 0 {
		// 全池冷却：仍然挑一个试探，避免整段时间不能出图。
		return cooling[:1]
	}
	sort.SliceStable(healthy, func(i, j int) bool {
		if healthy[i].priority != healthy[j].priority {
			return healthy[i].priority > healthy[j].priority
		}
		left := healthy[i].weight
		if left <= 0 {
			left = 1
		}
		right := healthy[j].weight
		if right <= 0 {
			right = 1
		}
		return left > right
	})
	return healthy
}

// isAgnesImageChannel 判断当前出图通道是否属于 Agnes Image 协议。
// 命中规则：baseURL host 为 agnes-ai.com（或其子域名），或模型名以 agnes-image 开头。
func isAgnesImageChannel(ch imageChannel, model string) bool {
	effectiveModel := firstNonEmpty(model, firstNonEmpty(ch.upstream, ch.model))
	if strings.HasPrefix(strings.ToLower(effectiveModel), "agnes-image") {
		return true
	}
	rawURL := strings.TrimSpace(ch.baseURL)
	if rawURL == "" {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" && !strings.Contains(rawURL, "://") {
		if u2, err2 := url.Parse("https://" + rawURL); err2 == nil {
			host = strings.ToLower(u2.Hostname())
		}
	}
	return host == "agnes-ai.com" || strings.HasSuffix(host, ".agnes-ai.com")
}

// buildImageGenerationPayload 按目标通道协议组装 /images/generations 请求体。
// Agnes Image 2.x 禁止顶层 response_format：文生图使用 return_base64=true，
// 图生图/多图合成将 image 与 response_format 放入 extra_body；
// 其他标准 OpenAI 兼容通道维持既有顶层字段不变。
func buildImageGenerationPayload(
	ch imageChannel, model, size string, in types.MarketingImageInput,
) map[string]any {
	size = strings.TrimSpace(size)
	if types.IsImageSizeTier(size) {
		size = strings.ToUpper(size)
	}
	ratio := strings.TrimSpace(in.Ratio)
	// 当明确传入精确 WxH（非 1K/2K/3K/4K 档位）时不再发送 ratio，避免尺寸与比例参数冲突。
	if ratio != "" && size != "" && !types.IsImageSizeTier(size) {
		ratio = ""
	}
	if isAgnesImageChannel(ch, model) {
		payload := map[string]any{
			"model":  model,
			"prompt": in.Prompt,
		}
		if size != "" {
			payload["size"] = size
		}
		if ratio != "" {
			payload["ratio"] = ratio
		}
		if len(in.ReferenceImages) > 0 {
			refs := append([]string(nil), in.ReferenceImages...)
			payload["extra_body"] = map[string]any{
				"image":           refs,
				"response_format": "b64_json",
			}
		} else {
			payload["return_base64"] = true
		}
		return payload
	}

	payload := map[string]any{
		"model":           model,
		"prompt":          in.Prompt,
		"n":               1,
		"size":            size,
		"response_format": "b64_json",
	}
	// 任务77：档位 + 宽高比（1K/16:9 → 实测 1312x736）；精确 WxH 下不传。
	if ratio != "" {
		payload["ratio"] = ratio
	}
	// 标准 OpenAI 兼容通道：图生图带顶层 image。
	if len(in.ReferenceImages) > 0 {
		payload["image"] = append([]string(nil), in.ReferenceImages...)
	}
	return payload
}

// generateOnChannel 在一个具体通道上执行一次出图请求。
func (s *marketingService) generateOnChannel(
	ctx context.Context, ch imageChannel, in types.MarketingImageInput,
) (*types.MarketingImageResult, error) {
	model := firstNonEmpty(in.Model, firstNonEmpty(ch.upstream, ch.model))
	size := firstNonEmpty(in.Size, s.size)
	// 只传 ratio 未传 size 时，若默认尺寸不是档位（如 1024x1024），自动切到 1K 档位避免方图与比例冲突。
	if strings.TrimSpace(in.Size) == "" && strings.TrimSpace(in.Ratio) != "" && !types.IsImageSizeTier(s.size) {
		size = "1K"
	}
	// 档位尺寸统一成大写（1k → 1K）：provider 只认大写档位。
	if types.IsImageSizeTier(size) {
		size = strings.ToUpper(size)
	}
	if strings.TrimSpace(size) != "" && !types.IsImageSizeTier(size) {
		in.Ratio = ""
	}
	payload := buildImageGenerationPayload(ch, model, size, in)
	reqBody, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot encode the request", ErrMarketingInvalid)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		ch.baseURL+"/images/generations", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid image endpoint", ErrMarketingUnavailable)
	}
	req.Header.Set("Content-Type", "application/json")
	if ch.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+ch.apiKey)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil, fmt.Errorf("%w: %w", ErrMarketingUnavailable, context.Canceled)
			}
			return nil, fmt.Errorf("%w: image request timed out", ErrMarketingUnavailable)
		}
		// 不回显 URL/密钥。
		return nil, fmt.Errorf("%w: image request failed", ErrMarketingUnavailable)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: image endpoint returned HTTP %d: %s",
			ErrMarketingUnavailable, resp.StatusCode, clipRunes(string(body), 300))
	}
	var parsed struct {
		Data []struct {
			B64JSON       string `json:"b64_json"`
			URL           string `json:"url"`
			RevisedPrompt string `json:"revised_prompt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Data) == 0 {
		return nil, fmt.Errorf("%w: unexpected image response", ErrMarketingUnavailable)
	}
	item := parsed.Data[0]
	b64 := item.B64JSON
	mediaType := ""
	if b64 == "" && item.URL != "" {
		// 有些厂商只回 URL：服务端取回后转 base64，避免前端直连第三方。
		fetched, sniffed, err := s.fetchImage(ctx, item.URL)
		if err != nil {
			return nil, err
		}
		b64 = base64.StdEncoding.EncodeToString(fetched)
		mediaType = sniffed
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return nil, fmt.Errorf("%w: the provider returned no image bytes", ErrMarketingUnavailable)
	}
	if len(raw) > 32<<20 {
		return nil, fmt.Errorf("%w: the generated image is too large", ErrMarketingUnavailable)
	}
	if mediaType == "" {
		mediaType = sniffImageMediaType(raw)
	}
	result := s.imageResult(ctx, in, model, size, b64, mediaType, item.RevisedPrompt)
	// 任务148 铁律 2（辅通道）：回传真实命中的通道，供上层归因；
	// 池的标识不会出现在这里。
	if ch.modelID != "" {
		result.ResolvedModelID = ch.modelID
		result.ResolvedModelName = ch.name
	}
	return result, nil
}

// classifyImageError 把出图失败归类成冷却策略（与聊天池同一套语义）。
//
// 出图接口返回的错误文本里带 "HTTP 429"/"HTTP 5xx"/"HTTP 401"，这里按前缀
// 判定即可——不引入新的错误类型，避免与既有 ErrMarketingUnavailable 语义冲突。
func classifyImageError(err error) pool.Outcome {
	if err == nil {
		return pool.OutcomeSuccess
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrMarketingInvalid) {
		return pool.OutcomeFatal
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "HTTP 400"), strings.Contains(msg, "HTTP 404"), strings.Contains(msg, "HTTP 422"):
		return pool.OutcomeFatal
	case strings.Contains(msg, "HTTP 429"), strings.Contains(msg, "HTTP 408"):
		return pool.OutcomeRateLimited
	case strings.Contains(msg, "HTTP 401"), strings.Contains(msg, "HTTP 402"),
		strings.Contains(msg, "HTTP 403"):
		return pool.OutcomeUnauthorized
	case strings.Contains(msg, "HTTP 5"):
		return pool.OutcomeUnavailable
	}
	return pool.OutcomeUnavailable
}

func (s *marketingService) imageResult(
	ctx context.Context, in types.MarketingImageInput, model, size, b64, mediaType, revised string,
) *types.MarketingImageResult {
	s.logAudit(ctx, types.AuditActionMarketingImageGenerated, map[string]any{
		"model": model, "size": size, "ratio": in.Ratio,
		"reference_images": len(in.ReferenceImages),
		"prompt_chars":     len([]rune(in.Prompt)),
		"media_type":       mediaType, "bytes": base64.StdEncoding.DecodedLen(len(b64)),
	})
	return &types.MarketingImageResult{
		ImageBase64: b64, MediaType: mediaType, Model: model, Size: size,
		Ratio: in.Ratio, ReferenceCount: len(in.ReferenceImages), RevisedPrompt: revised,
	}
}

// fetchImage pulls a provider-hosted image through the SSRF-safe client.
func (s *marketingService) fetchImage(ctx context.Context, url string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", fmt.Errorf("%w: invalid image URL", ErrMarketingUnavailable)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("%w: cannot fetch the generated image", ErrMarketingUnavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("%w: image download returned HTTP %d", ErrMarketingUnavailable, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil || len(data) == 0 {
		return nil, "", fmt.Errorf("%w: empty image download", ErrMarketingUnavailable)
	}
	return data, sniffImageMediaType(data), nil
}

// sniffImageMediaType decides the media type from magic bytes.
func sniffImageMediaType(data []byte) string {
	switch {
	case len(data) > 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	case len(data) > 3 && data[0] == 0xFF && data[1] == 0xD8:
		return "image/jpeg"
	case len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	}
	return "application/octet-stream"
}

// parseMarketingPrompt accepts strict JSON or a fenced/embedded JSON object.
func parseMarketingPrompt(raw string) (prompt, rationale string) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		if j := strings.LastIndex(s, "```"); j >= 0 {
			s = s[:j]
		}
		s = strings.TrimSpace(s)
	}
	var parsed struct {
		Prompt    string `json:"prompt"`
		Rationale string `json:"rationale"`
	}
	if err := json.Unmarshal([]byte(s), &parsed); err == nil && parsed.Prompt != "" {
		return strings.TrimSpace(parsed.Prompt), strings.TrimSpace(parsed.Rationale)
	}
	// 模型偶尔只给提示词本身：当成 prompt 用，不让运营白跑一次。
	return s, ""
}

// firstActiveChatModel returns the first active KnowledgeQA model of the tenant.
func firstActiveChatModel(ctx context.Context, models interfaces.ModelService) string {
	list, err := models.ListModels(ctx)
	if err != nil {
		return ""
	}
	for _, m := range list {
		if m == nil || m.DeletedAt.Valid || m.Status != types.ModelStatusActive {
			continue
		}
		if m.Type == types.ModelTypeKnowledgeQA {
			return m.ID
		}
	}
	return ""
}

const marketingPromptSystem = `You are a senior art director for enterprise marketing images.
Rewrite the user's brief into ONE English image-generation prompt.
Rules:
- Describe subject, composition, lighting, color palette, negative space for typography, and mood.
- Follow the brand guidelines exactly: colors, typography, logo placement, forbidden elements.
- Do not include third-party logos, celebrities, or watermarks.
- Keep any on-image text under 8 words.
- Output ONLY JSON: {"prompt": "...", "rationale": "one short sentence in Chinese"}`

func marketingPromptBrief(in *types.MarketingPromptInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "用途：%s\n", in.Channel)
	fmt.Fprintf(&b, "需求：%s\n", in.Brief)
	if strings.TrimSpace(in.Style) != "" {
		fmt.Fprintf(&b, "风格：%s\n", in.Style)
	}
	if strings.TrimSpace(in.BrandText) != "" {
		fmt.Fprintf(&b, "品牌规范：\n%s\n", in.BrandText)
	} else {
		b.WriteString("品牌规范：未提供（使用中性、专业的企业视觉风格）\n")
	}
	return b.String()
}

func (s *marketingService) logAudit(ctx context.Context, action types.AuditAction, details map[string]any) {
	if s.audit == nil {
		return
	}
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 {
		return
	}
	payload, _ := json.Marshal(details)
	entry := &types.AuditLog{
		TenantID: caller.TenantID, Action: action,
		ScopeType: "marketing", ScopeID: caller.UserID, Outcome: types.AuditOutcomeSuccess,
		Details: types.JSON(payload),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "marketing audit failed: action=%s err=%v", action, err)
	}
}
