package handler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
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
	Model      string                    `json:"model" binding:"required"`
	Messages   []types.OpenAIChatMessage `json:"messages" binding:"required,min=1"`
	Stream     bool                      `json:"stream"`
	User       string                    `json:"user"`
	Tools      []types.OpenAIToolSpec    `json:"tools,omitempty"`
	ToolChoice json.RawMessage           `json:"tool_choice,omitempty"`
}

const (
	maxOpenAIRequestBodyBytes          = 32 << 20 // 32 MiB hard request body ceiling
	maxOpenAIImagesPerMessage          = 5
	maxOpenAITotalImagesPerRequest     = 8
	maxOpenAIDecodedImageSize          = 10 << 20 // 10 MiB per image
	maxOpenAITotalImageBytesPerRequest = 20 << 20 // 20 MiB across entire request
)

var allowedOpenAIDataImagePrefixes = []string{
	"data:image/png;base64,",
	"data:image/jpeg;base64,",
	"data:image/jpg;base64,",
	"data:image/webp;base64,",
	"data:image/gif;base64,",
}

var allowedOpenAIRemoteImageMIMEs = map[string]string{
	"image/png":  "image/png",
	"image/jpeg": "image/jpeg",
	"image/jpg":  "image/jpeg",
	"image/webp": "image/webp",
	"image/gif":  "image/gif",
}

func validateAndNormalizeOpenAIImageURL(ctx context.Context, raw string) (string, int, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", 0, errors.New("image_url cannot be empty")
	}
	lower := strings.ToLower(u)
	if strings.HasPrefix(lower, "data:") {
		matchedPrefix := ""
		for _, pfx := range allowedOpenAIDataImagePrefixes {
			if strings.HasPrefix(lower, pfx) {
				matchedPrefix = pfx
				break
			}
		}
		if matchedPrefix == "" {
			return "", 0, errors.New("unsupported data URI MIME type (allowed: image/png, image/jpeg, image/webp, image/gif)")
		}
		b64 := strings.TrimSpace(u[len(matchedPrefix):])
		if b64 == "" {
			return "", 0, errors.New("empty base64 image payload")
		}
		approxBytes := len(b64) * 3 / 4
		if approxBytes > maxOpenAIDecodedImageSize {
			return "", 0, errors.New("base64 image exceeds 10 MiB limit")
		}
		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			var rawErr error
			decoded, rawErr = base64.RawStdEncoding.DecodeString(b64)
			if rawErr != nil {
				return "", 0, errors.New("invalid base64 image payload")
			}
		}
		return u, len(decoded), nil
	}
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return "", 0, fmt.Errorf("disallowed image_url scheme in %q", u)
	}
	if err := secutils.ValidateURLForSSRF(u); err != nil {
		return "", 0, fmt.Errorf("image_url rejected by SSRF guard: %w", err)
	}
	// Fetch remote image once via SSRF-safe dialer (preventing DNS rebinding & second-order VLM SSRF)
	// and convert into a validated data:image/*;base64 URI.
	ssrfCfg := secutils.DefaultSSRFSafeHTTPClientConfig()
	ssrfCfg.Timeout = 10 * time.Second
	ssrfCfg.SameOriginRedirectsOnly = true
	client := secutils.NewSSRFSafeHTTPClient(ssrfCfg)
	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	httpReq, reqErr := http.NewRequestWithContext(fetchCtx, http.MethodGet, u, nil)
	if reqErr != nil {
		return "", 0, fmt.Errorf("invalid image_url: %w", reqErr)
	}
	resp, doErr := client.Do(httpReq)
	if doErr != nil {
		return "", 0, fmt.Errorf("failed to fetch image_url safely: %w", doErr)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, fmt.Errorf("image_url returned HTTP %d", resp.StatusCode)
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxOpenAIDecodedImageSize+1))
	if readErr != nil {
		return "", 0, fmt.Errorf("failed to read image_url body: %w", readErr)
	}
	if len(data) == 0 || len(data) > maxOpenAIDecodedImageSize {
		return "", 0, errors.New("remote image is empty or exceeds 10 MiB limit")
	}
	sniffed := strings.ToLower(strings.Split(http.DetectContentType(data), ";")[0])
	canonicalMIME, ok := allowedOpenAIRemoteImageMIMEs[sniffed]
	if !ok {
		headerCT := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
		canonicalMIME, ok = allowedOpenAIRemoteImageMIMEs[headerCT]
		if !ok {
			return "", 0, fmt.Errorf("unsupported remote image content-type %q", sniffed)
		}
	}
	inlined := "data:" + canonicalMIME + ";base64," + base64.StdEncoding.EncodeToString(data)
	return inlined, len(data), nil
}

func normalizeOpenAIToolChoice(raw json.RawMessage) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", nil
	}
	if strings.HasPrefix(trimmed, "\"") {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", err
		}
		s = strings.ToLower(strings.TrimSpace(s))
		switch s {
		case "auto", "none", "required":
			return s, nil
		default:
			return "", fmt.Errorf("unsupported tool_choice %q", s)
		}
	}
	var obj struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", fmt.Errorf("invalid tool_choice object: %w", err)
	}
	if strings.TrimSpace(obj.Function.Name) == "" {
		return "", errors.New("tool_choice function.name is required")
	}
	return strings.TrimSpace(obj.Function.Name), nil
}

func validateOpenAIRequestMessagesAndTools(ctx context.Context, req *openAIRequest) (string, error) {
	totalImages := 0
	totalImageBytes := 0
	for idx := range req.Messages {
		m := &req.Messages[idx]
		if len(m.ImageURLs) > maxOpenAIImagesPerMessage {
			return "", fmt.Errorf("message[%d] exceeds max %d images", idx, maxOpenAIImagesPerMessage)
		}
		totalImages += len(m.ImageURLs)
		if totalImages > maxOpenAITotalImagesPerRequest {
			return "", fmt.Errorf("request exceeds max %d total images", maxOpenAITotalImagesPerRequest)
		}
		for j, imgURL := range m.ImageURLs {
			normalized, nBytes, err := validateAndNormalizeOpenAIImageURL(ctx, imgURL)
			if err != nil {
				return "", err
			}
			totalImageBytes += nBytes
			if totalImageBytes > maxOpenAITotalImageBytesPerRequest {
				return "", errors.New("total decoded image payload exceeds 20 MiB per request")
			}
			m.ImageURLs[j] = normalized
		}
		if len(m.ContentParts) > 0 {
			imgCursor := 0
			for pIdx := range m.ContentParts {
				if strings.EqualFold(strings.TrimSpace(m.ContentParts[pIdx].Type), "image_url") &&
					m.ContentParts[pIdx].ImageURL != nil && imgCursor < len(m.ImageURLs) {
					m.ContentParts[pIdx].ImageURL.URL = m.ImageURLs[imgCursor]
					imgCursor++
				}
			}
		}
	}
	for idx, t := range req.Tools {
		if t.Type != "" && !strings.EqualFold(strings.TrimSpace(t.Type), "function") {
			return "", fmt.Errorf("tools[%d].type must be 'function'", idx)
		}
		if strings.TrimSpace(t.Function.Name) == "" {
			return "", fmt.Errorf("tools[%d].function.name is required", idx)
		}
	}
	return normalizeOpenAIToolChoice(req.ToolChoice)
}

// ChatCompletions godoc
// @Summary OpenAI 兼容 Agent 对话补全（支持 stream=false / stream=true SSE）
// @Tags S3-AgentAPI发布
// @Router /chat/completions [post]
func (h *OpenAIChatHandler) ChatCompletions(c *gin.Context) {
	start := time.Now()
	if c.Request != nil && c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxOpenAIRequestBodyBytes)
	}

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

	toolChoice, valErr := validateOpenAIRequestMessagesAndTools(ctx, &req)
	if valErr != nil {
		c.JSON(http.StatusBadRequest, openAIError("invalid_request_error", valErr.Error()))
		return
	}

	hasTurnInput := false
	for i := len(req.Messages) - 1; i >= 0; i-- {
		r := strings.ToLower(strings.TrimSpace(req.Messages[i].Role))
		if r == "user" && (strings.TrimSpace(req.Messages[i].Content) != "" || len(req.Messages[i].ImageURLs) > 0) {
			hasTurnInput = true
			break
		}
		if r == "tool" && strings.TrimSpace(req.Messages[i].ToolCallID) != "" {
			hasTurnInput = true
			break
		}
	}
	if !hasTurnInput {
		c.JSON(http.StatusBadRequest, openAIError("invalid_request_error", "no user message found"))
		return
	}

	completionID := "chatcmpl-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	createdUnix := time.Now().Unix()
	convKey := firstNonEmptyOpenAIHeader(c, req.User)
	if convKey != "" {
		ctx = service.WithOpenAIConversationKey(ctx, convKey)
	}
	if len(req.Tools) > 0 || toolChoice != "" {
		ctx = service.WithOpenAIChatOptions(ctx, service.OpenAIChatOptions{
			Tools:      req.Tools,
			ToolChoice: toolChoice,
		})
	}
	c.Request = c.Request.WithContext(ctx)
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
		code, errType, pubMsg := classifyOpenAIError(ctx, agentID, err)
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
	finishReason := "stop"
	msgPayload := gin.H{"role": "assistant", "content": content}
	if res != nil && len(res.ToolCalls) > 0 {
		finishReason = "tool_calls"
		if content == "" {
			msgPayload["content"] = nil
		}
		msgPayload["tool_calls"] = res.ToolCalls
	} else if res != nil && res.FinishReason != "" {
		finishReason = res.FinishReason
	}
	c.JSON(http.StatusOK, gin.H{
		"id":      completionID,
		"object":  "chat.completion",
		"created": createdUnix,
		"model":   req.Model,
		"choices": []gin.H{{
			"index":         0,
			"message":       msgPayload,
			"finish_reason": finishReason,
		}},
		"usage": usagePayload,
	})
}

var openAISSEKeepaliveInterval = 15 * time.Second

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

	var (
		writeMu       sync.Mutex
		headersSent   bool
		streamStarted bool
	)
	ensureSSEHeadersLocked := func() {
		if headersSent {
			return
		}
		c.Header("Content-Type", "text/event-stream; charset=utf-8")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)
		headersSent = true
	}
	writeChunk := func(payload map[string]any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		ensureSSEHeadersLocked()
		if !streamStarted {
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

	stopKeepalive := make(chan struct{})
	keepaliveDone := make(chan struct{})
	go func() {
		defer close(keepaliveDone)
		interval := openAISSEKeepaliveInterval
		if interval <= 0 {
			interval = 15 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopKeepalive:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				writeMu.Lock()
				ensureSSEHeadersLocked()
				_, _ = c.Writer.Write([]byte(": ping\n\n"))
				if flusher != nil {
					flusher.Flush()
				}
				writeMu.Unlock()
			}
		}
	}()

	toolDeltaEmitted := false
	streamCtx := ctx
	if curOpts, hasOpts := service.OpenAIChatOptionsFromContext(ctx); hasOpts {
		curOpts.OnToolCallsDelta = func(calls []types.OpenAIToolCall) {
			if len(calls) == 0 {
				return
			}
			toolDeltaEmitted = true
			writeChunk(map[string]any{
				"id":      completionID,
				"object":  "chat.completion.chunk",
				"created": createdUnix,
				"model":   req.Model,
				"choices": []map[string]any{{
					"index":         0,
					"delta":         map[string]any{"tool_calls": calls},
					"finish_reason": nil,
				}},
			})
		}
		streamCtx = service.WithOpenAIChatOptions(ctx, curOpts)
	}

	res, err := h.sessionSvc.ExecuteChat(streamCtx, tenantID, agentID, req.Messages, func(delta string) {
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
	close(stopKeepalive)
	<-keepaliveDone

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
		code, errType, pubMsg := classifyOpenAIError(ctx, agentID, err)
		writeMu.Lock()
		alreadySentHeaders := headersSent
		writeMu.Unlock()
		if !alreadySentHeaders {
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
	if res != nil && len(res.ToolCalls) > 0 && !toolDeltaEmitted {
		streamCalls := make([]types.OpenAIToolCall, len(res.ToolCalls))
		for i, tc := range res.ToolCalls {
			idx := i
			streamCalls[i] = tc
			if streamCalls[i].Index == nil {
				streamCalls[i].Index = &idx
			}
		}
		writeChunk(map[string]any{
			"id":      completionID,
			"object":  "chat.completion.chunk",
			"created": createdUnix,
			"model":   req.Model,
			"choices": []map[string]any{{
				"index":         0,
				"delta":         map[string]any{"tool_calls": streamCalls},
				"finish_reason": nil,
			}},
		})
	}
	streamFinishReason := "stop"
	if res != nil && len(res.ToolCalls) > 0 {
		streamFinishReason = "tool_calls"
	} else if res != nil && res.FinishReason != "" {
		streamFinishReason = res.FinishReason
	}
	writeChunk(map[string]any{
		"id":      completionID,
		"object":  "chat.completion.chunk",
		"created": createdUnix,
		"model":   req.Model,
		"choices": []map[string]any{{
			"index":         0,
			"delta":         map[string]any{},
			"finish_reason": streamFinishReason,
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

func classifyOpenAIError(ctx context.Context, agentID string, err error) (int, string, string) {
	if errors.Is(err, service.ErrOpenAIAgentNotFound) {
		return http.StatusNotFound, "invalid_request_error", fmt.Sprintf("agent %q not found", agentID)
	}
	if appErr, ok := apperrors.IsAppError(err); ok {
		code := appErr.HTTPCode
		msg := i18n.Localize(ctx, appErr.Message)
		if code == http.StatusForbidden {
			return http.StatusForbidden, "content_filter_error", msg
		}
		if code == http.StatusTooManyRequests {
			return http.StatusTooManyRequests, "rate_limit_error", msg
		}
		if code >= 400 && code < 500 {
			return code, "invalid_request_error", msg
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
	demoMsg := i18n.Localize(c.Request.Context(), "你好，请介绍你的能力")

	curlExample := fmt.Sprintf(
		"curl -X POST %s/v1/chat/completions \\\n  -H \"Authorization: Bearer sk-YOUR_API_KEY\" \\\n  -H \"Content-Type: application/json\" \\\n  -d '{\"model\": %q, \"messages\": [{\"role\": \"user\", \"content\": \"%s\"}], \"stream\": false}'",
		baseURL, modelID, demoMsg,
	)
	streamCurlExample := fmt.Sprintf(
		"curl -N -X POST %s/v1/chat/completions \\\n  -H \"Authorization: Bearer sk-YOUR_API_KEY\" \\\n  -H \"Content-Type: application/json\" \\\n  -d '{\"model\": %q, \"messages\": [{\"role\": \"user\", \"content\": \"%s\"}], \"stream\": true}'",
		baseURL, modelID, demoMsg,
	)
	pythonExample := fmt.Sprintf(
		"from openai import OpenAI\n\nclient = OpenAI(\n    api_key=\"sk-YOUR_API_KEY\",\n    base_url=%q,\n)\nresp = client.chat.completions.create(\n    model=%q,\n    messages=[{\"role\": \"user\", \"content\": \"%s\"}],\n    stream=False,\n)\nprint(resp.choices[0].message.content)",
		baseURL+"/v1", modelID, demoMsg,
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
			"models_endpoint": baseURL + "/v1/models",
			"api_v1_endpoint": baseURL + "/api/v1/chat/completions",
			"authentication":  i18n.Localize(c.Request.Context(), "Authorization: Bearer <tenant_api_key>（需具备 chat 能力或全权访问，且允许访问该智能体）"),
			"rate_limit":      i18n.Localize(c.Request.Context(), "按 API Key 滑动窗口限流（默认 60 次/分钟，超限返回 HTTP 429 与 Retry-After）"),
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

// ListModels godoc
// @Summary OpenAI 兼容模型/智能体列表端点（供 OpenAI SDK / 外部编排器自动发现可用 Agent）
// @Tags S3-AgentAPI发布
// @Router /v1/models [get]
func (h *OpenAIChatHandler) ListModels(c *gin.Context) {
	ctx := c.Request.Context()
	scope, hasScope := types.TenantAPIKeyScopeFromContext(ctx)
	caller := types.CallerFromContext(ctx)

	if !hasScope && caller.UserID == "" {
		c.JSON(http.StatusUnauthorized, openAIError("authentication_error", "missing authentication"))
		return
	}
	var tenantID uint64
	if hasScope {
		tenantID, _ = types.TenantIDFromContext(ctx)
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
	if h.agentSvc == nil {
		c.JSON(http.StatusServiceUnavailable, openAIError("server_error", "agent service unavailable"))
		return
	}
	if _, ok := types.TenantIDFromContext(ctx); !ok {
		ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	}
	agents, err := h.agentSvc.ListAgents(ctx)
	if err != nil {
		logger.Errorf(ctx, "S3 OpenAI list models error: %v", err)
		c.JSON(http.StatusInternalServerError, openAIError("server_error", "failed to list available agents"))
		return
	}

	items := make([]gin.H, 0, len(agents))
	for _, a := range agents {
		if a == nil || strings.TrimSpace(a.ID) == "" {
			continue
		}
		if hasScope && !scope.HasAgentAccessByScope(a.ID) {
			continue
		}
		created := a.CreatedAt.Unix()
		if created <= 0 {
			created = 0
		}
		items = append(items, gin.H{
			"id":          "agent-" + a.ID,
			"object":      "model",
			"created":     created,
			"owned_by":    "fengfan",
			"name":        a.Name,
			"description": a.Description,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"object": "list",
		"data":   items,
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
