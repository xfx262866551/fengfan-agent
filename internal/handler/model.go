package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/handler/dto"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/imageprep"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

// ModelHandler handles HTTP requests for model-related operations
// It implements the necessary methods to create, retrieve, update, and delete models
type ModelHandler struct {
	service interfaces.ModelService
	// audit records workspace-default changes. Optional so narrow tests can
	// build a handler without the whole audit wiring.
	audit interfaces.AuditLogService
}

// NewModelHandler creates a new instance of ModelHandler
// It requires a model service implementation that handles business logic
// Parameters:
//   - service: An implementation of the ModelService interface
//   - audit: optional audit-log writer for default-selection changes
//
// Returns a pointer to the newly created ModelHandler
func NewModelHandler(service interfaces.ModelService, audit interfaces.AuditLogService) *ModelHandler {
	return &ModelHandler{service: service, audit: audit}
}

// Per-response redaction/stripping for Model now lives in
// dto.NewModelResponse — handlers must use it for every body that contains a
// model. The previous hideSensitiveInfo helper has been removed.

// CreateModelRequest defines the structure for model creation requests
// Contains all fields required to create a new model in the system
type CreateModelRequest struct {
	Name        string                `json:"name"        binding:"required"`
	DisplayName string                `json:"display_name"`
	Type        types.ModelType       `json:"type"        binding:"required"`
	Source      types.ModelSource     `json:"source"      binding:"required"`
	Description string                `json:"description"`
	Parameters  types.ModelParameters `json:"parameters"  binding:"required"`
}

// CreateModel godoc
// @Summary      创建模型
// @Description  创建新的模型配置
// @Tags         模型管理
// @Accept       json
// @Produce      json
// @Param        request  body      CreateModelRequest  true  "模型信息"
// @Success      201      {object}  handler.DataResponse{data=dto.ModelResponse}  "创建的模型"
// @Failure      400      {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "请求参数错误"
// @Security     ApiKeyAuth
// @Router       /models [post]
func (h *ModelHandler) CreateModel(c *gin.Context) {
	ctx := c.Request.Context()

	logger.Info(ctx, "Start creating model")

	var req CreateModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Error(ctx, "Failed to parse request parameters", err)
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	if tenantID == 0 {
		logger.Error(ctx, "Tenant ID is empty")
		c.Error(errors.NewBadRequestError("Workspace ID cannot be empty"))
		return
	}

	logger.Infof(ctx, "Creating model, Tenant ID: %d, Model name: %s, Model type: %s",
		tenantID, secutils.SanitizeForLog(req.Name), secutils.SanitizeForLog(string(req.Type)))

	// SSRF validation for model BaseURL
	if req.Parameters.BaseURL != "" {
		if err := secutils.ValidateURLForSSRF(req.Parameters.BaseURL); err != nil {
			logger.Warnf(ctx, "SSRF validation failed for model BaseURL: %v", err)
			c.Error(errors.NewBadRequestError(secutils.FormatSSRFError("Base URL", req.Parameters.BaseURL, err)))
			return
		}
	}
	if err := validateCatalogParameters(req.Name, req.Type, &req.Parameters); err != nil {
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}

	model := &types.Model{
		TenantID:    tenantID,
		Name:        secutils.SanitizeForLog(req.Name),
		DisplayName: secutils.SanitizeForLog(req.DisplayName),
		Type:        types.ModelType(secutils.SanitizeForLog(string(req.Type))),
		Source:      req.Source,
		Description: secutils.SanitizeForLog(req.Description),
		Parameters:  req.Parameters,
	}

	if err := h.service.CreateModel(ctx, model); err != nil {
		// 任务72/A64②：部门租户直写模型时 service 返回 403，必须原样透传，
		// 不能被包装成 500。
		if appErr, ok := errors.IsAppError(err); ok {
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	logger.Infof(
		ctx,
		"Model created successfully, ID: %s, Name: %s",
		secutils.SanitizeForLog(model.ID),
		secutils.SanitizeForLog(model.Name),
	)

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"data":    dto.NewModelResponse(ctx, model),
	})
}

// CopyModelRequest is the body of POST /models/:id/copy. name is the new row
// and provider model name (required, 任务85 方案 C); display_name is optional
// and defaults to name. Credentials are copied from the stored source row.
type CopyModelRequest struct {
	// Name 是新模型的接入名（与原模型不同）。接入名决定上游请求路径，是
	// 复制这件事的**必要输入**——没有名字就无从复制，所以必须暴露；它的
	// 值在确认卡片上由用户最终敲定，模型只是提出建议。
	Name string `json:"name" extensions:"x-agent"`
	// DisplayName 是复制后的展示名；省略时沿用 Name。x-agent-required 是
	// **模型侧**约束（助手必须给出新名字），API 本身仍允许省略——保持既有
	// 契约不变，测试 TestCopyModelDefaultsDisplayNameToName 锁的正是这一点。
	DisplayName string `json:"display_name" extensions:"x-agent,x-agent-required"` // 复制后的展示名
}

// CopyModel godoc
// @Summary      复制模型
// @Description  按用户指定的新模型名复制模型配置。name 必填且须与同类型已有模型不同；display_name 省略时等于 name；凭证从已存记录复制，不接受客户端重传。
// @Tags         模型管理
// @Accept       json
// @Produce      json
// @Param        id       path      string           true  "源模型ID" extensions(x-agent=model_id)
// @Param        request  body      CopyModelRequest true  "新模型名与可选展示名"
// @Success      201      {object}  handler.DataResponse{data=dto.ModelResponse}  "复制的模型"
// @Failure      400      {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "请求参数错误"
// @Failure      404      {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "模型不存在"
// @Failure      409      {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "同类型下模型同名"
// @Security     ApiKeyAuth
// @x-agent {"id":"model.copy","risk":"write","role":"admin","target":"model.get","label":"name"}
// @x-agent-hint "Copies a workspace-owned model configuration under a required new name (the new model's real provider model name). Choose model_id from model.list; builtin models cannot be copied. display_name is optional and defaults to name. The name must be unique among models of the same type (case-insensitive); a duplicate returns 409. Connection parameters and saved credentials are copied on the backend; never request or resend credentials. The copy is not the default and does not change agent or knowledge base bindings. Active local models are reused without downloading again; copying an unfinished or failed local model starts a background download, so read the returned model_id with model.get until its status is active or download_failed."
// @Router       /models/{id}/copy [post]
func (h *ModelHandler) CopyModel(c *gin.Context) {
	ctx := c.Request.Context()

	id := secutils.SanitizeForLog(c.Param("id"))
	if id == "" {
		logger.Error(ctx, "Model ID is empty")
		_ = c.Error(errors.NewBadRequestError("Model ID cannot be empty"))
		return
	}

	var req CopyModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Error(ctx, "Failed to parse request parameters", err)
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	if tenantID == 0 {
		logger.Error(ctx, "Tenant ID is empty")
		_ = c.Error(errors.NewBadRequestError("Workspace ID cannot be empty"))
		return
	}

	// 任务85 方案 C：name 必填（为空由 service 返回可读 400）；display_name
	// 省略时跟 name 一致，前端只填一个名字即可。
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = strings.TrimSpace(req.Name)
	}
	model, err := h.service.CopyModel(ctx, id, displayName, req.Name)
	if err != nil {
		if err == service.ErrModelNotFound {
			logger.Warnf(ctx, "Model not found, ID: %s", id)
			_ = c.Error(errors.NewNotFoundError("Model not found"))
			return
		}
		if appErr, ok := errors.IsAppError(err); ok {
			_ = c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	logger.Infof(ctx, "Model copied successfully, ID: %s, Name: %s",
		secutils.SanitizeForLog(model.ID),
		secutils.SanitizeForLog(model.Name),
	)
	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"data":    dto.NewModelResponse(ctx, model),
	})
}

// GetModel godoc
// @Summary      获取模型详情
// @Description  根据ID获取模型详情
// @Tags         模型管理
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "模型ID"  extensions(x-agent=model_id)
// @Success      200  {object}  handler.DataResponse{data=dto.ModelResponse}  "模型详情"
// @Failure      404  {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "模型不存在"
// @Security     ApiKeyAuth
// @x-agent      {"id":"model.get","risk":"read"}
// @Router       /models/{id} [get]
func (h *ModelHandler) GetModel(c *gin.Context) {
	ctx := c.Request.Context()

	logger.Info(ctx, "Start retrieving model")

	id := secutils.SanitizeForLog(c.Param("id"))
	if id == "" {
		logger.Error(ctx, "Model ID is empty")
		c.Error(errors.NewBadRequestError("Model ID cannot be empty"))
		return
	}

	logger.Infof(ctx, "Retrieving model, ID: %s", id)
	model, err := h.service.GetModelByID(ctx, id)
	if err != nil {
		if err == service.ErrModelNotFound {
			logger.Warnf(ctx, "Model not found, ID: %s", id)
			c.Error(errors.NewNotFoundError("Model not found"))
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	logger.Infof(ctx, "Retrieved model successfully, ID: %s, Name: %s", model.ID, model.Name)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    dto.NewModelResponse(ctx, model),
	})
}

// ListModels godoc
// @Summary      获取模型列表
// @Description  获取当前空间的所有模型
// @Tags         模型管理
// @Accept       json
// @Produce      json
// @Success      200  {object}  handler.DataResponse{data=[]dto.ModelResponse}  "模型列表"
// @Failure      400  {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "请求参数错误"
// @Security     ApiKeyAuth
// @x-agent      {"id":"model.list","risk":"read","max_items":200}
// @x-agent-hint "Lists the workspace's models by name, type and provider. An agent's chat model must be of type KnowledgeQA. base_url is shown only to users who may manage integrations and is empty for builtin models; keys are never shown. The provider is an id for model.get_provider."
// @Router       /models [get]
func (h *ModelHandler) ListModels(c *gin.Context) {
	ctx := c.Request.Context()

	logger.Info(ctx, "Start retrieving model list")

	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	if tenantID == 0 {
		logger.Error(ctx, "Tenant ID is empty")
		c.Error(errors.NewBadRequestError("Workspace ID cannot be empty"))
		return
	}

	models, err := h.service.ListModels(ctx)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	logger.Infof(ctx, "Retrieved model list successfully, Tenant ID: %d, Total: %d models", tenantID, len(models))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    dto.NewModelResponses(ctx, models),
	})
}

const modelDebugMaxInputBytes = 64 * 1024

// ModelDebugOptions contains the cross-provider parameters exposed by the
// model debugger. Pointer fields preserve explicit zero/false values.
type ModelDebugOptions struct {
	SystemPrompt string   `json:"system_prompt,omitempty"`
	Temperature  *float64 `json:"temperature,omitempty"`
	TopP         *float64 `json:"top_p,omitempty"`
	MaxTokens    *int     `json:"max_tokens,omitempty"`
	Thinking     *bool    `json:"thinking,omitempty"`
	// ReasoningEffort is the graded level; when set it overrides Thinking.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// Similarity makes an embedding test score the documents (and an
	// optional image) against the input as a search query.
	Similarity bool `json:"similarity,omitempty"`
}

func parseModelDebugOptions(raw string) (ModelDebugOptions, error) {
	var opts ModelDebugOptions
	if strings.TrimSpace(raw) == "" {
		return opts, nil
	}
	if err := json.Unmarshal([]byte(raw), &opts); err != nil {
		return opts, fmt.Errorf("invalid options: %w", err)
	}
	if opts.MaxTokens != nil && (*opts.MaxTokens < 1 || *opts.MaxTokens > 8192) {
		return opts, fmt.Errorf("max_tokens must be between 1 and 8192")
	}
	if opts.Temperature != nil && (*opts.Temperature < 0 || *opts.Temperature > 2) {
		return opts, fmt.Errorf("temperature must be between 0 and 2")
	}
	if opts.TopP != nil && (*opts.TopP <= 0 || *opts.TopP > 1) {
		return opts, fmt.Errorf("top_p must be greater than 0 and at most 1")
	}
	if _, ok := api.ParseReasoningEffort(opts.ReasoningEffort); !ok {
		return opts, fmt.Errorf("reasoning_effort must be one of %v", api.AllReasoningEfforts)
	}
	return opts, nil
}

// redactedDebugConfig masks the credentials inside an extra_config before it
// is echoed in the debug preview. The catalog's own Secret declaration is the
// source of truth — the same one the read path uses — so a new vendor field
// is covered by declaring it, whatever it is called. The name heuristic stays
// as a net under it, for keys no vendor declares (deployment overlays,
// hand-written rows).
func redactedDebugConfig(config map[string]string) map[string]string {
	if len(config) == 0 {
		return nil
	}
	declared := dto.AllSecretExtraConfigKeys()
	out := make(map[string]string, len(config))
	for key, value := range config {
		if declared[key] {
			out[key] = "[REDACTED]"
			continue
		}
		lower := strings.ToLower(key)
		if strings.Contains(lower, "secret") ||
			strings.Contains(lower, "token") ||
			strings.Contains(lower, "password") ||
			strings.Contains(lower, "api_key") ||
			strings.Contains(lower, "apikey") ||
			strings.Contains(lower, "authorization") {
			out[key] = "[REDACTED]"
			continue
		}
		out[key] = value
	}
	return out
}

func modelDebugRequestPreview(model *types.Model, input string, documents []string, opts ModelDebugOptions, fileName string, fileSize int64) gin.H {
	preview := gin.H{
		"model_id":   model.ID,
		"model_name": model.Name,
		"model_type": model.Type,
		"source":     model.Source,
		"provider":   model.Parameters.Provider,
		"input":      input,
		"options":    opts,
	}
	if len(documents) > 0 {
		preview["documents"] = documents
	}
	if fileName != "" {
		preview["file"] = gin.H{"name": fileName, "size": fileSize}
	}
	if model.Parameters.ExtraConfig != nil {
		preview["model_extra_config"] = redactedDebugConfig(model.Parameters.ExtraConfig)
	}
	if len(model.Parameters.CustomHeaders) > 0 {
		headerNames := make([]string, 0, len(model.Parameters.CustomHeaders))
		for name := range model.Parameters.CustomHeaders {
			headerNames = append(headerNames, name)
		}
		preview["custom_header_names"] = headerNames
	}
	return preview
}

func writeModelDebugResult(c *gin.Context, started time.Time, request gin.H, response any, callErr error, observations gin.H) {
	data := gin.H{
		"ok":           callErr == nil,
		"elapsed_ms":   time.Since(started).Milliseconds(),
		"request":      request,
		"raw_response": response,
		"observations": observations,
	}
	if callErr != nil {
		data["error"] = callErr.Error()
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

type modelDebugChatStreamResponse struct {
	Content          string                 `json:"content"`
	ReasoningContent string                 `json:"reasoning_content,omitempty"`
	ToolCalls        []types.LLMToolCall    `json:"tool_calls,omitempty"`
	FinishReason     string                 `json:"finish_reason,omitempty"`
	Usage            *types.TokenUsage      `json:"usage,omitempty"`
	StreamEvents     []types.StreamResponse `json:"stream_events"`
}

func consumeModelDebugChatStream(stream <-chan types.StreamResponse) (*modelDebugChatStreamResponse, error) {
	result := &modelDebugChatStreamResponse{
		StreamEvents: make([]types.StreamResponse, 0),
	}
	for event := range stream {
		result.StreamEvents = append(result.StreamEvents, event)
		switch event.ResponseType {
		case types.ResponseTypeThinking:
			result.ReasoningContent += event.Content
		case types.ResponseTypeAnswer:
			result.Content += event.Content
			if len(event.ToolCalls) > 0 {
				result.ToolCalls = event.ToolCalls
			}
			if event.FinishReason != "" {
				result.FinishReason = event.FinishReason
			}
			if event.Usage != nil {
				result.Usage = event.Usage
			}
		case types.ResponseTypeToolCall:
			if len(event.ToolCalls) > 0 {
				result.ToolCalls = event.ToolCalls
			}
		case types.ResponseTypeError:
			return result, fmt.Errorf("%s", event.Content)
		}
	}
	return result, nil
}

// Model metadata and the legacy vision switch both allow image chat tests.
func modelDebugChatAcceptsImages(model *types.Model) bool {
	if model.Parameters.SupportsVision {
		return true
	}
	if model.Source == types.ModelSourceLocal {
		return false
	}
	resolved, err := chat.Resolve(chat.ConfigFromModel(model, "", ""))
	return err == nil && resolved.Spec.AcceptsImages()
}

// DebugModel executes a saved model through the same service constructors used
// by production calls and returns the complete normalized response. Credentials
// stay server-side; the request preview contains only non-secret fields.
func (h *ModelHandler) DebugModel(c *gin.Context) {
	ctx := c.Request.Context()
	started := time.Now()
	id := secutils.SanitizeForLog(c.Param("id"))
	if id == "" {
		c.Error(errors.NewBadRequestError("Model ID cannot be empty"))
		return
	}

	model, err := h.service.GetModelByID(ctx, id)
	if err != nil {
		if err == service.ErrModelNotFound {
			c.Error(errors.NewNotFoundError("Model not found"))
			return
		}
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	// The optional file makes this a multipart body, so the cap has to be in
	// place before the first PostForm below — that call is what parses it, and
	// parsing is what buffers the upload to disk. Answer an oversized body here
	// too: the file is read with a `fileErr == nil` guard further down, which
	// would otherwise report a rejected upload as one that was never sent.
	limitUploadBody(c, secutils.GetMaxFileSize())
	if _, formErr := c.MultipartForm(); formErr != nil && isRequestBodyTooLarge(formErr) {
		c.Error(errors.NewBadRequestError(
			fmt.Sprintf("file cannot exceed %d MB", secutils.GetMaxFileSizeMB())))
		return
	}

	input := c.PostForm("input")
	if len(input) > modelDebugMaxInputBytes {
		c.Error(errors.NewBadRequestError("input is too long"))
		return
	}
	opts, err := parseModelDebugOptions(c.PostForm("options"))
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	var documents []string
	if rawDocuments := c.PostForm("documents"); strings.TrimSpace(rawDocuments) != "" {
		if err := json.Unmarshal([]byte(rawDocuments), &documents); err != nil {
			c.Error(errors.NewBadRequestError("documents must be a JSON string array"))
			return
		}
		if len(documents) > 100 {
			c.Error(errors.NewBadRequestError("documents cannot exceed 100 items"))
			return
		}
	}

	var (
		fileBytes []byte
		fileName  string
		fileSize  int64
	)
	if file, header, fileErr := c.Request.FormFile("file"); fileErr == nil {
		defer file.Close()
		fileName = header.Filename
		fileSize = header.Size
		maxFileBytes := secutils.GetMaxFileSize()
		maxFileSizeMB := secutils.GetMaxFileSizeMB()
		if fileSize > maxFileBytes {
			c.Error(errors.NewBadRequestError(fmt.Sprintf("file cannot exceed %d MB", maxFileSizeMB)))
			return
		}
		fileBytes, err = io.ReadAll(io.LimitReader(file, maxFileBytes+1))
		if err != nil {
			c.Error(errors.NewBadRequestError("failed to read uploaded file"))
			return
		}
		if int64(len(fileBytes)) > maxFileBytes {
			c.Error(errors.NewBadRequestError(fmt.Sprintf("file cannot exceed %d MB", maxFileSizeMB)))
			return
		}
		fileSize = int64(len(fileBytes))
	}

	var image api.EmbedImage
	if fileName != "" && model.Type != types.ModelTypeASR {
		image, err = imageprep.Prepare(fileBytes, imageprep.Limits{})
		if err != nil {
			_ = c.Error(errors.NewBadRequestError(err.Error()))
			return
		}
	}

	requestPreview := modelDebugRequestPreview(model, input, documents, opts, fileName, fileSize)
	observations := gin.H{}

	switch model.Type {
	case types.ModelTypeKnowledgeQA:
		if len(fileBytes) > 0 && !modelDebugChatAcceptsImages(model) {
			_ = c.Error(errors.NewBadRequestError("chat model does not accept images"))
			return
		}
		if strings.TrimSpace(input) == "" && len(fileBytes) == 0 {
			_ = c.Error(errors.NewBadRequestError("query cannot be empty"))
			return
		}
		instance, callErr := h.service.GetChatModel(ctx, id)
		if callErr != nil {
			writeModelDebugResult(c, started, requestPreview, nil, callErr, observations)
			return
		}
		messages := make([]chat.Message, 0, 2)
		if strings.TrimSpace(opts.SystemPrompt) != "" {
			messages = append(messages, chat.Message{Role: "system", Content: opts.SystemPrompt})
		}
		message := chat.Message{Role: "user", Content: input}
		if len(fileBytes) > 0 {
			message.Content = ""
			if strings.TrimSpace(input) != "" {
				message.MultiContent = append(message.MultiContent, chat.MessageContentPart{Type: "text", Text: input})
			}
			message.MultiContent = append(message.MultiContent, chat.MessageContentPart{
				Type: "image_url", ImageURL: &chat.ImageURL{URL: image.DataURI()},
			})
		}
		messages = append(messages, message)
		chatOpts := &chat.ChatOptions{}
		if opts.Temperature != nil {
			chatOpts.Temperature = *opts.Temperature
		}
		if opts.TopP != nil {
			chatOpts.TopP = *opts.TopP
		}
		if opts.MaxTokens != nil {
			chatOpts.MaxTokens = *opts.MaxTokens
		}
		chatOpts.Thinking = opts.Thinking
		if level, _ := api.ParseReasoningEffort(opts.ReasoningEffort); level != "" {
			chatOpts.ReasoningEffort = level
		}
		chatConfig := chat.ConfigFromModel(model, "", "")
		thinkingControl := chat.EffectiveThinkingControl(chatConfig)
		requestedLevel, requested := chatOpts.Reasoning()
		observations["stream"] = true
		observations["requested_thinking"] = requested && requestedLevel.Enabled()
		observations["requested_reasoning_effort"] = string(requestedLevel)
		observations["thinking_control"] = thinkingControl
		observations["thinking_parameter_sent"] = requested && thinkingControl != "none"
		if resolved, err := chat.Resolve(chatConfig); err == nil {
			observations["api"] = string(resolved.API)
			observations["capabilities"] = resolved.Capabilities()
		}

		stream, callErr := instance.ChatStream(ctx, messages, chatOpts)
		if callErr != nil {
			writeModelDebugResult(c, started, requestPreview, nil, callErr, observations)
			return
		}
		resp, callErr := consumeModelDebugChatStream(stream)
		if resp != nil {
			observations["reasoning_returned"] = strings.TrimSpace(resp.ReasoningContent) != ""
			observations["reasoning_characters"] = len([]rune(resp.ReasoningContent))
			observations["answer_characters"] = len([]rune(resp.Content))
		}
		writeModelDebugResult(c, started, requestPreview, resp, callErr, observations)
	case types.ModelTypeEmbedding:
		if opts.Similarity {
			h.debugEmbeddingSimilarity(c, id, input, documents, fileBytes, started, requestPreview, observations)
			return
		}
		if strings.TrimSpace(input) == "" && len(fileBytes) == 0 {
			_ = c.Error(errors.NewBadRequestError("input cannot be empty"))
			return
		}
		instance, callErr := h.service.GetEmbeddingModel(ctx, id)
		if callErr != nil {
			writeModelDebugResult(c, started, requestPreview, nil, callErr, observations)
			return
		}
		if len(fileBytes) > 0 {
			if strings.TrimSpace(input) != "" {
				_ = c.Error(errors.NewBadRequestError("test either text or an image for embedding"))
				return
			}
			imageModel, ok := embedding.AsImageEmbedder(instance)
			if !ok {
				_ = c.Error(errors.NewBadRequestError(embedding.ErrImagesUnsupported.Error()))
				return
			}
			prepared, prepErr := imageprep.Prepare(fileBytes, imageModel.ImageLimits())
			if prepErr != nil {
				_ = c.Error(errors.NewBadRequestError(prepErr.Error()))
				return
			}
			vectors, callErr := imageModel.BatchEmbedImages(ctx, []embedding.Image{prepared})
			observations["result_count"] = len(vectors)
			if len(vectors) > 0 {
				observations["dimension"] = len(vectors[0])
			}
			writeModelDebugResult(c, started, requestPreview, vectors, callErr, observations)
			return
		}
		vector, callErr := instance.Embed(ctx, input)
		observations["dimension"] = len(vector)
		writeModelDebugResult(c, started, requestPreview, vector, callErr, observations)
	case types.ModelTypeRerank:
		if strings.TrimSpace(input) == "" || (len(documents) == 0 && len(fileBytes) == 0) {
			_ = c.Error(errors.NewBadRequestError("query and documents cannot be empty"))
			return
		}
		instance, callErr := h.service.GetRerankModel(ctx, id)
		if callErr != nil {
			writeModelDebugResult(c, started, requestPreview, nil, callErr, observations)
			return
		}
		if len(fileBytes) > 0 {
			if len(documents) > 0 {
				_ = c.Error(errors.NewBadRequestError("test either text documents or an image for reranking"))
				return
			}
			imageModel, ok := rerank.AsImageReranker(instance)
			if !ok {
				_ = c.Error(errors.NewBadRequestError(rerank.ErrImagesUnsupported.Error()))
				return
			}
			prepared, prepErr := imageprep.Prepare(fileBytes, imageModel.ImageLimits())
			if prepErr != nil {
				_ = c.Error(errors.NewBadRequestError(prepErr.Error()))
				return
			}
			results, callErr := imageModel.RerankImages(ctx, input, []rerank.Image{prepared})
			observations["result_count"] = len(results)
			writeModelDebugResult(c, started, requestPreview, results, callErr, observations)
			return
		}
		results, callErr := instance.Rerank(ctx, input, documents)
		observations["result_count"] = len(results)
		writeModelDebugResult(c, started, requestPreview, results, callErr, observations)
	case types.ModelTypeVLLM:
		if len(fileBytes) == 0 {
			c.Error(errors.NewBadRequestError("image file is required"))
			return
		}
		instance, callErr := h.service.GetVLMModel(ctx, id)
		if callErr != nil {
			writeModelDebugResult(c, started, requestPreview, nil, callErr, observations)
			return
		}
		result, callErr := instance.Predict(ctx, [][]byte{fileBytes}, input)
		observations["answer_characters"] = len([]rune(result))
		writeModelDebugResult(c, started, requestPreview, result, callErr, observations)
	case types.ModelTypeASR:
		if len(fileBytes) == 0 {
			c.Error(errors.NewBadRequestError("audio file is required"))
			return
		}
		instance, callErr := h.service.GetASRModel(ctx, id)
		if callErr != nil {
			writeModelDebugResult(c, started, requestPreview, nil, callErr, observations)
			return
		}
		result, callErr := instance.Transcribe(ctx, fileBytes, fileName)
		if result != nil {
			observations["text_characters"] = len([]rune(result.Text))
			observations["segment_count"] = len(result.Segments)
		}
		writeModelDebugResult(c, started, requestPreview, result, callErr, observations)
	default:
		c.Error(errors.NewBadRequestError("unsupported model type"))
	}
}

// UpdateModelRequest defines the structure for model update requests
// Contains fields that can be updated for an existing model
type UpdateModelRequest struct {
	Name        string                 `json:"name"`
	DisplayName *string                `json:"display_name"`
	Description string                 `json:"description"`
	Parameters  *types.ModelParameters `json:"parameters"`
	Source      types.ModelSource      `json:"source"`
	Type        types.ModelType        `json:"type"`
	// IsDefault makes this model the workspace default for its own type
	// (任务83/A64⑦). Only a default-only body applies it; see
	// isDefaultOnlyUpdate. Same-type siblings are cleared.
	IsDefault *bool `json:"is_default"`
	// DefaultFor replaces the complete set of workspace-default purposes
	// for this model (model types plus "Utility"). nil keeps the model's
	// other purposes untouched.
	DefaultFor *[]string `json:"default_for"`
}

// isDefaultOnlyUpdate reports whether the PUT body is the model-management
// "设为默认" action and nothing else. Only then are is_default/default_for
// applied: a full model PUT — including the CLI's, which always sends
// "is_default": false — carries the whole row and must not silently clear the
// workspace default.
func (r *UpdateModelRequest) isDefaultOnlyUpdate() bool {
	if r.IsDefault == nil && r.DefaultFor == nil {
		return false
	}
	return r.Name == "" && r.DisplayName == nil && r.Description == "" &&
		r.Source == "" && r.Type == "" && r.Parameters == nil
}

// UpdateModel godoc
// @Summary      更新模型
// @Description  更新模型配置信息
// @Tags         模型管理
// @Accept       json
// @Produce      json
// @Param        id       path      string              true  "模型ID"
// @Param        request  body      UpdateModelRequest  true  "更新信息"
// @Success      200      {object}  handler.DataResponse{data=dto.ModelResponse}  "更新后的模型"
// @Failure      404      {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "模型不存在"
// @Security     ApiKeyAuth
// @Router       /models/{id} [put]
func (h *ModelHandler) UpdateModel(c *gin.Context) {
	ctx := c.Request.Context()

	logger.Info(ctx, "Start updating model")

	id := secutils.SanitizeForLog(c.Param("id"))
	if id == "" {
		logger.Error(ctx, "Model ID is empty")
		c.Error(errors.NewBadRequestError("Model ID cannot be empty"))
		return
	}

	var req UpdateModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Error(ctx, "Failed to parse request parameters", err)
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}

	// 任务83/A64⑦：「设为默认」只提交 is_default / default_for。走独立分支，
	// 避免把 PUT 当成整行覆盖（parameters 缺省会清空接入配置）。
	if req.isDefaultOnlyUpdate() {
		h.applyModelDefault(c, id, &req)
		return
	}
	if (req.IsDefault != nil && *req.IsDefault) || req.DefaultFor != nil {
		logger.Warnf(ctx,
			"deprecated: is_default/default_for in a full PUT /models/%s body are ignored; send a default-only body", id)
	}

	logger.Infof(ctx, "Retrieving model information, ID: %s", id)
	model, err := h.service.GetModelByID(ctx, id)
	if err != nil {
		if err == service.ErrModelNotFound {
			logger.Warnf(ctx, "Model not found, ID: %s", id)
			c.Error(errors.NewNotFoundError("Model not found"))
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	// Update model fields if they are provided in the request
	if req.Name != "" {
		model.Name = req.Name
	}
	if req.DisplayName != nil {
		model.DisplayName = secutils.SanitizeForLog(*req.DisplayName)
	}
	model.Description = req.Description

	// SSRF validation for updated model BaseURL
	if req.Parameters != nil && req.Parameters.BaseURL != "" {
		if err := secutils.ValidateURLForSSRF(req.Parameters.BaseURL); err != nil {
			logger.Warnf(ctx, "SSRF validation failed for model BaseURL: %v", err)
			c.Error(errors.NewBadRequestError(secutils.FormatSSRFError("Base URL", req.Parameters.BaseURL, err)))
			return
		}
	}
	effectiveName, effectiveType := req.Name, req.Type
	if effectiveName == "" {
		effectiveName = model.Name
	}
	if effectiveType == "" {
		effectiveType = model.Type
	}
	// An omitted parameters object keeps the stored endpoint/keys instead of
	// zeroing them. The CLI always sends one; partial updates and the
	// default-only action above may not.
	if req.Parameters != nil {
		if err := validateCatalogParameters(effectiveName, effectiveType, req.Parameters); err != nil {
			_ = c.Error(errors.NewBadRequestError(err.Error()))
			return
		}
		// Credentials (api_key, app_secret) NEVER flow through this endpoint —
		// they live behind the /credentials subresource. Force-preserve them by
		// snapshotting the stored values before copying request fields in, so
		// that even a misbehaving caller that puts api_key in the body cannot
		// clobber a stored credential. Log a warning to spot stale callers.
		storedAPIKey := model.Parameters.APIKey
		storedAppSecret := model.Parameters.AppSecret
		if req.Parameters.APIKey != "" && req.Parameters.APIKey != storedAPIKey {
			logger.Warnf(ctx,
				"deprecated: api_key in PUT /models/%s body is ignored; use PUT /credentials instead", id)
		}
		if req.Parameters.AppSecret != "" && req.Parameters.AppSecret != storedAppSecret {
			logger.Warnf(ctx,
				"deprecated: app_secret in PUT /models/%s body is ignored; use PUT /credentials instead", id)
		}
		newParams := *req.Parameters
		newParams.APIKey = storedAPIKey
		newParams.AppSecret = storedAppSecret
		// Preserve backend-managed fields not sent by the frontend either.
		newParams.ParameterSize = model.Parameters.ParameterSize
		if newParams.InterfaceType == "" {
			newParams.InterfaceType = model.Parameters.InterfaceType
		}
		if newParams.AppID == "" {
			newParams.AppID = model.Parameters.AppID
		}
		// extra_config is replaced wholesale here, but GET redacts the vendor's
		// secret extra fields (dto.NewModelResponse), so a UI round-trip carries
		// no value for them — keep the stored secret unless the caller sent a new
		// one. This also covers the request that omits extra_config entirely.
		// Both vendor identities are passed: moving the row to another vendor
		// must drop the old credential, not merge it back in.
		newParams.ExtraConfig = dto.PreserveStoredSecretExtras(
			model.Parameters.ExtraConfig, newParams.ExtraConfig,
			dto.VendorRef{Provider: model.Parameters.Provider, BaseURL: model.Parameters.BaseURL},
			dto.VendorRef{Provider: newParams.Provider, BaseURL: newParams.BaseURL},
		)
		model.Parameters = newParams
	}

	// SDK updates omit source and type. Keep the stored source and persist
	// the effective type used for parameter validation when they are absent.
	if req.Source != "" {
		model.Source = req.Source
	}
	model.Type = effectiveType

	logger.Infof(ctx, "Updating model, ID: %s, Name: %s", id, model.Name)
	if err := h.service.UpdateModel(ctx, model); err != nil {
		if appErr, ok := errors.IsAppError(err); ok {
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	logger.Infof(ctx, "Model updated successfully, ID: %s", id)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    dto.NewModelResponse(ctx, model),
	})
}

// applyModelDefault runs the default-only PUT branch (任务83/A64⑦).
// Authorization lives in the service (requireCompanyModelWrite → 403 for
// department tenants); this wrapper adds the audit row and the response.
func (h *ModelHandler) applyModelDefault(c *gin.Context, id string, req *UpdateModelRequest) {
	ctx := c.Request.Context()
	var defaultFor []string
	if req.DefaultFor != nil {
		defaultFor = *req.DefaultFor
	}
	model, err := h.service.SetModelDefault(ctx, id, defaultFor, req.IsDefault)
	if err != nil {
		if err == service.ErrModelNotFound {
			_ = c.Error(errors.NewNotFoundError("Model not found"))
			return
		}
		if appErr, ok := errors.IsAppError(err); ok {
			_ = c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	h.auditModelDefault(c, model)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    dto.NewModelResponse(ctx, model),
	})
}

// auditModelDefault records who made which model the default for which
// purposes. Audit failure never fails the operation.
func (h *ModelHandler) auditModelDefault(c *gin.Context, model *types.Model) {
	if h.audit == nil || model == nil {
		return
	}
	ctx := c.Request.Context()
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return
	}
	actorUserID, _ := types.UserIDFromContext(ctx)
	details, err := json.Marshal(map[string]interface{}{
		"model_name": model.Name,
		"model_type": string(model.Type),
		"purposes":   model.DefaultFor,
		"is_default": model.IsDefault,
	})
	if err != nil {
		logger.Warnf(ctx, "model default audit marshal failed: %v", err)
		return
	}
	entry := &types.AuditLog{
		TenantID:      tenantID,
		ActorUserID:   actorUserID,
		ActorRole:     string(types.TenantRoleFromContext(ctx)),
		Action:        types.AuditActionModelDefaultChanged,
		ScopeType:     "model",
		ScopeID:       model.ID,
		TargetType:    "model",
		TargetID:      model.ID,
		RequestPath:   c.Request.URL.Path,
		RequestMethod: c.Request.Method,
		Outcome:       types.AuditOutcomeSuccess,
		Details:       types.JSON(details),
	}
	if err := h.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "model default audit failed: model=%s err=%v", model.ID, err)
	}
}

// PatchModelRequest is the body of PATCH /models/{id}.
type PatchModelRequest struct {
	// 新的显示名称，空字符串表示改回使用模型名
	DisplayName *string `json:"display_name" extensions:"x-agent"`
	// 新的描述
	Description *string `json:"description" extensions:"x-agent"`
}

// PatchModel godoc
// @Summary      修改模型显示信息
// @Description  只修改显示名称和描述；接入配置与凭据保持不变。
// @Tags         模型管理
// @Accept       json
// @Produce      json
// @Param        id       path      string             true  "模型ID"  extensions(x-agent=model_id)
// @Param        request  body      PatchModelRequest  true  "要修改的字段"
// @Success      200      {object}  handler.DataResponse{data=dto.ModelResponse}  "更新后的模型"
// @Failure      400      {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "请求参数错误"
// @Failure      403      {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "内置模型只能由系统管理员修改"
// @Failure      404      {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "模型不存在"
// @Security     ApiKeyAuth
// @x-agent      {"id":"model.update","risk":"write","role":"admin","target":"model.get","label":"name"}
// @x-agent-hint "Renames a model for display or changes its description; its endpoint, key and settings stay as they are. To change those, give the user open_page with model_id."
// @Router       /models/{id} [patch]
func (h *ModelHandler) PatchModel(c *gin.Context) {
	ctx := c.Request.Context()
	id := secutils.SanitizeForLog(c.Param("id"))
	if id == "" {
		_ = c.Error(errors.NewBadRequestError("Model ID cannot be empty"))
		return
	}
	var req PatchModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	if req.DisplayName == nil && req.Description == nil {
		_ = c.Error(errors.NewBadRequestError("display_name or description is required"))
		return
	}

	model, err := h.service.GetModelByID(ctx, id)
	if err != nil {
		if err == service.ErrModelNotFound {
			_ = c.Error(errors.NewNotFoundError("Model not found"))
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	if req.DisplayName != nil {
		model.DisplayName = secutils.SanitizeForLog(strings.TrimSpace(*req.DisplayName))
	}
	if req.Description != nil {
		model.Description = *req.Description
	}
	if err := h.service.UpdateModel(ctx, model); err != nil {
		if appErr, ok := errors.IsAppError(err); ok {
			_ = c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    dto.NewModelResponse(ctx, model),
	})
}

// DeleteModel godoc
// @Summary      删除模型
// @Description  删除指定的模型
// @Tags         模型管理
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "模型ID"  extensions(x-agent=model_id)
// @Success      200  {object}  handler.MessageResponse  "删除成功"
// @Failure      400  {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "模型仍被知识库、智能体或长期记忆引用"
// @Failure      404  {object}  github_com_Tencent_WeKnora_internal_errors.AppError         "模型不存在"
// @Security     ApiKeyAuth
// @x-agent      {"id":"model.delete","risk":"destructive","role":"admin","target":"model.get","label":"name"}
// @x-agent-hint "Deletes a model with its saved key. Refused while a knowledge base, agent or long-term memory still uses it; the error names them, so tell the user what to switch first. Cannot be undone."
// @Router       /models/{id} [delete]
func (h *ModelHandler) DeleteModel(c *gin.Context) {
	ctx := c.Request.Context()

	logger.Info(ctx, "Start deleting model")

	id := secutils.SanitizeForLog(c.Param("id"))
	if id == "" {
		logger.Error(ctx, "Model ID is empty")
		c.Error(errors.NewBadRequestError("Model ID cannot be empty"))
		return
	}

	logger.Infof(ctx, "Deleting model, ID: %s", id)
	if err := h.service.DeleteModel(ctx, id); err != nil {
		if err == service.ErrModelNotFound {
			logger.Warnf(ctx, "Model not found, ID: %s", id)
			c.Error(errors.NewNotFoundError("Model not found"))
			return
		}
		if appErr, ok := errors.IsAppError(err); ok {
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	logger.Infof(ctx, "Model deleted successfully, ID: %s", id)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Model deleted",
	})
}

// validateCatalogParameters rejects protocol / compat overrides the catalog
// cannot interpret (unknown extra_config.api, unknown compat keys, bad
// reasoning levels) so a typo fails at save time instead of at the first
// call. Every model type is checked; see modelruntime.ValidateRow.
func validateCatalogParameters(name string, modelType types.ModelType, params *types.ModelParameters) error {
	return modelruntime.ValidateRow(name, modelType, params)
}
