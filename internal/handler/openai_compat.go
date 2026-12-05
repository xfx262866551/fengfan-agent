package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// OpenAISessionService is the narrow execution interface consumed by OpenAIChatHandler.
type OpenAISessionService interface {
	ExecuteChat(
		ctx context.Context,
		tenantID uint64,
		agentID string,
		messages []types.OpenAIChatMessage,
		onDelta func(delta string),
	) (*types.OpenAIChatResult, error)
}

// OpenAIChatHandler serves S3 OpenAI-compatible chat completions, usage statistics,
// and per-agent API reference documentation.
type OpenAIChatHandler struct {
	sessionSvc OpenAISessionService
	usageRepo  *repository.APIKeyUsageRepository
	apiKeySvc  interfaces.TenantAPIKeyService
	agentSvc   interfaces.CustomAgentService
}

// NewOpenAIChatHandler constructs an OpenAIChatHandler.
func NewOpenAIChatHandler(
	sessionSvc OpenAISessionService,
	usageRepo *repository.APIKeyUsageRepository,
	apiKeySvc interfaces.TenantAPIKeyService,
	agentSvc interfaces.CustomAgentService,
) *OpenAIChatHandler {
	return &OpenAIChatHandler{
		sessionSvc: sessionSvc,
		usageRepo:  usageRepo,
		apiKeySvc:  apiKeySvc,
		agentSvc:   agentSvc,
	}
}

type openAIRequest struct {
	Model    string                    `json:"model" binding:"required"`
	Messages []types.OpenAIChatMessage `json:"messages" binding:"required,min=1"`
	Stream   bool                      `json:"stream"`
	User     string                    `json:"user"`
}

// ChatCompletions godoc
// @Summary OpenAI 兼容 Agent 对话补全（支持 stream=false / stream=true SSE）
// @Tags S3-AgentAPI发布
// @Router /chat/completions [post]
func (h *OpenAIChatHandler) ChatCompletions(c *gin.Context) {
	start := time.Now()

	var req openAIRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, openAIError("invalid_request_error", err.Error()))
		return
	}

	agentID := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Model), "agent-"))
	if agentID == "" {
		c.JSON(http.StatusBadRequest, openAIError("invalid_request_error", "model field is required"))
		return
	}

	ctx := c.Request.Context()
	scope, hasScope := types.TenantAPIKeyScopeFromContext(ctx)
	caller := types.CallerFromContext(ctx)

	if !hasScope && caller.UserID == "" {
		c.JSON(http.StatusUnauthorized, openAIError("authentication_error", "missing authentication"))
		return
	}

	// S3-A4: enforce API key agent_ids allowlist when authenticated via API key.
	if hasScope && !scope.HasAgentAccessByScope(agentID) {
		c.JSON(http.StatusForbidden, openAIError("permission_error",
			fmt.Sprintf("api key does not have access to agent %s", agentID)))
		return
	}

	var tenantID uint64
	var apiKeyID uint64
	if hasScope {
		tenantID, _ = types.TenantIDFromContext(ctx)
		apiKeyID = scope.KeyID
	} else {
		tenantID = caller.TenantID
		if tenantID == 0 {
			tenantID, _ = types.TenantIDFromContext(ctx)
		}
	}
	if tenantID == 0 {
		c.JSON(http.StatusUnauthorized, openAIError("authentication_error", "missing tenant context"))
		return
	}

	hasUserMsg := false
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if strings.EqualFold(strings.TrimSpace(req.Messages[i].Role), "user") &&
			strings.TrimSpace(req.Messages[i].Content) != "" {
			hasUserMsg = true
			break
		}
	}
	if !hasUserMsg {
		c.JSON(http.StatusBadRequest, openAIError("invalid_request_error", "no user message found"))
		return
	}

	completionID := "chatcmpl-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	createdUnix := time.Now().Unix()
	convKey := firstNonEmptyOpenAIHeader(c, req.User)
	if convKey != "" {
		ctx = service.WithOpenAIConversationKey(ctx, convKey)
		c.Request = c.Request.WithContext(ctx)
	}
	reqID := extractOpenAIRequestID(c, completionID)

	if req.Stream {
		h.handleStreamingCompletion(c, start, completionID, reqID, createdUnix, req, tenantID, apiKeyID, agentID)
		return
	}

	res, err := h.sessionSvc.ExecuteChat(ctx, tenantID, agentID, req.Messages, nil)
	durationMs := int(time.Since(start).Milliseconds())

	inTok, outTok := 0, 0
	content := ""
	sessionID := ""
	isEstimated := false
	if res != nil {
		inTok, outTok, content = res.InputTokens, res.OutputTokens, res.Content
		sessionID = res.SessionID
		isEstimated = res.IsEstimated
	}
	go h.recordUsage(apiKeyID, tenantID, agentID, sessionID, reqID, inTok, outTok, isEstimated, durationMs, err)

	if err != nil {
		code, errType, pubMsg := classifyOpenAIError(agentID, err)
		if code >= http.StatusInternalServerError {
			logger.Errorf(ctx, "S3 OpenAI chat error: %v", err)
		}
		c.JSON(code, openAIError(errType, pubMsg))
		return
	}

	usagePayload := gin.H{
		"prompt_tokens":     inTok,
		"completion_tokens": outTok,
		"total_tokens":      inTok + outTok,
	}
	if isEstimated {
		usagePayload["x_is_estimated"] = true
	}
	c.JSON(http.StatusOK, gin.H{
		"id":      completionID,
		"object":  "chat.completion",
		"created": createdUnix,
		"model":   req.Model,
		"choices": []gin.H{{
			"index":         0,
			"message":       gin.H{"role": "assistant", "content": content},
			"finish_reason": "stop",
		}},
		"usage": usagePayload,
	})
}

func (h *OpenAIChatHandler) handleStreamingCompletion(
	c *gin.Context,
	start time.Time,
	completionID string,
	reqID string,
	createdUnix int64,
	req openAIRequest,
	tenantID, apiKeyID uint64,
	agentID string,
) {
	ctx := c.Request.Context()
	flusher, _ := c.Writer.(http.Flusher)

	streamStarted := false
	writeChunk := func(payload map[string]any) {
		if !streamStarted {
			c.Header("Content-Type", "text/event-stream; charset=utf-8")
			c.Header("Cache-Control", "no-cache")
			c.Header("Connection", "keep-alive")
			c.Header("X-Accel-Buffering", "no")
			c.Status(http.StatusOK)
			streamStarted = true

			roleChunk := map[string]any{
				"id":      completionID,
				"object":  "chat.completion.chunk",
				"created": createdUnix,
				"model":   req.Model,
				"choices": []map[string]any{{
					"index":         0,
					"delta":         map[string]any{"role": "assistant"},
					"finish_reason": nil,
				}},
			}
			if rb, err := json.Marshal(roleChunk); err == nil {
				_, _ = fmt.Fprintf(c.Writer, "data: %s\n\n", rb)
				if flusher != nil {
					flusher.Flush()
				}
			}
		}
		b, err := json.Marshal(payload)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(c.Writer, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}

	res, err := h.sessionSvc.ExecuteChat(ctx, tenantID, agentID, req.Messages, func(delta string) {
		writeChunk(map[string]any{
			"id":      completionID,
			"object":  "chat.completion.chunk",
			"created": createdUnix,
			"model":   req.Model,
			"choices": []map[string]any{{
				"index":         0,
				"delta":         map[string]any{"content": delta},
				"finish_reason": nil,
			}},
		})
	})

	durationMs := int(time.Since(start).Milliseconds())
	inTok, outTok := 0, 0
	sessionID := ""
	isEstimated := false
	if res != nil {
		inTok, outTok = res.InputTokens, res.OutputTokens
		sessionID = res.SessionID
		isEstimated = res.IsEstimated
	}
	go h.recordUsage(apiKeyID, tenantID, agentID, sessionID, reqID, inTok, outTok, isEstimated, durationMs, err)

	if err != nil {
		code, errType, pubMsg := classifyOpenAIError(agentID, err)
		if !streamStarted {
			if code >= http.StatusInternalServerError {
				logger.Errorf(ctx, "S3 OpenAI stream error: %v", err)
			}
			c.JSON(code, openAIError(errType, pubMsg))
			return
		}
		// Stream already opened: emit sanitized structured error chunk then [DONE].
		writeChunk(map[string]any{
			"id":      completionID,
			"object":  "chat.completion.chunk",
			"created": createdUnix,
			"model":   req.Model,
			"error":   map[string]any{"message": pubMsg, "type": errType},
			"choices": []map[string]any{{
				"index":         0,
				"delta":         map[string]any{},
				"finish_reason": "error",
			}},
		})
		_, _ = fmt.Fprint(c.Writer, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		return
	}

	streamUsage := map[string]any{
		"prompt_tokens":     inTok,
		"completion_tokens": outTok,
		"total_tokens":      inTok + outTok,
	}
	if isEstimated {
		streamUsage["x_is_estimated"] = true
	}
	writeChunk(map[string]any{
		"id":      completionID,
		"object":  "chat.completion.chunk",
		"created": createdUnix,
		"model":   req.Model,
		"choices": []map[string]any{{
			"index":         0,
			"delta":         map[string]any{},
			"finish_reason": "stop",
		}},
		"usage": streamUsage,
	})
	_, _ = fmt.Fprint(c.Writer, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}

// recordUsage persists one usage row asynchronously with a bounded 5s timeout and warning logs.
func (h *OpenAIChatHandler) recordUsage(
	apiKeyID uint64, tenantID uint64, agentID, sessionID, reqID string,
	inputTokens, outputTokens int, isEstimated bool, durationMs int, chatErr error,
) {
	if h.usageRepo == nil || apiKeyID == 0 {
		return
	}
	status := "ok"
	errMsg := ""
	if chatErr != nil {
		status = "error"
		errMsg = chatErr.Error()
	}
	safeAgentID := agentID
	if r := []rune(safeAgentID); len(r) > 128 {
		safeAgentID = string(r[:128])
	}
	safeReqID := reqID
	if r := []rune(safeReqID); len(r) > 64 {
		safeReqID = string(r[:64])
	}
	rec := &types.APIKeyUsageRecord{
		APIKeyID:     int64(apiKeyID),
		TenantID:     tenantID,
		AgentID:      safeAgentID,
		SessionID:    sessionID,
		RequestID:    safeReqID,
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		TotalTokens:  inputTokens + outputTokens,
		IsEstimated:  isEstimated,
		DurationMs:   durationMs,
		Status:       status,
		ErrorMessage: errMsg,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.usageRepo.Record(ctx, rec); err != nil {
		logger.Warnf(ctx, "S3 API key usage record failed (tenant=%d key=%d agent=%s): %v",
			tenantID, apiKeyID, safeAgentID, err)
	}
}

func firstNonEmptyOpenAIHeader(c *gin.Context, userField string) string {
	for _, v := range []string{
		c.GetHeader("X-Session-ID"),
		c.GetHeader("X-Conversation-ID"),
		userField,
	} {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func extractOpenAIRequestID(c *gin.Context, fallback string) string {
	if reqID, ok := c.Request.Context().Value(types.RequestIDContextKey).(string); ok && strings.TrimSpace(reqID) != "" {
		return strings.TrimSpace(reqID)
	}
	if h := strings.TrimSpace(c.GetHeader("X-Request-ID")); h != "" {
		return h
	}
	return fallback
}

func classifyOpenAIError(agentID string, err error) (int, string, string) {
	if errors.Is(err, service.ErrOpenAIAgentNotFound) {
		return http.StatusNotFound, "invalid_request_error", fmt.Sprintf("agent %q not found", agentID)
	}
	if appErr, ok := apperrors.IsAppError(err); ok {
		code := appErr.HTTPCode
		if code == http.StatusForbidden {
			return http.StatusForbidden, "content_filter_error", appErr.Message
		}
		if code == http.StatusTooManyRequests {
			return http.StatusTooManyRequests, "rate_limit_error", appErr.Message
		}
		if code >= 400 && code < 500 {
			return code, "invalid_request_error", appErr.Message
		}
	}
	return http.StatusInternalServerError, "server_error", "internal server error"
}

func parseUsageTimeRange(c *gin.Context) (time.Time, time.Time, error) {
	now := time.Now().UTC()
	from := now.AddDate(0, 0, -30)
	to := now.Add(time.Second)

	parseBound := func(raw string, endOfDay bool) (time.Time, error) {
		raw = strings.TrimSpace(raw)
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			return t.UTC(), nil
		}
		if t, err := time.Parse("2006-01-02", raw); err == nil {
			if endOfDay {
				return t.UTC().Add(24 * time.Hour), nil
			}
			return t.UTC(), nil
		}
		return time.Time{}, fmt.Errorf("invalid time format %q (expected RFC3339 or YYYY-MM-DD)", raw)
	}

	if rawFrom := c.Query("from"); strings.TrimSpace(rawFrom) != "" {
		t, err := parseBound(rawFrom, false)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		from = t
	}
	if rawTo := c.Query("to"); strings.TrimSpace(rawTo) != "" {
		t, err := parseBound(rawTo, true)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		to = t
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, errors.New("'to' must be after 'from'")
	}
	return from, to, nil
}

// UsageSummary godoc
// @Summary 按 API Key 查询时间范围内的调用用量统计（租户隔离）
// @Tags S3-AgentAPI发布
// @x-agent read
// @Router /tenants/{id}/api-keys/{key_id}/usage [get]
func (h *OpenAIChatHandler) UsageSummary(c *gin.Context) {
	tenantID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || tenantID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid workspace id"})
		return
	}
	keyID, err := strconv.ParseInt(c.Param("key_id"), 10, 64)
	if err != nil || keyID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid key_id"})
		return
	}

	// Verify key belongs to tenantID before returning usage (prevents cross-tenant key probing).
	if h.apiKeySvc != nil {
		keys, listErr := h.apiKeySvc.ListAPIKeys(c.Request.Context(), tenantID)
		if listErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "failed to verify key ownership"})
			return
		}
		owned := false
		for _, k := range keys {
			if k != nil && int64(k.ID) == keyID {
				owned = true
				break
			}
		}
		if !owned {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "api key not found in this workspace"})
			return
		}
	}

	from, to, err := parseUsageTimeRange(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	summary, err := h.usageRepo.SummaryByKey(c.Request.Context(), tenantID, keyID, from, to)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "query failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    summary,
		"range":   gin.H{"from": from.Format(time.RFC3339), "to": to.Format(time.RFC3339)},
	})
}

// TenantUsageSummary godoc
// @Summary 按租户聚合查询所有 API Key 的调用用量统计
// @Tags S3-AgentAPI发布
// @x-agent read
// @Router /tenants/{id}/api-usage/summary [get]
func (h *OpenAIChatHandler) TenantUsageSummary(c *gin.Context) {
	tenantID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || tenantID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid workspace id"})
		return
	}
	from, to, err := parseUsageTimeRange(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	summaries, err := h.usageRepo.SummaryByTenant(c.Request.Context(), tenantID, from, to)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "query failed"})
		return
	}
	if summaries == nil {
		summaries = []*types.APIKeyUsageSummary{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    summaries,
		"range":   gin.H{"from": from.Format(time.RFC3339), "to": to.Format(time.RFC3339)},
	})
}

// AgentAPIReference godoc
// @Summary 获取指定 Agent 的 OpenAI 兼容对外发布 API 参考文档
// @Tags S3-AgentAPI发布
// @x-agent read
// @Router /agents/{id}/api-reference [get]
func (h *OpenAIChatHandler) AgentAPIReference(c *gin.Context) {
	ctx := c.Request.Context()
	agentID := strings.TrimSpace(c.Param("id"))
	if agentID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "agent id is required"})
		return
	}
	if h.agentSvc == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "error": "agent service unavailable"})
		return
	}
	// GetAgentByID strictly enforces tenant isolation and private-agent visibility.
	agentDef, err := h.agentSvc.GetAgentByID(ctx, agentID)
	if err != nil || agentDef == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "agent not found"})
		return
	}

	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := c.Request.Host
	if host == "" {
		host = "127.0.0.1:18080"
	}
	baseURL := fmt.Sprintf("%s://%s", scheme, host)
	modelID := "agent-" + agentDef.ID

	curlExample := fmt.Sprintf(
		"curl -X POST %s/v1/chat/completions \\\n  -H \"Authorization: Bearer sk-YOUR_API_KEY\" \\\n  -H \"Content-Type: application/json\" \\\n  -d '{\"model\": %q, \"messages\": [{\"role\": \"user\", \"content\": \"你好，请介绍你的能力\"}], \"stream\": false}'",
		baseURL, modelID,
	)
	streamCurlExample := fmt.Sprintf(
		"curl -N -X POST %s/v1/chat/completions \\\n  -H \"Authorization: Bearer sk-YOUR_API_KEY\" \\\n  -H \"Content-Type: application/json\" \\\n  -d '{\"model\": %q, \"messages\": [{\"role\": \"user\", \"content\": \"你好，请介绍你的能力\"}], \"stream\": true}'",
		baseURL, modelID,
	)
	pythonExample := fmt.Sprintf(
		"from openai import OpenAI\n\nclient = OpenAI(\n    api_key=\"sk-YOUR_API_KEY\",\n    base_url=%q,\n)\nresp = client.chat.completions.create(\n    model=%q,\n    messages=[{\"role\": \"user\", \"content\": \"你好，请介绍你的能力\"}],\n    stream=False,\n)\nprint(resp.choices[0].message.content)",
		baseURL+"/v1", modelID,
	)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"agent_id":        agentDef.ID,
			"agent_name":      agentDef.Name,
			"agent_mode":      agentDef.Config.AgentMode,
			"model":           modelID,
			"base_url":        baseURL + "/v1",
			"endpoint":        baseURL + "/v1/chat/completions",
			"api_v1_endpoint": baseURL + "/api/v1/chat/completions",
			"authentication":  "Authorization: Bearer <tenant_api_key>（需具备 chat 能力或全权访问，且允许访问该智能体）",
			"rate_limit":      "按 API Key 滑动窗口限流（默认 60 次/分钟，超限返回 HTTP 429 与 Retry-After）",
			"supports_stream": true,
			"curl_example":    curlExample,
			"stream_example":  streamCurlExample,
			"python_example":  pythonExample,
			"request_schema": gin.H{
				"model":    modelID,
				"messages": []gin.H{{"role": "user", "content": "string"}},
				"stream":   "boolean (optional, default false)",
			},
			"response_schema": gin.H{
				"id":      "chatcmpl-xxxx",
				"object":  "chat.completion | chat.completion.chunk",
				"model":   modelID,
				"choices": []gin.H{{"index": 0, "message": gin.H{"role": "assistant", "content": "string"}, "finish_reason": "stop"}},
				"usage":   gin.H{"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0},
			},
		},
	})
}

func openAIError(errType, message string) gin.H {
	return gin.H{
		"error": gin.H{
			"message": message,
			"type":    errType,
		},
	}
}
