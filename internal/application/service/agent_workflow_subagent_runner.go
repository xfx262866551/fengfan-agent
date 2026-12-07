package service

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type sessionWorkflowSubAgentRunner struct {
	sessions interfaces.SessionService
}

// NewSessionWorkflowSubAgentRunner builds a WorkflowSubAgentRunner backed by SessionService.AgentQA
// so workflow `sub_agent` nodes execute with full tools, MCP services, skills, and web search in unattended mode (PROD-P1-04).
func NewSessionWorkflowSubAgentRunner(sessions interfaces.SessionService) WorkflowSubAgentRunner {
	if sessions == nil {
		return nil
	}
	return &sessionWorkflowSubAgentRunner{sessions: sessions}
}

func (r *sessionWorkflowSubAgentRunner) RunWorkflowSubAgent(
	ctx context.Context,
	tenantID uint64,
	actorID string,
	agentDef *types.CustomAgent,
	prompt string,
) (string, []map[string]any, error) {
	if r == nil || r.sessions == nil || agentDef == nil {
		return "", nil, errors.New("sub-agent runner is not configured")
	}
	agentCopy := *agentDef
	agentCopy.EnsureDefaults()

	ephemeralSession := &types.Session{
		ID:       "wfsub-" + uuid.NewString(),
		TenantID: tenantID,
		UserID:   actorID,
		Title:    agentCopy.Name,
	}

	runCtx := types.WithMCPOAuthNonInteractive(ctx)
	runCtx = types.EnsureUsageScene(runCtx, types.SceneWorkflow)
	if !types.IsBuiltinAgentID(agentCopy.ID) && agentCopy.TenantID != 0 && agentCopy.TenantID != tenantID {
		runCtx = access.WithSharedAgent(runCtx, &agentCopy)
	}

	bus := event.NewEventBus()
	var (
		mu        sync.Mutex
		answerBuf strings.Builder
		finalText string
		refs      []map[string]any
		streamErr error
		doneCh    = make(chan struct{})
		doneOnce  sync.Once
	)
	markDone := func() {
		doneOnce.Do(func() {
			close(doneCh)
		})
	}
	bus.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
		if d, ok := evt.Data.(event.AgentFinalAnswerData); ok {
			mu.Lock()
			if d.Replace {
				answerBuf.Reset()
			}
			answerBuf.WriteString(d.Content)
			mu.Unlock()
			if d.Done {
				markDone()
			}
		}
		return nil
	})
	bus.On(event.EventAgentComplete, func(_ context.Context, evt event.Event) error {
		if d, ok := evt.Data.(event.AgentCompleteData); ok && strings.TrimSpace(d.FinalAnswer) != "" {
			mu.Lock()
			finalText = d.FinalAnswer
			mu.Unlock()
		}
		markDone()
		return nil
	})
	bus.On(event.EventAgentReferences, func(_ context.Context, evt event.Event) error {
		if d, ok := evt.Data.(event.AgentReferencesData); ok {
			mu.Lock()
			switch typed := d.References.(type) {
			case types.References:
				for _, ref := range typed {
					if ref == nil {
						continue
					}
					refs = append(refs, map[string]any{
						"kb_id": ref.KnowledgeBaseID,
						"title": ref.KnowledgeTitle,
						"score": ref.Score,
					})
				}
			case []*types.SearchResult:
				for _, ref := range typed {
					if ref == nil {
						continue
					}
					refs = append(refs, map[string]any{
						"kb_id": ref.KnowledgeBaseID,
						"title": ref.KnowledgeTitle,
						"score": ref.Score,
					})
				}
			}
			mu.Unlock()
		}
		return nil
	})
	bus.On(event.EventError, func(_ context.Context, evt event.Event) error {
		if d, ok := evt.Data.(event.ErrorData); ok && strings.TrimSpace(d.Error) != "" {
			mu.Lock()
			streamErr = errors.New(d.Error)
			mu.Unlock()
		}
		markDone()
		return nil
	})
	bus.On(event.EventStop, func(_ context.Context, _ event.Event) error {
		markDone()
		return nil
	})

	req := &types.QARequest{
		Session:            ephemeralSession,
		Query:              prompt,
		AssistantMessageID: "wfsub-msg-" + uuid.NewString(),
		UserMessageID:      "wfsub-user-" + uuid.NewString(),
		CustomAgent:        &agentCopy,
		SummaryModelID:     agentCopy.Config.ModelID,
		WebSearchEnabled:   agentCopy.Config.WebSearchEnabled,
		Mode:               types.RunModeUnattended,
	}

	var execErr error
	if agentCopy.IsAgentMode() {
		execErr = r.sessions.AgentQA(runCtx, req, bus)
	} else {
		// KnowledgeQA launches CHAT_COMPLETION_STREAM asynchronously and returns nil immediately;
		// wait for terminal Done=true / EventAgentComplete / EventError before releasing runCtx.
		execErr = r.sessions.KnowledgeQA(runCtx, req, bus)
		if execErr == nil {
			select {
			case <-doneCh:
			case <-runCtx.Done():
				mu.Lock()
				if streamErr == nil {
					streamErr = runCtx.Err()
				}
				mu.Unlock()
			}
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if execErr == nil {
		execErr = streamErr
	}
	if execErr != nil {
		return "", nil, execErr
	}
	out := strings.TrimSpace(finalText)
	if out == "" {
		out = strings.TrimSpace(answerBuf.String())
	}
	return out, refs, nil
}
