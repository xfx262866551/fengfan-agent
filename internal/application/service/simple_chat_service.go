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
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// ErrOpenAIAgentNotFound indicates the requested model/agent does not exist in the tenant.
var ErrOpenAIAgentNotFound = errors.New("agent not found")

// SimpleChatService bridges S3 OpenAI-compatible /v1/chat/completions requests
// into the real AgentQA / KnowledgeQA execution pipeline with full streaming support.
type SimpleChatService struct {
	sessionSvc interfaces.SessionService
	messageSvc interfaces.MessageService
	agentSvc   interfaces.CustomAgentService
	tenantSvc  interfaces.TenantService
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

// ExecuteChat resolves the tenant-scoped agent, creates an API session, executes the
// real AgentQA or KnowledgeQA pipeline over an EventBus, streams incremental answer
// deltas via onDelta (when non-nil), and returns the final content and token usage.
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

	// Extract optional caller system instruction to prepend to user query if supplied.
	var extraSystem []string
	for i := 0; i < lastUserIdx; i++ {
		if strings.EqualFold(strings.TrimSpace(messages[i].Role), "system") {
			if txt := strings.TrimSpace(messages[i].Content); txt != "" {
				extraSystem = append(extraSystem, txt)
			}
		}
	}
	effectiveQuery := userQuery
	if len(extraSystem) > 0 {
		effectiveQuery = fmt.Sprintf("[Caller Context]\n%s\n\n%s", strings.Join(extraSystem, "\n"), userQuery)
	}

	// Create an ephemeral API session stamped with the caller principal.
	session := &types.Session{
		ID:       uuid.NewString(),
		TenantID: tenantID,
		Title:    fmt.Sprintf("API: %s", agentDef.Name),
	}
	types.StampSessionOwnerSource(ctx, session)
	createdSession, err := s.sessionSvc.CreateSession(ctx, session)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	// Persist multi-turn history messages (if caller passed prior turns) before this turn.
	if s.messageSvc != nil {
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

	bus := event.NewEventBus()
	var (
		mu            sync.Mutex
		answerBuilder strings.Builder
		deltaEmitted  bool
		usage         *types.TokenUsage
		pipelineErr   error
	)

	bus.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(event.AgentFinalAnswerData)
		if !ok {
			return nil
		}
		mu.Lock()
		if data.Content != "" {
			if data.Replace {
				answerBuilder.Reset()
			}
			answerBuilder.WriteString(data.Content)
			deltaEmitted = true
		}
		if u, okU := data.Usage.(*types.TokenUsage); okU && u != nil {
			cp := *u
			usage = &cp
		}
		mu.Unlock()
		if onDelta != nil && data.Content != "" {
			onDelta(data.Content)
		}
		return nil
	})

	bus.On(event.EventAgentComplete, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(event.AgentCompleteData)
		if !ok {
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
		if onDelta != nil && lateDelta != "" {
			onDelta(lateDelta)
		}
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
		runErr = s.sessionSvc.KnowledgeQA(ctx, qaReq, bus)
	}

	mu.Lock()
	finalText := strings.TrimSpace(answerBuilder.String())
	if runErr == nil {
		runErr = pipelineErr
	}
	capturedUsage := usage
	mu.Unlock()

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

	if runErr != nil {
		return nil, runErr
	}

	inTok, outTok, totalTok := 0, 0, 0
	if capturedUsage != nil {
		inTok = capturedUsage.PromptTokens
		outTok = capturedUsage.CompletionTokens
		totalTok = capturedUsage.TotalTokens
		if totalTok == 0 {
			totalTok = inTok + outTok
		}
	}
	// If upstream model did not report usage, record conservative rune-based estimates.
	if totalTok == 0 {
		inTok = estimateApproxTokens(effectiveQuery)
		outTok = estimateApproxTokens(finalText)
		totalTok = inTok + outTok
	}

	return &types.OpenAIChatResult{
		Content:      finalText,
		InputTokens:  inTok,
		OutputTokens: outTok,
		TotalTokens:  totalTok,
		AgentName:    agentDef.Name,
	}, nil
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
	// Enforce Task 171 private agent visibility for non-admin JWT callers.
	if ag.Visibility == types.AgentVisibilityPrivate {
		if _, isAPIKey := types.TenantAPIKeyScopeFromContext(ctx); !isAPIKey {
			caller := types.CallerFromContext(ctx)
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
