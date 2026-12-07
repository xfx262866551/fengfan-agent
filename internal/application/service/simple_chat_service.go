package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// ErrOpenAIAgentNotFound indicates the requested model/agent does not exist in the tenant.
var ErrOpenAIAgentNotFound = errors.New("agent not found")

type openAIConversationKeyCtx struct{}
type openAIChatOptionsCtx struct{}

// OpenAIChatOptions carries optional external tool specifications (`tools`, `tool_choice`)
// and streaming tool-call delta hooks for POST /v1/chat/completions (Task 219 / A125).
type OpenAIChatOptions struct {
	Tools            []types.OpenAIToolSpec
	ToolChoice       string
	OnToolCallsDelta func(calls []types.OpenAIToolCall)
}

func WithOpenAIChatOptions(ctx context.Context, opts OpenAIChatOptions) context.Context {
	return context.WithValue(ctx, openAIChatOptionsCtx{}, opts)
}

func OpenAIChatOptionsFromContext(ctx context.Context) (OpenAIChatOptions, bool) {
	if ctx == nil {
		return OpenAIChatOptions{}, false
	}
	v, ok := ctx.Value(openAIChatOptionsCtx{}).(OpenAIChatOptions)
	return v, ok
}

// WithOpenAIConversationKey attaches a caller-scoped conversation/user key so S3 can
// deterministically reuse one Session across multi-turn API calls and stabilize A/B bucketing.
func WithOpenAIConversationKey(ctx context.Context, key string) context.Context {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, openAIConversationKeyCtx{}, trimmed)
}

func openAIConversationKeyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(openAIConversationKeyCtx{}).(string)
	return strings.TrimSpace(v)
}

// SimpleChatService bridges S3 OpenAI-compatible /v1/chat/completions requests
// into the real AgentQA / KnowledgeQA execution pipeline with full streaming support.
type SimpleChatService struct {
	sessionSvc       interfaces.SessionService
	messageSvc       interfaces.MessageService
	agentSvc         interfaces.CustomAgentService
	tenantSvc        interfaces.TenantService
	modelSvc         interfaces.ModelService
	promptVersionSvc *AgentPromptVersionService
	systemSettings   interfaces.SystemSettingService
	auditSvc         interfaces.AuditLogService
	testChatFactory  func(ctx context.Context, modelID string) (chat.Chat, error)
}

// NewSimpleChatService constructs the real S3 chat bridge service.
func NewSimpleChatService(
	sessionSvc interfaces.SessionService,
	messageSvc interfaces.MessageService,
	agentSvc interfaces.CustomAgentService,
	tenantSvc interfaces.TenantService,
) *SimpleChatService {
	return &SimpleChatService{
		sessionSvc: sessionSvc,
		messageSvc: messageSvc,
		agentSvc:   agentSvc,
		tenantSvc:  tenantSvc,
	}
}

// SetGuardrails wires Phase 1c input/output security guardrails and audit service into S3.
func (s *SimpleChatService) SetGuardrails(
	settings interfaces.SystemSettingService, audit interfaces.AuditLogService,
) {
	if s != nil {
		s.systemSettings = settings
		s.auditSvc = audit
	}
}

// WithModelService wires ModelService so `/v1/chat/completions` can forward native `tools` / `tool_choice`
// directly to the agent's underlying LLM (Task 219 / A125).
func (s *SimpleChatService) WithModelService(modelSvc interfaces.ModelService) *SimpleChatService {
	if s != nil {
		s.modelSvc = modelSvc
	}
	return s
}

// WithPromptVersionService wires S4 prompt versioning and A/B resolution into direct tool-calling chat.
func (s *SimpleChatService) WithPromptVersionService(pvs *AgentPromptVersionService) *SimpleChatService {
	if s != nil {
		s.promptVersionSvc = pvs
	}
	return s
}

func messagesContainToolProtocol(messages []types.OpenAIChatMessage) bool {
	for _, m := range messages {
		if strings.EqualFold(strings.TrimSpace(m.Role), "tool") || len(m.ToolCalls) > 0 {
			return true
		}
	}
	return false
}

// SetChatFactoryForTest injects a deterministic chat.Chat factory in unit tests.
func (s *SimpleChatService) SetChatFactoryForTest(fn func(ctx context.Context, modelID string) (chat.Chat, error)) {
	if s != nil {
		s.testChatFactory = fn
	}
}

// ExecuteChat resolves the tenant-scoped agent, creates or reuses a stable API session,
// enforces Phase 1c input/output guardrails, executes AgentQA or KnowledgeQA over an EventBus,
// streams deduplicated answer deltas via onDelta, and returns content + token usage.
func (s *SimpleChatService) ExecuteChat(
	ctx context.Context,
	tenantID uint64,
	agentID string,
	messages []types.OpenAIChatMessage,
	onDelta func(delta string),
) (*types.OpenAIChatResult, error) {
	if tenantID == 0 {
		return nil, errors.New("missing tenant context")
	}
	ctx = ensureTenantContextForAPI(ctx, tenantID, s.tenantSvc)
	ctx = types.WithUsageScene(ctx, types.SceneAPI)

	agentDef, err := s.resolveTenantAgent(ctx, tenantID, agentID)
	if err != nil {
		return nil, err
	}

	chatOpts, hasChatOpts := OpenAIChatOptionsFromContext(ctx)
	if (hasChatOpts && len(chatOpts.Tools) > 0 && chatOpts.ToolChoice != "none") || messagesContainToolProtocol(messages) {
		return s.executeDirectToolChat(ctx, tenantID, agentDef, messages, chatOpts, onDelta)
	}

	// Split prior conversation history and final user message.
	lastUserIdx := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.EqualFold(strings.TrimSpace(messages[i].Role), "user") &&
			(strings.TrimSpace(messages[i].Content) != "" || len(messages[i].ImageURLs) > 0) {
			lastUserIdx = i
			break
		}
	}
	if lastUserIdx < 0 {
		return nil, errors.New("no user message found")
	}
	userQuery := strings.TrimSpace(messages[lastUserIdx].Content)
	userImages := append([]string(nil), messages[lastUserIdx].ImageURLs...)
	if userQuery == "" && len(userImages) > 0 {
		userQuery = "请分析附图内容并回答。"
	}

	// P0-6 + PROD-P0-03: External API callers must NOT override or inject system instructions;
	// caller-supplied "system" role messages are intentionally dropped, and ALL non-system
	// history/user messages pass through Phase 1c prompt-injection filtering before persistence or LLM execution.
	effectiveQuery := userQuery
	for i := 0; i <= lastUserIdx; i++ {
		if !strings.EqualFold(strings.TrimSpace(messages[i].Role), "system") {
			if txt := strings.TrimSpace(messages[i].Content); txt != "" {
				if gErr := CheckAgentInputGuardrail(ctx, s.systemSettings, s.auditSvc, txt, "s3_openai_api", ""); gErr != nil {
					return nil, gErr
				}
			}
		}
	}
	ctx = types.WithInputGuardrailChecked(ctx)

	// P1-16: Reuse a deterministic session when caller supplies user/session key or multi-turn history,
	// preventing unbounded sessions-table growth and keeping S4 A/B bucketing sticky across turns.
	createdSession, reusedSession, err := s.resolveOrCreateAPISession(ctx, tenantID, agentDef, messages[:lastUserIdx])
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	// Persist multi-turn history messages only when initializing a brand-new session.
	if s.messageSvc != nil && !reusedSession {
		for i := 0; i < lastUserIdx; i++ {
			role := strings.ToLower(strings.TrimSpace(messages[i].Role))
			content := strings.TrimSpace(messages[i].Content)
			if content == "" || (role != "user" && role != "assistant") {
				continue
			}
			_, _ = s.messageSvc.CreateMessage(ctx, &types.Message{
				ID:          uuid.NewString(),
				SessionID:   createdSession.ID,
				Role:        role,
				Content:     content,
				IsCompleted: true,
			})
		}
	}

	userMsgID := uuid.NewString()
	assistantMsgID := uuid.NewString()
	var assistantMsg *types.Message
	if s.messageSvc != nil {
		_, _ = s.messageSvc.CreateMessage(ctx, &types.Message{
			ID:          userMsgID,
			SessionID:   createdSession.ID,
			Role:        "user",
			Content:     effectiveQuery,
			IsCompleted: true,
		})
		assistantMsg, _ = s.messageSvc.CreateMessage(ctx, &types.Message{
			ID:          assistantMsgID,
			SessionID:   createdSession.ID,
			Role:        "assistant",
			Content:     "",
			IsCompleted: false,
		})
	}

	maskStreamChunks := IsAgentOutputGuardMaskEnabled(ctx, s.systemSettings)
	streamSanitizer := NewStreamingOutputSanitizer(maskStreamChunks)
	var emitMu sync.Mutex

	emitChunk := func(chunk string) {
		if onDelta == nil || chunk == "" {
			return
		}
		emitMu.Lock()
		safe := streamSanitizer.Push(chunk)
		emitMu.Unlock()
		if safe != "" {
			onDelta(safe)
		}
	}
	flushStreamChunks := func() {
		if onDelta == nil {
			return
		}
		emitMu.Lock()
		tail := streamSanitizer.Flush()
		emitMu.Unlock()
		if tail != "" {
			onDelta(tail)
		}
	}

	bus := event.NewEventBus()
	var (
		mu            sync.Mutex
		answerBuilder strings.Builder
		deltaEmitted  bool
		usage         *types.TokenUsage
		pipelineErr   error
		doneOnce      sync.Once
		doneCh        = make(chan struct{})
	)
	markDone := func() {
		doneOnce.Do(func() {
			close(doneCh)
		})
	}

	bus.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(event.AgentFinalAnswerData)
		if !ok {
			return nil
		}
		var chunkToEmit string
		mu.Lock()
		if data.Content != "" {
			if data.Replace {
				// P1-15: Replace carries the full replacement text, not an incremental delta.
				// Only emit the unstreamed suffix (or full text if nothing was streamed yet) so SSE clients never duplicate content.
				prev := answerBuilder.String()
				answerBuilder.Reset()
				answerBuilder.WriteString(data.Content)
				if !deltaEmitted {
					chunkToEmit = data.Content
					deltaEmitted = true
				} else if strings.HasPrefix(data.Content, prev) {
					chunkToEmit = data.Content[len(prev):]
				}
			} else {
				answerBuilder.WriteString(data.Content)
				chunkToEmit = data.Content
				deltaEmitted = true
			}
		}
		if u, okU := data.Usage.(*types.TokenUsage); okU && u != nil {
			cp := *u
			usage = &cp
		}
		isDone := data.Done
		mu.Unlock()
		emitChunk(chunkToEmit)
		if isDone {
			markDone()
		}
		return nil
	})

	bus.On(event.EventAgentComplete, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(event.AgentCompleteData)
		if !ok {
			markDone()
			return nil
		}
		var lateDelta string
		mu.Lock()
		if data.FinalAnswer != "" && answerBuilder.Len() == 0 {
			answerBuilder.WriteString(data.FinalAnswer)
			if !deltaEmitted {
				lateDelta = data.FinalAnswer
				deltaEmitted = true
			}
		}
		if u, okU := data.Usage.(*types.TokenUsage); okU && u != nil {
			cp := *u
			usage = &cp
		}
		mu.Unlock()
		emitChunk(lateDelta)
		markDone()
		return nil
	})

	bus.On(event.EventChatComplete, func(_ context.Context, _ event.Event) error {
		markDone()
		return nil
	})

	bus.On(event.EventStop, func(_ context.Context, _ event.Event) error {
		markDone()
		return nil
	})

	bus.On(event.EventError, func(_ context.Context, evt event.Event) error {
		if data, ok := evt.Data.(event.ErrorData); ok && strings.TrimSpace(data.Error) != "" {
			mu.Lock()
			if pipelineErr == nil {
				pipelineErr = errors.New(data.Error)
			}
			mu.Unlock()
		}
		markDone()
		return nil
	})

	agentCopy := *agentDef
	qaReq := &types.QARequest{
		Session:            createdSession,
		Query:              effectiveQuery,
		AssistantMessageID: assistantMsgID,
		UserMessageID:      userMsgID,
		CustomAgent:        &agentCopy,
		SummaryModelID:     agentCopy.Config.ModelID,
		WebSearchEnabled:   agentCopy.Config.WebSearchEnabled,
		ImageURLs:          userImages,
		Mode:               types.RunModeUnattended,
	}

	var runErr error
	if agentCopy.IsAgentMode() {
		runErr = s.sessionSvc.AgentQA(ctx, qaReq, bus)
	} else {
		// KnowledgeQA spawns its CHAT_COMPLETION_STREAM reader goroutine and returns nil immediately;
		// we must wait until the terminal Done=true answer chunk or EventError arrives before returning,
		// otherwise c.Request.Context() cancels the stream mid-flight and returns empty content.
		runErr = s.sessionSvc.KnowledgeQA(ctx, qaReq, bus)
		if runErr == nil {
			select {
			case <-doneCh:
			case <-ctx.Done():
				runErr = ctx.Err()
			}
		}
	}

	mu.Lock()
	finalText := strings.TrimSpace(answerBuilder.String())
	if runErr == nil {
		runErr = pipelineErr
	}
	capturedUsage := usage
	mu.Unlock()
	flushStreamChunks()

	// P0-6: Apply Phase 1c output review/masking before persisting and returning.
	finalText, _ = ApplyAgentOutputGuardrail(ctx, s.systemSettings, s.auditSvc, finalText, createdSession.ID, assistantMsgID)

	if assistantMsg != nil && s.messageSvc != nil {
		assistantMsg.Content = finalText
		assistantMsg.IsCompleted = true
		assistantMsg.UpdatedAt = time.Now()
		if capturedUsage != nil {
			assistantMsg.Usage = capturedUsage
		}
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		if err := s.messageSvc.UpdateMessage(persistCtx, assistantMsg); err != nil {
			logger.Warnf(persistCtx, "S3 OpenAI chat: persist assistant message failed: %v", err)
		}
		cancel()
	}

	inTok, outTok, totalTok := 0, 0, 0
	isEstimated := false
	if capturedUsage != nil {
		inTok = capturedUsage.PromptTokens
		outTok = capturedUsage.CompletionTokens
		totalTok = capturedUsage.TotalTokens
		if totalTok == 0 {
			totalTok = inTok + outTok
		}
	}
	// P1-17: Even on error/disconnect, preserve real captured usage (or partial output estimate)
	// and explicitly flag IsEstimated so api_key_usage_records reconciles with llm_usage.
	if totalTok == 0 && (runErr == nil || finalText != "") {
		inTok = estimateApproxTokens(effectiveQuery)
		outTok = estimateApproxTokens(finalText)
		totalTok = inTok + outTok
		if totalTok > 0 {
			isEstimated = true
		}
	}

	partialOrFinal := &types.OpenAIChatResult{
		Content:      finalText,
		InputTokens:  inTok,
		OutputTokens: outTok,
		TotalTokens:  totalTok,
		IsEstimated:  isEstimated,
		SessionID:    createdSession.ID,
		AgentName:    agentDef.Name,
	}
	if runErr != nil {
		return partialOrFinal, runErr
	}
	return partialOrFinal, nil
}

func (s *SimpleChatService) resolveOrCreateAPISession(
	ctx context.Context,
	tenantID uint64,
	agentDef *types.CustomAgent,
	_ []types.OpenAIChatMessage,
) (*types.Session, bool, error) {
	// 任务203/R1-#3：仅当调用方显式携带 X-Session-ID 或 user 标识时才跨轮次复用会话；
	// 禁止按首条提问文本哈希派生确定性 sessionID，杜绝共用同一把租户 API Key 的不同终端用户串话泄密。
	convKey := openAIConversationKeyFromContext(ctx)

	sessionID := ""
	if convKey != "" {
		callerSubject := types.CallerFromContext(ctx).UserID
		if scope, isKey := types.TenantAPIKeyScopeFromContext(ctx); isKey {
			callerSubject = fmt.Sprintf("key:%d", scope.KeyID)
		}
		seed := fmt.Sprintf("s3:%d:%s:%s:%s", tenantID, callerSubject, agentDef.ID, convKey)
		sessionID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(seed)).String()
		if existing, err := s.sessionSvc.GetSession(ctx, sessionID); err == nil && existing != nil && existing.TenantID == tenantID {
			return existing, true, nil
		}
	}
	if sessionID == "" {
		sessionID = uuid.NewString()
	}

	session := &types.Session{
		ID:       sessionID,
		TenantID: tenantID,
		Title:    fmt.Sprintf("API: %s", agentDef.Name),
	}
	types.StampSessionOwnerSource(ctx, session)
	created, err := s.sessionSvc.CreateSession(ctx, session)
	if err != nil {
		if convKey != "" {
			if existing, getErr := s.sessionSvc.GetSession(ctx, sessionID); getErr == nil && existing != nil && existing.TenantID == tenantID {
				return existing, true, nil
			}
		}
		return nil, false, err
	}
	return created, false, nil
}

func (s *SimpleChatService) resolveTenantAgent(
	ctx context.Context, tenantID uint64, agentID string,
) (*types.CustomAgent, error) {
	if s.agentSvc == nil {
		return nil, errors.New("custom agent service is not configured")
	}
	if types.IsBuiltinAgentID(agentID) {
		ag, err := s.agentSvc.GetAgentByID(ctx, agentID)
		if err != nil || ag == nil {
			return nil, ErrOpenAIAgentNotFound
		}
		return ag, nil
	}
	ag, err := s.agentSvc.GetAgentByIDAndTenant(ctx, agentID, tenantID)
	if err != nil || ag == nil {
		return nil, ErrOpenAIAgentNotFound
	}
	// Enforce Task 171 private agent visibility — applies to BOTH JWT and API key callers (GAP-4 / A2).
	if ag.Visibility == types.AgentVisibilityPrivate {
		scope, isAPIKey := types.TenantAPIKeyScopeFromContext(ctx)
		caller := types.CallerFromContext(ctx)

		if isAPIKey {
			// API key path: allow if explicitly listed in AgentIDs OR the key creator is the agent's owner.
			explicitlyGranted := len(scope.AgentIDs) > 0 && scope.HasAgentAccessByScope(ag.ID)
			creatorOwned := scope.CreatedBy != "" && ag.CreatedBy != "" && scope.CreatedBy == ag.CreatedBy
			if !explicitlyGranted && !creatorOwned {
				return nil, ErrOpenAIAgentNotFound
			}
		} else {
			isAdmin := caller.Role == types.TenantRoleAdmin || caller.Role == types.TenantRoleOwner
			if !isAdmin && caller.UserID != ag.CreatedBy {
				return nil, ErrOpenAIAgentNotFound
			}
		}
	}
	return ag, nil
}

func ensureTenantContextForAPI(
	ctx context.Context, tenantID uint64, tenantSvc interfaces.TenantService,
) context.Context {
	if cur, ok := types.TenantIDFromContext(ctx); !ok || cur == 0 {
		ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	}
	if ctx.Value(types.TenantInfoContextKey) == nil && tenantSvc != nil {
		if t, err := tenantSvc.GetTenantByID(ctx, tenantID); err == nil && t != nil {
			ctx = context.WithValue(ctx, types.TenantInfoContextKey, t)
		}
	}
	return ctx
}

func estimateApproxTokens(s string) int {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	if n == 0 {
		return 0
	}
	est := (n + 1) / 2
	if est < 1 {
		return 1
	}
	return est
}

func (s *SimpleChatService) resolveDirectChatModel(ctx context.Context, modelID string) (chat.Chat, error) {
	if s.testChatFactory != nil {
		return s.testChatFactory(ctx, modelID)
	}
	if s.modelSvc == nil {
		return nil, errors.New("model service is not configured for tool-calling completion")
	}
	resolvedID := strings.TrimSpace(modelID)
	if resolvedID == "" {
		models, err := s.modelSvc.ListModels(ctx)
		if err != nil {
			return nil, fmt.Errorf("list models: %w", err)
		}
		var fallbackID string
		for _, m := range models {
			if m == nil || m.Type != types.ModelTypeKnowledgeQA {
				continue
			}
			if m.IsDefault {
				resolvedID = m.ID
				break
			}
			if fallbackID == "" {
				fallbackID = m.ID
			}
		}
		if resolvedID == "" {
			resolvedID = fallbackID
		}
	}
	if resolvedID == "" {
		return nil, errors.New("no chat model configured for agent")
	}
	return s.modelSvc.GetChatModel(ctx, resolvedID)
}

func (s *SimpleChatService) executeDirectToolChat(
	ctx context.Context,
	tenantID uint64,
	agentDef *types.CustomAgent,
	messages []types.OpenAIChatMessage,
	opts OpenAIChatOptions,
	onDelta func(delta string),
) (*types.OpenAIChatResult, error) {
	// P0-6: Enforce input guardrails on ALL caller-supplied non-system messages (including assistant history & tool args); drop external system overrides.
	for _, m := range messages {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role == "system" || role == "developer" {
			continue
		}
		if txt := strings.TrimSpace(m.Content); txt != "" {
			if gErr := CheckAgentInputGuardrail(ctx, s.systemSettings, s.auditSvc, txt, "s3_openai_api", ""); gErr != nil {
				return nil, gErr
			}
		}
		for _, tc := range m.ToolCalls {
			if argTxt := strings.TrimSpace(tc.Function.Arguments); argTxt != "" {
				if gErr := CheckAgentInputGuardrail(ctx, s.systemSettings, s.auditSvc, argTxt, "s3_openai_api", ""); gErr != nil {
					return nil, gErr
				}
			}
		}
	}

	ctx = types.WithChatMetering(types.WithUsageAgent(ctx, agentDef.ID, agentDef.Name))
	chatModel, err := s.resolveDirectChatModel(ctx, agentDef.Config.ModelID)
	if err != nil {
		return nil, err
	}

	sysPrompt := strings.TrimSpace(agentDef.Config.SystemPrompt)
	if s.promptVersionSvc != nil {
		bucketKey := uuid.NewString()
		if convKey := openAIConversationKeyFromContext(ctx); convKey != "" {
			callerSubject := types.CallerFromContext(ctx).UserID
			if scope, isKey := types.TenantAPIKeyScopeFromContext(ctx); isKey {
				callerSubject = fmt.Sprintf("key:%d", scope.KeyID)
			}
			seed := fmt.Sprintf("s3:%d:%s:%s:%s", tenantID, callerSubject, agentDef.ID, convKey)
			bucketKey = uuid.NewSHA1(uuid.NameSpaceOID, []byte(seed)).String()
		}
		if resolved, _, _, pvErr := s.promptVersionSvc.ResolvePromptForSession(
			ctx, agentDef.TenantID, agentDef.ID, bucketKey,
		); pvErr == nil && strings.TrimSpace(resolved) != "" {
			sysPrompt = strings.TrimSpace(resolved)
		}
	}

	chatMsgs := make([]chat.Message, 0, len(messages)+1)
	if sysPrompt != "" {
		chatMsgs = append(chatMsgs, chat.Message{
			Role:    "system",
			Content: sysPrompt,
		})
	}
	var promptAccum strings.Builder
	for _, m := range messages {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role == "system" || role == "developer" {
			continue
		}
		promptAccum.WriteString(m.Content)
		cm := chat.Message{
			Role:       role,
			Content:    m.Content,
			Name:       m.Name,
			ToolCallID: m.ToolCallID,
		}
		if len(m.ContentParts) > 0 {
			for _, p := range m.ContentParts {
				switch strings.ToLower(strings.TrimSpace(p.Type)) {
				case "text":
					cm.MultiContent = append(cm.MultiContent, chat.MessageContentPart{
						Type: "text",
						Text: p.Text,
					})
				case "image_url":
					if p.ImageURL != nil {
						cm.MultiContent = append(cm.MultiContent, chat.MessageContentPart{
							Type:     "image_url",
							ImageURL: &chat.ImageURL{URL: p.ImageURL.URL, Detail: p.ImageURL.Detail},
						})
					}
				}
			}
		} else if len(m.ImageURLs) > 0 {
			cm.Images = append([]string(nil), m.ImageURLs...)
		}
		if len(m.ToolCalls) > 0 {
			for _, tc := range m.ToolCalls {
				tType := tc.Type
				if tType == "" {
					tType = "function"
				}
				cm.ToolCalls = append(cm.ToolCalls, chat.ToolCall{
					ID:   tc.ID,
					Type: tType,
					Function: chat.FunctionCall{
						Name:      tc.Function.Name,
						Arguments: tc.Function.Arguments,
					},
				})
			}
		}
		chatMsgs = append(chatMsgs, cm)
	}

	apiTools := make([]chat.Tool, 0, len(opts.Tools))
	if opts.ToolChoice != "none" {
		for _, t := range opts.Tools {
			params := t.Function.Parameters
			if len(params) == 0 {
				params = []byte(`{"type":"object","properties":{}}`)
			}
			apiTools = append(apiTools, chat.Tool{
				Type: "function",
				Function: chat.FunctionDef{
					Name:        t.Function.Name,
					Description: t.Function.Description,
					Parameters:  params,
				},
			})
		}
	}
	effToolChoice := opts.ToolChoice
	if len(apiTools) == 0 && effToolChoice == "none" {
		effToolChoice = ""
	}
	modelOpts := &chat.ChatOptions{
		Temperature: agentDef.Config.Temperature,
		Tools:       apiTools,
		ToolChoice:  effToolChoice,
	}

	maskStreamChunks := IsAgentOutputGuardMaskEnabled(ctx, s.systemSettings)

	convertLLMToolCalls := func(src []types.LLMToolCall) []types.OpenAIToolCall {
		if len(src) == 0 {
			return nil
		}
		out := make([]types.OpenAIToolCall, len(src))
		for i, tc := range src {
			idx := i
			tType := tc.Type
			if tType == "" {
				tType = "function"
			}
			out[i] = types.OpenAIToolCall{
				Index: &idx,
				ID:    tc.ID,
				Type:  tType,
				Function: types.OpenAIToolCallFunction{
					Name:      tc.Function.Name,
					Arguments: tc.Function.Arguments,
				},
			}
		}
		return out
	}

	sanitizeToolCallsGuardrail := func(calls []types.OpenAIToolCall) []types.OpenAIToolCall {
		for i := range calls {
			if calls[i].Function.Arguments != "" {
				masked, _ := ApplyAgentOutputGuardrail(ctx, s.systemSettings, s.auditSvc, calls[i].Function.Arguments, "", "")
				calls[i].Function.Arguments = masked
			}
		}
		return calls
	}

	if onDelta != nil {
		streamCh, sErr := chatModel.ChatStream(ctx, chatMsgs, modelOpts)
		if sErr != nil {
			return nil, sErr
		}
		var (
			ansBuilder    strings.Builder
			ansSanitizer  = NewStreamingOutputSanitizer(maskStreamChunks)
			accByIndex    = make(map[int]types.OpenAIToolCall)
			argSanByIndex = make(map[int]*StreamingOutputSanitizer)
			orderedIdx    []int
			lastUsage     *types.TokenUsage
			finishRsn     string
		)
		for evt := range streamCh {
			if evt.Content != "" && evt.ResponseType == types.ResponseTypeAnswer {
				ansBuilder.WriteString(evt.Content)
				if safe := ansSanitizer.Push(evt.Content); safe != "" {
					onDelta(safe)
				}
			}
			if len(evt.ToolCalls) > 0 {
				converted := convertLLMToolCalls(evt.ToolCalls)
				emittedDeltas := make([]types.OpenAIToolCall, 0, len(converted))
				for _, tc := range converted {
					idx := 0
					if tc.Index != nil {
						idx = *tc.Index
					}
					san, hasSan := argSanByIndex[idx]
					if !hasSan {
						san = NewStreamingOutputSanitizer(maskStreamChunks)
						argSanByIndex[idx] = san
					}
					existing, ok := accByIndex[idx]
					var rawArgDelta string
					if !ok {
						orderedIdx = append(orderedIdx, idx)
						rawArgDelta = tc.Function.Arguments
						accByIndex[idx] = tc
					} else {
						if tc.ID != "" {
							existing.ID = tc.ID
						}
						if tc.Function.Name != "" {
							existing.Function.Name = tc.Function.Name
						}
						if tc.Function.Arguments != "" {
							// StreamResponse from assembleStream may carry full assembled arguments or delta; avoid double-prefixing identical full JSON.
							if existing.Function.Arguments != "" && strings.HasPrefix(tc.Function.Arguments, existing.Function.Arguments) {
								rawArgDelta = tc.Function.Arguments[len(existing.Function.Arguments):]
								existing.Function.Arguments = tc.Function.Arguments
							} else {
								rawArgDelta = tc.Function.Arguments
								existing.Function.Arguments += tc.Function.Arguments
							}
						}
						accByIndex[idx] = existing
					}
					safeArgDelta := san.Push(rawArgDelta)
					if !ok || tc.ID != "" || tc.Function.Name != "" || safeArgDelta != "" {
						idxCopy := idx
						deltaCall := types.OpenAIToolCall{
							Index: &idxCopy,
							ID:    tc.ID,
							Type:  tc.Type,
							Function: types.OpenAIToolCallFunction{
								Name:      tc.Function.Name,
								Arguments: safeArgDelta,
							},
						}
						emittedDeltas = append(emittedDeltas, deltaCall)
					}
				}
				if opts.OnToolCallsDelta != nil && len(emittedDeltas) > 0 {
					opts.OnToolCallsDelta(emittedDeltas)
				}
			}
			if evt.Usage != nil {
				cp := *evt.Usage
				lastUsage = &cp
			}
			if evt.FinishReason != "" {
				finishRsn = evt.FinishReason
			}
		}
		if tail := ansSanitizer.Flush(); tail != "" {
			onDelta(tail)
		}
		if opts.OnToolCallsDelta != nil {
			var flushedCalls []types.OpenAIToolCall
			for _, idx := range orderedIdx {
				if san := argSanByIndex[idx]; san != nil {
					if tail := san.Flush(); tail != "" {
						idxCopy := idx
						tType := accByIndex[idx].Type
						if tType == "" {
							tType = "function"
						}
						flushedCalls = append(flushedCalls, types.OpenAIToolCall{
							Index: &idxCopy,
							Type:  tType,
							Function: types.OpenAIToolCallFunction{
								Arguments: tail,
							},
						})
					}
				}
			}
			if len(flushedCalls) > 0 {
				opts.OnToolCallsDelta(flushedCalls)
			}
		}
		finalCalls := make([]types.OpenAIToolCall, 0, len(orderedIdx))
		for _, idx := range orderedIdx {
			finalCalls = append(finalCalls, accByIndex[idx])
		}
		finalCalls = sanitizeToolCallsGuardrail(finalCalls)
		finalText, _ := ApplyAgentOutputGuardrail(ctx, s.systemSettings, s.auditSvc, strings.TrimSpace(ansBuilder.String()), "", "")
		inTok, outTok, isEst := 0, 0, false
		if lastUsage != nil {
			inTok, outTok = lastUsage.PromptTokens, lastUsage.CompletionTokens
		} else {
			inTok = estimateApproxTokens(promptAccum.String())
			outTok = estimateApproxTokens(finalText) + len(finalCalls)*12
			isEst = true
		}
		if len(finalCalls) > 0 {
			finishRsn = "tool_calls"
		} else if finishRsn == "" {
			finishRsn = "stop"
		}
		return &types.OpenAIChatResult{
			Content:      finalText,
			ToolCalls:    finalCalls,
			FinishReason: finishRsn,
			InputTokens:  inTok,
			OutputTokens: outTok,
			TotalTokens:  inTok + outTok,
			IsEstimated:  isEst,
			AgentName:    agentDef.Name,
		}, nil
	}

	resp, cErr := chatModel.Chat(ctx, chatMsgs, modelOpts)
	if cErr != nil {
		return nil, cErr
	}
	finalText, _ := ApplyAgentOutputGuardrail(ctx, s.systemSettings, s.auditSvc, strings.TrimSpace(resp.Content), "", "")
	outCalls := sanitizeToolCallsGuardrail(convertLLMToolCalls(resp.ToolCalls))
	finishRsn := resp.FinishReason
	if len(outCalls) > 0 {
		finishRsn = "tool_calls"
	} else if finishRsn == "" {
		finishRsn = "stop"
	}
	inTok, outTok := resp.Usage.PromptTokens, resp.Usage.CompletionTokens
	isEst := false
	if inTok == 0 && outTok == 0 {
		inTok = estimateApproxTokens(promptAccum.String())
		outTok = estimateApproxTokens(finalText) + len(outCalls)*12
		isEst = true
	}
	return &types.OpenAIChatResult{
		Content:      finalText,
		ToolCalls:    outCalls,
		FinishReason: finishRsn,
		InputTokens:  inTok,
		OutputTokens: outTok,
		TotalTokens:  inTok + outTok,
		IsEstimated:  isEst,
		AgentName:    agentDef.Name,
	}, nil
}
