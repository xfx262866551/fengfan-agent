package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/agent"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// ErrOpenAIAgentNotFound indicates the requested model/agent does not exist in the tenant.
var ErrOpenAIAgentNotFound = errors.New("agent not found")

type openAIConversationKeyCtx struct{}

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
	sessionSvc     interfaces.SessionService
	messageSvc     interfaces.MessageService
	agentSvc       interfaces.CustomAgentService
	tenantSvc      interfaces.TenantService
	systemSettings interfaces.SystemSettingService
	auditSvc       interfaces.AuditLogService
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

	// Split prior conversation history and final user message.
	lastUserIdx := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.EqualFold(strings.TrimSpace(messages[i].Role), "user") &&
			strings.TrimSpace(messages[i].Content) != "" {
			lastUserIdx = i
			break
		}
	}
	if lastUserIdx < 0 {
		return nil, errors.New("no user message found")
	}
	userQuery := strings.TrimSpace(messages[lastUserIdx].Content)

	// P0-6: External API callers must NOT override or inject system instructions;
	// caller-supplied "system" role messages are intentionally dropped, and all user turns
	// pass through Phase 1c prompt-injection filtering before session creation or LLM execution.
	effectiveQuery := userQuery
	for i := 0; i <= lastUserIdx; i++ {
		if strings.EqualFold(strings.TrimSpace(messages[i].Role), "user") {
			if txt := strings.TrimSpace(messages[i].Content); txt != "" {
				if gErr := CheckAgentInputGuardrail(ctx, s.systemSettings, s.auditSvc, txt, "s3_openai_api", ""); gErr != nil {
					return nil, gErr
				}
			}
		}
	}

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

	maskStreamChunks := readGuardrailBool(ctx, s.systemSettings, "enterprise.agent_output_guard", "ENTERPRISE_AGENT_OUTPUT_GUARD", false) &&
		readGuardrailString(ctx, s.systemSettings, "enterprise.agent_output_guard_mode", "ENTERPRISE_AGENT_OUTPUT_GUARD_MODE", "record") == "mask"

	emitChunk := func(chunk string) {
		if onDelta == nil || chunk == "" {
			return
		}
		if maskStreamChunks {
			chunk = agent.MaskSensitiveOutput(chunk)
		}
		onDelta(chunk)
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
