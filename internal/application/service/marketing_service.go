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
	"os"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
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

// NewMarketingService constructs the service.
func NewMarketingService(
	models interfaces.ModelService, audit interfaces.AuditLogService, brand MarketingBrandSearcher,
) MarketingService {
	config := utils.DefaultSSRFSafeHTTPClientConfig()
	// 出图耗时实测 1K 约 10-30s，官方说最长 60-360s（4K 更慢）——
	// 90s 会把正常请求掐死（交付单风险表）。放宽到 6 分钟。
	config.Timeout = 6 * time.Minute
	config.MaxRedirects = 0
	return &marketingService{
		models: models, audit: audit, brand: brand,
		client:  utils.NewSSRFSafeHTTPClient(config),
		baseURL: strings.TrimRight(strings.TrimSpace(os.Getenv("MARKETING_IMAGE_BASE_URL")), "/"),
		apiKey:  strings.TrimSpace(os.Getenv("MARKETING_IMAGE_API_KEY")),
		model:   firstNonEmpty(os.Getenv("MARKETING_IMAGE_MODEL"), "gpt-image-1"),
		size:    firstNonEmpty(os.Getenv("MARKETING_IMAGE_SIZE"), "1024x1024"),
		// 任务81/A70：能力声明（逗号分隔），默认 text2image。
		capabilities: parseMarketingCapabilities(os.Getenv("MARKETING_IMAGE_CAPABILITIES")),
	}
}

type marketingService struct {
	models  interfaces.ModelService
	audit   interfaces.AuditLogService
	brand   MarketingBrandSearcher
	client  *http.Client
	baseURL string
	apiKey  string
	model   string
	size    string
	// capabilities 是声明出的模型能力（任务81/A70）；未配置 = 仅 text2image。
	capabilities []string
}

func firstNonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func (s *marketingService) ImageConfigured() bool {
	// 自建/兼容网关可能不需要 key：只要配了 base_url 就认为可用。
	return s.baseURL != ""
}

// ImageCapabilities returns the declared capability list (任务81/A70)。
func (s *marketingService) ImageCapabilities() []string {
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
	if err != nil || model == nil {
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

func (s *marketingService) GenerateImage(
	ctx context.Context, in types.MarketingImageInput,
) (*types.MarketingImageResult, error) {
	if err := in.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrMarketingInvalid, err.Error())
	}
	if !s.ImageConfigured() {
		return nil, fmt.Errorf("%w: set MARKETING_IMAGE_BASE_URL and MARKETING_IMAGE_API_KEY",
			ErrMarketingUnavailable)
	}
	model := firstNonEmpty(in.Model, s.model)
	size := firstNonEmpty(in.Size, s.size)
	// 档位尺寸统一成大写（1k → 1K）：provider 只认大写档位。
	if types.IsImageSizeTier(size) {
		size = strings.ToUpper(size)
	}
	payload := map[string]any{
		"model": model, "prompt": in.Prompt, "n": 1, "size": size, "response_format": "b64_json",
	}
	// 任务77：档位 + 宽高比（1K/16:9 → 实测 1312x736）；精确 WxH 下不传。
	if in.Ratio != "" {
		payload["ratio"] = in.Ratio
	}
	// 任务77：图生图必须带输入图，否则是纯文生图。顶层 image 实测可用
	// （交付单实测记录 3），不必塞 extra_body。
	if len(in.ReferenceImages) > 0 {
		payload["image"] = in.ReferenceImages
	}
	reqBody, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot encode the request", ErrMarketingInvalid)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		s.baseURL+"/images/generations", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid image endpoint", ErrMarketingUnavailable)
	}
	req.Header.Set("Content-Type", "application/json")
	if s.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+s.apiKey)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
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
	return s.imageResult(ctx, in, model, size, b64, mediaType, item.RevisedPrompt), nil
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
