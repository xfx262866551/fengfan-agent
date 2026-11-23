package chatpipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/common"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	rewriteCacheCapacity = 2048
	rewriteCacheTTL      = 15 * time.Minute
)

type cachedRewriteResult struct {
	RewriteQuery string
	Intent       types.QueryIntent
}

// errRewriteOutputUnparseable marks a model reply whose structured fields the
// parser could not recover. GetOrLoad treats it as a failed load: nothing is
// cached, the turn keeps the original query, and the next request for the same
// key retries a real model call instead of inheriting the garbage.
var errRewriteOutputUnparseable = errors.New("query rewrite output is not parseable")

// PluginQueryUnderstand performs query rewriting and intent classification.
// It uses conversation history and an LLM to optimise the user's original query
// and determine the downstream pipeline behaviour.
type PluginQueryUnderstand struct {
	modelService     interfaces.ModelService
	messageService   interfaces.MessageService
	memoryService    interfaces.MemoryService
	config           *config.Config
	rewriteCache     *common.TTLLRU[cachedRewriteResult]
	rewriteCacheOnce sync.Once
}

var rewriteImageSepPattern = regexp.MustCompile(`(?s)^(.*?)\s*\n?---\n(.*)$`)

type queryUnderstandOutput struct {
	RewriteQuery     string            `json:"rewrite_query"`
	Intent           types.QueryIntent `json:"intent"`
	ImageDescription string            `json:"image_description"`
}

// NewPluginQueryUnderstand creates a new query-understanding plugin instance
// and registers it with the event manager.
func NewPluginQueryUnderstand(eventManager *EventManager,
	modelService interfaces.ModelService, messageService interfaces.MessageService,
	memoryService interfaces.MemoryService,
	config *config.Config,
) *PluginQueryUnderstand {
	res := &PluginQueryUnderstand{
		modelService:   modelService,
		messageService: messageService,
		memoryService:  memoryService,
		config:         config,
	}
	eventManager.Register(res)
	return res
}

// ActivationEvents returns the list of event types this plugin responds to.
func (p *PluginQueryUnderstand) ActivationEvents() []types.EventType {
	return []types.EventType{types.QUERY_UNDERSTAND}
}

// OnEvent processes triggered events.
// Handles three input combinations:
//   - Text only: standard rewrite + intent classification (uses chat model)
//   - Text + images: multimodal rewrite + intent + image description (uses VLM/vision model)
//   - Images only: multimodal analysis + intent + image description (uses VLM/vision model)
func (p *PluginQueryUnderstand) OnEvent(ctx context.Context,
	eventType types.EventType, chatManage *types.ChatManage, next func() *PluginError,
) *PluginError {
	chatManage.RewriteQuery = chatManage.Query

	hasImages := len(chatManage.Images) > 0
	needRewrite := chatManage.EnableRewrite
	if !needRewrite && !hasImages {
		pipelineInfo(ctx, "QueryUnderstand", "skip", map[string]interface{}{
			"session_id": chatManage.SessionID,
			"reason":     "rewrite_disabled_no_images",
		})
		return next()
	}

	pipelineInfo(ctx, "QueryUnderstand", "input", map[string]interface{}{
		"session_id":     chatManage.SessionID,
		"tenant_id":      chatManage.TenantID,
		"user_query":     chatManage.Query,
		"has_images":     hasImages,
		"enable_rewrite": chatManage.EnableRewrite,
	})

	// --- Load and prepare conversation history ---
	var historyList []*types.History
	if len(chatManage.History) > 0 || chatManage.HistoryLoaded {
		historyList = chatManage.History
		pipelineInfo(ctx, "QueryUnderstand", "history_reused", map[string]interface{}{
			"session_id": chatManage.SessionID,
			"rounds":     len(historyList),
		})
	} else {
		historyList = p.loadHistory(ctx, chatManage)
	}

	// --- Select the appropriate model ---
	rewriteModel, useImages := p.selectModel(ctx, chatManage, hasImages)
	if rewriteModel == nil {
		pipelineError(ctx, "QueryUnderstand", "get_model", map[string]interface{}{
			"session_id": chatManage.SessionID,
		})
		return next()
	}

	memBg := p.memoryBackground(ctx, chatManage)
	// --- Build prompts ---
	systemContent, userContent := p.buildPromptsWithMemory(chatManage, historyList, memBg)

	userMsg := chat.Message{Role: "user", Content: userContent}
	if useImages {
		userMsg.Images = chatManage.Images
	}

	// Reasoning-capable models (e.g. glm-5.3-flash) can spend ~240 reasoning tokens
	// before emitting JSON, so 512 avoids mid-JSON truncation without inflating normal outputs.
	maxTokens := 512
	if useImages {
		// The image prompt asks for the full OCR text in image_description.
		// At 500 tokens a text-heavy screenshot cut the JSON off, the parse
		// failed, and the turn lost its rewrite, intent and description.
		maxTokens = 2048
	}

	thinking := false
	rewriteMsgs := []chat.Message{
		{Role: "system", Content: systemContent},
		userMsg,
	}
	rewriteOpts := &chat.ChatOptions{
		Temperature:         0.3,
		MaxCompletionTokens: maxTokens,
		Thinking:            &thinking,
	}
	fp := chat.PromptPrefixFingerprint(rewriteMsgs, rewriteOpts)
	rewriteModelID := rewriteModel.GetModelID()
	if rewriteModelID == "" {
		if chatManage.QueryUnderstandModelID != "" {
			rewriteModelID = chatManage.QueryUnderstandModelID
		} else {
			rewriteModelID = chatManage.ChatModelID
		}
	}
	if rewriteModelID != "" && fp != "" {
		rewriteOpts.PromptCacheKey = chat.BuildPromptCacheKey(
			chatManage.TenantID, rewriteModelID, "query_rewrite", fp,
		)
	}

	canCache := chatManage.EnableRewrite && len(historyList) == 0 && !hasImages &&
		len(chatManage.Attachments) == 0 && memBg == ""
	var rawOutput string
	var cacheHit bool
	if canCache {
		cache := p.ensureRewriteCache()
		cacheKey := buildRewriteCacheKey(chatManage.TenantID, rewriteModelID, chatManage.Language, fp,
			p.rewriteUserPromptTemplate(chatManage), chatManage.Query, time.Now().Format("2006-01-02"))
		if cacheKey != "" && cache != nil {
			// GetOrLoad 单飞：同一键的并发请求只调一次 LLM，其余等待共享结果。
			var loadErr error
			var result cachedRewriteResult
			result, cacheHit, loadErr = cache.GetOrLoad(ctx, cacheKey,
				func(loadCtx context.Context) (cachedRewriteResult, error) {
					modelCtx := types.WithLLMCallMetadata(loadCtx, "query_rewrite", fp)
					response, err := rewriteModel.Chat(modelCtx, rewriteMsgs, rewriteOpts)
					if err != nil {
						return cachedRewriteResult{}, err
					}
					// 仅领跑者执行到此处；rawOutput 为当前请求栈上局部变量，仅用于领跑者日志，无数据竞争。
					rawOutput = response.Content
					parsed, ok := parseRewriteOutput(response.Content)
					if !ok {
						return cachedRewriteResult{}, errRewriteOutputUnparseable
					}
					return parsed, nil
				})
			switch {
			case loadErr == nil:
				if result.RewriteQuery != "" {
					chatManage.RewriteQuery = result.RewriteQuery
				}
				chatManage.Intent = result.Intent
			case errors.Is(loadErr, errRewriteOutputUnparseable):
				// 与未缓存路径一致：保留原始 query/intent，继续走完本插件。
			default:
				pipelineError(ctx, "QueryUnderstand", "model_call", map[string]interface{}{
					"session_id": chatManage.SessionID,
					"error":      loadErr.Error(),
				})
				return next()
			}
		}
	} else {
		// --- Call model ---
		modelCtx := types.WithLLMCallMetadata(ctx, "query_rewrite", fp)
		response, err := rewriteModel.Chat(modelCtx, rewriteMsgs, rewriteOpts)
		if err != nil {
			pipelineError(ctx, "QueryUnderstand", "model_call", map[string]interface{}{
				"session_id": chatManage.SessionID,
				"error":      err.Error(),
			})
			return next()
		}
		rawOutput = response.Content
		// --- Parse structured output ---
		p.parseOutput(chatManage, rawOutput)
	}

	// Persist image description asynchronously — this DB write does not affect
	// the current pipeline result, so it can run in the background.
	if chatManage.ImageDescription != "" && chatManage.UserMessageID != "" {
		go p.updateUserMessageImageCaption(context.WithoutCancel(ctx), chatManage)
	}

	// --- Apply intent-specific prompt guidance or system prompt override ---
	if !chatManage.NeedsRetrieval() && p.config != nil && p.config.Conversation != nil {
		if chatManage.Intent == types.IntentFollowUp || chatManage.Intent == types.IntentSummarize {
			if applyIntentTurnGuidance(chatManage, p.config.Conversation.IntentSystemPrompts) {
				pipelineInfo(ctx, "QueryUnderstand", "turn_guidance", map[string]interface{}{
					"session_id": chatManage.SessionID,
					"intent":     chatManage.Intent,
				})
			}
		} else if applyIntentPromptOverride(chatManage, p.config.Conversation.IntentSystemPrompts) {
			pipelineInfo(ctx, "QueryUnderstand", "prompt_override", map[string]interface{}{
				"session_id": chatManage.SessionID,
				"intent":     chatManage.Intent,
			})
		}
	}

	pipelineInfo(ctx, "QueryUnderstand", "output", map[string]interface{}{
		"session_id":          chatManage.SessionID,
		"rewrite_query":       chatManage.RewriteQuery,
		"intent":              chatManage.Intent,
		"rewrite_cache_hit":   cacheHit,
		"has_image_desc":      chatManage.ImageDescription != "",
		"has_prompt_override": chatManage.SystemPromptOverride != "",
		"has_turn_guidance":   chatManage.TurnGuidance != "",
		"original_output":     rawOutput,
	})
	return next()
}

// updateUserMessageImageCaption writes the generated ImageDescription back to
// the stored user message so that subsequent turns can see it in history.
func (p *PluginQueryUnderstand) updateUserMessageImageCaption(ctx context.Context, chatManage *types.ChatManage) {
	msg, err := p.messageService.GetMessage(ctx, chatManage.SessionID, chatManage.UserMessageID)
	if err != nil {
		pipelineWarn(ctx, "QueryUnderstand", "get_user_message", map[string]interface{}{
			"session_id":      chatManage.SessionID,
			"user_message_id": chatManage.UserMessageID,
			"error":           err.Error(),
		})
		return
	}

	if len(msg.Images) == 0 {
		return
	}

	msg.Images[0].Caption = chatManage.ImageDescription

	if err := p.messageService.UpdateMessageImages(ctx, chatManage.SessionID, chatManage.UserMessageID, msg.Images); err != nil {
		pipelineWarn(ctx, "QueryUnderstand", "update_image_caption", map[string]interface{}{
			"session_id":      chatManage.SessionID,
			"user_message_id": chatManage.UserMessageID,
			"error":           err.Error(),
		})
	}
}

// loadHistory fetches and processes conversation history for rewrite context.
func (p *PluginQueryUnderstand) loadHistory(ctx context.Context, chatManage *types.ChatManage) []*types.History {
	// Honor the multi-turn-disabled signal: chatManage.MaxRounds == 0 is set
	// explicitly by applyAgentOverridesToChatManage when the custom agent has
	// MultiTurnEnabled=false. We must not silently fall back to the global
	// default, otherwise rewrite + image analysis would still pull old turns
	// into the context and leak through chatManage.History.
	if chatManage.MaxRounds <= 0 {
		return nil
	}
	maxRounds := chatManage.MaxRounds

	historyList, err := loadAndProcessHistory(ctx, p.messageService, chatManage.SessionID, maxRounds, 20)
	if err != nil {
		pipelineWarn(ctx, "QueryUnderstand", "history_fetch", map[string]interface{}{
			"session_id": chatManage.SessionID,
			"error":      err.Error(),
		})
		return nil
	}

	chatManage.History = historyList
	chatManage.HistoryLoaded = true

	if len(historyList) > 0 {
		pipelineInfo(ctx, "QueryUnderstand", "history_ready", map[string]interface{}{
			"session_id":     chatManage.SessionID,
			"history_rounds": len(historyList),
		})
	}

	return historyList
}

// selectModel picks the model for query understanding. When images are present
// it prefers a vision-capable model. Returns (model, useImages).
func (p *PluginQueryUnderstand) selectModel(ctx context.Context, chatManage *types.ChatManage, hasImages bool) (chat.Chat, bool) {
	if hasImages {
		if chatManage.ChatModelSupportsVision {
			m, err := p.modelService.GetChatModel(chatManage.ChatModelContext(ctx), chatManage.ChatModelID)
			if err == nil {
				return m, true
			}
			pipelineWarn(ctx, "QueryUnderstand", "vision_model_fallback", map[string]interface{}{
				"session_id": chatManage.SessionID,
				"error":      err.Error(),
			})
		}
		if chatManage.VLMModelID != "" {
			m, err := p.modelService.GetChatModel(ctx, chatManage.VLMModelID)
			if err == nil {
				return m, true
			}
			pipelineWarn(ctx, "QueryUnderstand", "vlm_model_fallback", map[string]interface{}{
				"session_id":   chatManage.SessionID,
				"vlm_model_id": chatManage.VLMModelID,
				"error":        err.Error(),
			})
		}
		pipelineWarn(ctx, "QueryUnderstand", "no_vision_model", map[string]interface{}{
			"session_id": chatManage.SessionID,
		})
	}

	textModelID := chatManage.ChatModelID
	modelCtx := chatManage.ChatModelContext(ctx)
	if chatManage.QueryUnderstandModelID != "" {
		textModelID = chatManage.QueryUnderstandModelID
		modelCtx = ctx
	}
	m, err := p.modelService.GetChatModel(modelCtx, textModelID)
	if err != nil {
		// Fall back to ChatModelID when a dedicated query-understand model was
		// configured but cannot be resolved (e.g. deleted / disabled).
		if chatManage.QueryUnderstandModelID != "" {
			pipelineWarn(ctx, "QueryUnderstand", "query_understand_model_fallback", map[string]interface{}{
				"session_id":                chatManage.SessionID,
				"query_understand_model_id": chatManage.QueryUnderstandModelID,
				"error":                     err.Error(),
			})
			fallbackCtx := chatManage.ChatModelContext(ctx)
			if fallback, fbErr := p.modelService.GetChatModel(fallbackCtx, chatManage.ChatModelID); fbErr == nil {
				return fallback, false
			}
		}
		pipelineError(ctx, "QueryUnderstand", "get_model", map[string]interface{}{
			"session_id":    chatManage.SessionID,
			"chat_model_id": textModelID,
			"error":         err.Error(),
		})
		return nil, false
	}
	return m, false
}

func (p *PluginQueryUnderstand) ensureRewriteCache() *common.TTLLRU[cachedRewriteResult] {
	p.rewriteCacheOnce.Do(func() {
		p.rewriteCache = common.NewTTLLRU[cachedRewriteResult](rewriteCacheCapacity, rewriteCacheTTL)
	})
	return p.rewriteCache
}

// rewriteUserPromptTemplate returns the effective rewrite user-prompt template:
// the agent's custom RewritePromptUser when set, otherwise the tenant/global
// default. buildPromptsWithMemory renders it; buildRewriteCacheKey hashes the
// raw template, which is sufficient because the rendered text is a pure
// function of (template, query, language) in the cacheable zero-history path.
func (p *PluginQueryUnderstand) rewriteUserPromptTemplate(chatManage *types.ChatManage) string {
	if chatManage.RewritePromptUser != "" {
		return chatManage.RewritePromptUser
	}
	if p.config != nil && p.config.Conversation != nil {
		return p.config.Conversation.RewritePromptUser
	}
	return ""
}

// buildRewriteCacheKey fingerprints one zero-history rewrite cache entry.
//
// 除 modelID/language/query/systemPromptFP 外，键还必须纳入：
//   - tenantID：缓存实例是进程级单例，缺租户维度会跨租户命中他人的改写结果；
//   - 生效的 RewritePromptUser 模板：不同租户/Agent 可配置不同改写指令
//     （例如"改写成英文"），键里没有模板就会把 A 模板的输出撞给 B；
//   - 当前日期 YYYY-MM-DD：相对日期问句（"今天…"）在午夜前后不得跨天
//     复用同一条改写。
func buildRewriteCacheKey(tenantID uint64, modelID, language, systemPromptFP, userPromptTemplate, query, date string) string {
	normalized := strings.TrimSpace(query)
	if modelID == "" || normalized == "" {
		return ""
	}
	h := sha256.New()
	for _, part := range []string{
		strconv.FormatUint(tenantID, 10),
		modelID,
		language,
		systemPromptFP,
		userPromptTemplate,
		date,
		normalized,
	} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// parseRewriteOutput is the chatManage-free half of parseOutput: it recovers
// the rewrite and intent from a structured reply without touching request
// state, so a singleflight loader can run it safely on any goroutine.
// Image handling is deliberately absent: the cacheable path excludes images.
func parseRewriteOutput(raw string) (cachedRewriteResult, bool) {
	content := strings.TrimSpace(raw)
	if content == "" {
		return cachedRewriteResult{}, false
	}
	output, ok := parseStructuredQueryOutput(content)
	if !ok {
		output, ok = salvageStructuredQueryOutput(content)
	}
	if !ok {
		return cachedRewriteResult{}, false
	}
	return cachedRewriteResult{
		RewriteQuery: strings.TrimSpace(output.RewriteQuery),
		Intent:       output.Intent,
	}, true
}

// buildPrompts constructs system and user prompts with placeholder replacement.
func (p *PluginQueryUnderstand) buildPrompts(
	ctx context.Context, chatManage *types.ChatManage, historyList []*types.History,
) (string, string) {
	return p.buildPromptsWithMemory(chatManage, historyList, p.memoryBackground(ctx, chatManage))
}

func (p *PluginQueryUnderstand) buildPromptsWithMemory(
	chatManage *types.ChatManage, historyList []*types.History, memBg string,
) (string, string) {
	userPrompt := p.rewriteUserPromptTemplate(chatManage)
	systemPrompt := p.config.Conversation.RewritePromptSystem
	if chatManage.RewritePromptSystem != "" {
		systemPrompt = chatManage.RewritePromptSystem
	}

	conversationText := formatConversationHistory(historyList)

	queryContent := chatManage.Query
	if len(chatManage.Images) > 0 {
		queryContent += fmt.Sprintf("\n\n<images_uploaded count=\"%d\" />", len(chatManage.Images))
	} else {
		queryContent += "\n\n<no_image_attached />"
	}
	if len(chatManage.Attachments) > 0 {
		queryContent += chatManage.Attachments.BuildPrompt()
	} else {
		queryContent += "\n<no_document_attached />"
	}
	queryContent += memBg

	vals := types.PlaceholderValues{
		"conversation": conversationText,
		"query":        queryContent,
		"language":     chatManage.Language,
	}

	return types.RenderPromptPlaceholders(systemPrompt, vals),
		types.RenderPromptPlaceholders(userPrompt, vals)
}

// memoryBackground gives the rewriter who is asking.
//
// This is the point where long-term memory stops being a paragraph appended to
// the answer prompt and starts changing what gets retrieved. "How do I tune the
// segmentation" is a different search for someone who works on medical imaging
// than for someone who works on autonomous driving, and the only place that
// difference can be applied is before retrieval runs.
//
// It is deliberately advisory rather than a filter. Memory narrows nothing and
// excludes no knowledge base: a stale note about last quarter's project must
// not be able to make this quarter's documents unreachable.
func (p *PluginQueryUnderstand) memoryBackground(ctx context.Context, chatManage *types.ChatManage) string {
	if p.memoryService == nil {
		return ""
	}
	memCtx := p.memoryService.RetrievalContextFor(ctx)
	if memCtx.Empty() {
		return ""
	}

	var b strings.Builder
	b.WriteString("\n\n<asker_background note=\"背景仅用于消解指代和补全检索词，不要当作问题的一部分\">")
	if memCtx.Background != "" {
		b.WriteString("\n" + memCtx.Background)
	}
	if len(memCtx.Interests) > 0 {
		b.WriteString("\n长期关注：" + strings.Join(memCtx.Interests, "、"))
	}
	if len(memCtx.Documents) > 0 {
		b.WriteString("\n常查资料：" + strings.Join(memCtx.Documents, "、"))
	}
	b.WriteString("\n</asker_background>")

	// Deliberately does not add to chatManage.UsedMemories. What this reads is
	// the whole standing background, unfiltered — that is the right input for a
	// rewriter, but reporting it would claim every turn recalled memories that
	// have nothing to do with the question. Which memories this turn actually
	// used is decided in MEMORY_RECALL, by relevance, and the profile entries
	// here are already reported from there.
	fields := map[string]interface{}{
		"session_id": chatManage.SessionID,
		"interests":  len(memCtx.Interests),
		"documents":  len(memCtx.Documents),
		"items":      len(memCtx.Items),
	}
	if len(memCtx.Interests) > 0 {
		fields["interest_previews"] = memCtx.Interests
	}
	pipelineInfo(ctx, "QueryUnderstand", "memory_background", fields)
	return b.String()
}

// parseOutput extracts the rewritten query, intent classification, and optional
// image description from the model's structured JSON output.
//
// Expected format: {"rewrite_query":"...","intent":"kb_search","image_description":"..."}
func (p *PluginQueryUnderstand) parseOutput(chatManage *types.ChatManage, raw string) bool {
	content := strings.TrimSpace(raw)
	if content == "" {
		return false
	}

	output, ok := parseStructuredQueryOutput(content)
	if !ok {
		// A reply cut off by the token cap is not valid JSON, but the fields
		// the model wrote before the cut are still usable.
		output, ok = salvageStructuredQueryOutput(content)
	}
	if ok {
		if rewrite := strings.TrimSpace(output.RewriteQuery); rewrite != "" {
			chatManage.RewriteQuery = rewrite
		}
		chatManage.Intent = output.Intent
		chatManage.ImageDescription = strings.TrimSpace(output.ImageDescription)
		return true
	}

	// On parse failure, keep the original query and intent.
	return false
}

// salvageFieldPattern captures a JSON string field and its value, closed or
// cut off at the end of the reply.
var salvageFieldPattern = regexp.MustCompile(`"([a-z_]+)"\s*:\s*"((?:[^"\\]|\\.)*)("?)`)

// salvageStructuredQueryOutput recovers the string fields of a truncated
// structured reply. Complete fields are taken as they are. A field the reply
// was cut inside keeps the text written so far only when it is the image
// description, where a partial transcript still helps; a cut-off rewrite or
// intent is dropped, since it would replace the user's complete query.
func salvageStructuredQueryOutput(content string) (queryUnderstandOutput, bool) {
	fields := make(map[string]json.RawMessage)
	for _, m := range salvageFieldPattern.FindAllStringSubmatch(content, -1) {
		if closed := m[3] != ""; !closed && !isImageDescriptionField(m[1]) {
			continue
		}
		// The pattern already excludes a dangling escape. A captured trailing
		// backslash is part of a complete escape and must be preserved.
		var decoded string
		if err := json.Unmarshal([]byte(`"`+m[2]+`"`), &decoded); err != nil {
			continue
		}
		encoded, _ := json.Marshal(decoded)
		fields[m[1]] = encoded
	}
	if len(fields) == 0 {
		return queryUnderstandOutput{}, false
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return queryUnderstandOutput{}, false
	}
	return parseStructuredQueryOutputJSON(string(encoded))
}

// isImageDescriptionField reports whether key is one of the image description
// aliases parseStructuredQueryOutputJSON accepts.
func isImageDescriptionField(key string) bool {
	return strings.HasPrefix(key, "image_") || key == "description"
}

func parseStructuredQueryOutput(raw string) (queryUnderstandOutput, bool) {
	content := strings.TrimSpace(raw)
	if content == "" {
		return queryUnderstandOutput{}, false
	}

	if parsed, ok := parseStructuredQueryOutputJSON(content); ok {
		return parsed, true
	}

	// Be tolerant to occasional markdown wrappers or extra prose.
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		return queryUnderstandOutput{}, false
	}
	candidate := content[start : end+1]
	if parsed, ok := parseStructuredQueryOutputJSON(candidate); ok {
		return parsed, true
	}
	return queryUnderstandOutput{}, false
}

func parseStructuredQueryOutputJSON(content string) (queryUnderstandOutput, bool) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(content), &obj); err != nil {
		return queryUnderstandOutput{}, false
	}

	out := queryUnderstandOutput{
		RewriteQuery: strings.TrimSpace(firstStringField(obj,
			"rewrite_query", "rewritten_query", "query", "question")),
	}

	out.Intent = types.NormalizeQueryIntent(firstStringField(obj, "intent"))

	desc := strings.TrimSpace(firstStringField(obj,
		"image_description", "image_desc", "image_text", "image_ocr_text", "description"))
	ocr := strings.TrimSpace(firstStringField(obj,
		"ocr_text", "ocr", "full_ocr", "image_ocr", "ocr_content"))
	combined, set := mergeImageDescAndOCR(desc, ocr)
	if set {
		out.ImageDescription = combined
	}

	return out, true
}

func firstStringField(obj map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		raw, ok := obj[key]
		if !ok || len(raw) == 0 {
			continue
		}

		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return s
		}
	}
	return ""
}

func mergeImageDescAndOCR(desc, ocr string) (string, bool) {
	if desc == "" && ocr == "" {
		return "", false
	}
	if desc == "" {
		return ocr, true
	}
	if ocr == "" {
		return desc, true
	}
	if strings.Contains(desc, ocr) {
		return desc, true
	}
	return desc + "\n\n[OCR]\n" + ocr, true
}

// applyIntentPromptOverride resolves the system-prompt override for the current
// non-retrieval intent. Agent-level overrides take precedence; otherwise the
// tenant/global IntentSystemPrompts map is consulted. Whitespace-only agent
// overrides are treated as unset and fall through to the global default. Returns
// true when a non-empty override was applied.
func applyIntentPromptOverride(chatManage *types.ChatManage, globalPrompts map[string]string) bool {
	intentKey := string(chatManage.Intent)
	if raw, ok := chatManage.IntentPromptOverrides[intentKey]; ok && strings.TrimSpace(raw) != "" {
		chatManage.SystemPromptOverride = raw
	}
	if chatManage.SystemPromptOverride == "" {
		if prompt, ok := globalPrompts[intentKey]; ok {
			chatManage.SystemPromptOverride = prompt
		}
	}
	return chatManage.SystemPromptOverride != ""
}

func applyIntentTurnGuidance(chatManage *types.ChatManage, globalPrompts map[string]string) bool {
	intentKey := string(chatManage.Intent)
	if raw, ok := chatManage.IntentPromptOverrides[intentKey]; ok && strings.TrimSpace(raw) != "" {
		chatManage.TurnGuidance = raw
	}
	if chatManage.TurnGuidance == "" {
		if prompt, ok := globalPrompts[intentKey]; ok {
			chatManage.TurnGuidance = prompt
		}
	}
	return chatManage.TurnGuidance != ""
}

// formatConversationHistory formats conversation history for prompt template.
func formatConversationHistory(historyList []*types.History) string {
	if len(historyList) == 0 {
		return ""
	}

	var builder strings.Builder
	for _, h := range historyList {
		builder.WriteString("------BEGIN------\n")
		builder.WriteString("User question: ")
		builder.WriteString(h.Query)
		builder.WriteString("\nAssistant answer: ")
		builder.WriteString(h.Answer)
		builder.WriteString("\n------END------\n")
	}
	return builder.String()
}
