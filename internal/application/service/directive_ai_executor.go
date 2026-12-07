package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 任务194/A105：AI 指令的真实执行器。
//
// 严格以发起人本人身份与权限触发：
//   - ai_agent      → 创建归属发起人的真实 Session，写入用户/助手消息，异步跑 SessionService.AgentQA，
//                     结束后持久化回答并回调 CompleteAIDirective（completed / failed）；
//   - ai_automation → 调用 AutomationService.TriggerSharedSeatRun 排队一次真实自动化运行，
//                     异步观察运行终态并回写 execution_session_id 与 CompleteAIDirective。
//
// 隐私红线：回调 note 只写白名单短标签，绝不写入 prompt、回答正文或文件路径。

const aiDirectiveExecTimeout = 5 * time.Minute

// DirectiveSessionLauncher 是 AI 指令触发 Agent 会话所需的窄接口（由 SessionService 实现）。
type DirectiveSessionLauncher interface {
	CreateSession(ctx context.Context, session *types.Session) (*types.Session, error)
	AgentQA(ctx context.Context, req *types.QARequest, eventBus *event.EventBus) error
}

// DirectiveMessageStore 是 AI 指令持久化用户与助手消息所需的窄接口（由 MessageService 实现）。
type DirectiveMessageStore interface {
	CreateMessage(ctx context.Context, message *types.Message) (*types.Message, error)
	UpdateMessage(ctx context.Context, message *types.Message) error
}

// DirectiveAutomationRunner 是 AI 指令触发部门共享自动化单次运行所需的窄接口（由 AutomationService 实现）。
type DirectiveAutomationRunner interface {
	TriggerSharedSeatRun(ctx context.Context, automationID string, expectedTenantID uint64) (*types.AutomationRun, error)
	GetSharedSeatRun(ctx context.Context, runID string) (*types.AutomationRun, error)
}

// RealDirectiveAIExecutor 实现 DirectiveAIExecutor，真实对接会话与自动化子系统。
type RealDirectiveAIExecutor struct {
	db          *gorm.DB
	sessions    DirectiveSessionLauncher
	messages    DirectiveMessageStore
	automations DirectiveAutomationRunner
	now         func() time.Time
}

// NewRealDirectiveAIExecutorForContainer 为 DI 容器构造强类型 AI 指令执行器（0 匿名断言）。
func NewRealDirectiveAIExecutorForContainer(
	db *gorm.DB,
	sessions interfaces.SessionService,
	messages interfaces.MessageService,
	automations *AutomationService,
) *RealDirectiveAIExecutor {
	return &RealDirectiveAIExecutor{
		db:          db,
		sessions:    sessions,
		messages:    messages,
		automations: automations,
		now:         time.Now,
	}
}

// ExecuteAIDirective 以发起人本人身份触发真实 AI 执行。
func (e *RealDirectiveAIExecutor) ExecuteAIDirective(
	ctx context.Context,
	directive *types.SupervisorDirective,
	callerUserID string,
	onComplete DirectiveAICompleteFunc,
) (string, error) {
	if e == nil || directive == nil {
		return "", werrors.NewServiceUnavailableError("AI directive executor is not configured")
	}
	switch directive.TargetKind {
	case types.DirectiveTargetAIAgent:
		return e.executeAgent(ctx, directive, callerUserID, onComplete)
	case types.DirectiveTargetAIAutomation:
		return e.executeAutomation(ctx, directive, callerUserID, onComplete)
	default:
		return "", types.ErrDirectiveInvalid
	}
}

func (e *RealDirectiveAIExecutor) executeAgent(
	ctx context.Context,
	directive *types.SupervisorDirective,
	callerUserID string,
	onComplete DirectiveAICompleteFunc,
) (string, error) {
	if e.db == nil || e.sessions == nil || e.messages == nil {
		return "", werrors.NewServiceUnavailableError("agent session subsystem is not configured")
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" || caller.UserID != callerUserID || caller.TenantID == 0 {
		return "", werrors.NewUnauthorizedError("missing sender caller identity")
	}

	var agent types.CustomAgent
	if err := e.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ? AND visibility = ? AND is_builtin = ? AND office_seat_enabled = ? AND deleted_at IS NULL",
			directive.TargetEntityID, directive.TargetDeptTenantID, types.AgentVisibilityDepartment, false, true).
		First(&agent).Error; err != nil {
		return "", werrors.NewForbiddenError("target AI agent is no longer eligible")
	}

	now := e.now()
	session := &types.Session{
		ID:       uuid.NewString(),
		TenantID: caller.TenantID,
		UserID:   caller.UserID,
		Kind:     types.SessionKindAssistant,
		Title:    clipRunes(directive.Title, 200),
		LastRequestState: &types.SessionLastRequestState{
			AgentID:      agent.ID,
			AgentEnabled: true,
			ModelID:      agent.Config.ModelID,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	createdSession, err := e.sessions.CreateSession(ctx, session)
	if err != nil {
		return "", fmt.Errorf("create directive execution session: %w", err)
	}

	query := strings.TrimSpace(directive.Title)
	if body := strings.TrimSpace(directive.Content); body != "" {
		query = query + "\n\n" + body
	}
	requestID := uuid.NewString()
	userMsg, err := e.messages.CreateMessage(ctx, &types.Message{
		SessionID:   createdSession.ID,
		RequestID:   requestID,
		Role:        "user",
		Content:     query,
		IsCompleted: true,
		CreatedAt:   now,
		Channel:     types.ChannelWeb,
	})
	if err != nil {
		return "", fmt.Errorf("create directive user message: %w", err)
	}
	answer, err := e.messages.CreateMessage(ctx, &types.Message{
		SessionID:     createdSession.ID,
		RequestID:     requestID,
		Role:          "assistant",
		IsCompleted:   false,
		CreatedAt:     now,
		Channel:       types.ChannelWeb,
		AgentID:       agent.ID,
		AgentTenantID: agent.TenantID,
	})
	if err != nil {
		return "", fmt.Errorf("create directive assistant message: %w", err)
	}

	// 保留发起人本人的上下文身份（绝不提权），脱离 HTTP 请求取消信号在后台推进。
	bgBase := context.WithoutCancel(ctx)
	agentCopy := agent
	directiveID := directive.ID
	go func() {
		runCtx, cancel := context.WithTimeout(bgBase, aiDirectiveExecTimeout)
		defer cancel()

		bus := event.NewEventBus()
		var mu sync.Mutex
		var runErr error
		bus.On(event.EventAgentComplete, func(_ context.Context, evt event.Event) error {
			data, ok := evt.Data.(event.AgentCompleteData)
			if !ok {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			answer.Content = data.FinalAnswer
			answer.AgentDurationMs = data.TotalDurationMs
			if steps, ok := data.AgentSteps.([]types.AgentStep); ok {
				answer.AgentSteps = tools.SanitizeAgentStepsForStorage(steps)
			}
			if u, ok := data.Usage.(*types.TokenUsage); ok {
				answer.Usage = u
			}
			return nil
		})
		bus.On(event.EventError, func(_ context.Context, evt event.Event) error {
			if data, ok := evt.Data.(event.ErrorData); ok {
				mu.Lock()
				runErr = fmt.Errorf("%s", data.Error)
				mu.Unlock()
			}
			return nil
		})

		qaErr := func() (err error) {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("agent panicked: %v", p)
				}
			}()
			unattendedCtx := types.WithMCPOAuthNonInteractive(runCtx)
			return e.sessions.AgentQA(unattendedCtx, &types.QARequest{
				Session:            createdSession,
				Query:              query,
				AssistantMessageID: answer.ID,
				UserMessageID:      userMsg.ID,
				CustomAgent:        &agentCopy,
				SummaryModelID:     agentCopy.Config.ModelID,
				WebSearchEnabled:   agentCopy.Config.WebSearchEnabled,
				Mode:               types.RunModeUnattended,
			}, bus)
		}()

		mu.Lock()
		if qaErr == nil {
			qaErr = runErr
		}
		answer.IsCompleted = true
		answer.UpdatedAt = e.now()
		if qaErr != nil && strings.TrimSpace(answer.Content) == "" {
			answer.Content = "AI 指令执行失败，请稍后重试。"
		}
		mu.Unlock()

		persistCtx, persistCancel := context.WithTimeout(context.WithoutCancel(runCtx), 10*time.Second)
		defer persistCancel()
		if updateErr := e.messages.UpdateMessage(persistCtx, answer); updateErr != nil {
			logger.Warnf(persistCtx, "update AI directive answer failed directive=%s: %v", directiveID, updateErr)
		}

		if onComplete != nil {
			if qaErr != nil {
				logger.Warnf(persistCtx, "AI directive agent execution failed directive=%s: %v", directiveID, qaErr)
				onComplete(persistCtx, directiveID, types.DirectiveStatusFailed, "", "agent_execution_failed")
			} else {
				onComplete(persistCtx, directiveID, types.DirectiveStatusCompleted, createdSession.ID, "agent_execution_completed")
			}
		}
	}()

	return createdSession.ID, nil
}

func (e *RealDirectiveAIExecutor) executeAutomation(
	ctx context.Context,
	directive *types.SupervisorDirective,
	callerUserID string,
	onComplete DirectiveAICompleteFunc,
) (string, error) {
	// 优先走发起人本人归属的独立助手会话执行（R5.2 / R5.3：严禁切换为自动化属主身份提权，
	// 确保指令标题与正文真实传入、会话与产出仅归属发起人本人可见）。
	if e.db != nil && e.sessions != nil && e.messages != nil {
		caller := types.CallerFromContext(ctx)
		if caller.UserID == "" || caller.UserID != callerUserID || caller.TenantID == 0 {
			return "", werrors.NewUnauthorizedError("missing sender caller identity")
		}
		var auto types.Automation
		if err := e.db.WithContext(ctx).
			Where("id = ? AND tenant_id = ? AND enabled = ? AND office_seat_enabled = ? AND deleted_at IS NULL",
				directive.TargetEntityID, directive.TargetDeptTenantID, true, true).
			First(&auto).Error; err != nil {
			return "", werrors.NewForbiddenError("target AI automation is no longer eligible")
		}

		now := e.now()
		session := &types.Session{
			ID:       uuid.NewString(),
			TenantID: caller.TenantID,
			UserID:   caller.UserID,
			Kind:     types.SessionKindAssistant,
			Title:    clipRunes(directive.Title, 200),
			LastRequestState: &types.SessionLastRequestState{
				AgentID:      types.BuiltinSmartReasoningID,
				AgentEnabled: true,
				ModelID:      auto.ModelID,
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		createdSession, err := e.sessions.CreateSession(ctx, session)
		if err != nil {
			return "", fmt.Errorf("create automation directive session: %w", err)
		}

		var qParts []string
		if baseInst := strings.TrimSpace(auto.Instruction); baseInst != "" {
			qParts = append(qParts, fmt.Sprintf("【部门自动化基线：%s】\n%s", auto.Name, baseInst))
		}
		directiveText := strings.TrimSpace(directive.Title)
		if body := strings.TrimSpace(directive.Content); body != "" {
			directiveText = directiveText + "\n\n" + body
		}
		qParts = append(qParts, "【本次指令】\n"+directiveText)
		query := strings.Join(qParts, "\n\n")

		requestID := uuid.NewString()
		userMsg, err := e.messages.CreateMessage(ctx, &types.Message{
			SessionID:   createdSession.ID,
			RequestID:   requestID,
			Role:        "user",
			Content:     query,
			IsCompleted: true,
			CreatedAt:   now,
			Channel:     types.ChannelWeb,
		})
		if err != nil {
			return "", fmt.Errorf("create automation directive user message: %w", err)
		}
		answer, err := e.messages.CreateMessage(ctx, &types.Message{
			SessionID:     createdSession.ID,
			RequestID:     requestID,
			Role:          "assistant",
			IsCompleted:   false,
			CreatedAt:     now,
			Channel:       types.ChannelWeb,
			AgentID:       types.BuiltinSmartReasoningID,
			AgentTenantID: auto.TenantID,
		})
		if err != nil {
			return "", fmt.Errorf("create automation directive assistant message: %w", err)
		}

		bgBase := context.WithoutCancel(ctx)
		directiveID := directive.ID
		modelID := auto.ModelID
		autoAgent := types.GetBuiltinAgent(types.BuiltinSmartReasoningID, caller.TenantID)
		if autoAgent == nil {
			autoAgent = &types.CustomAgent{
				ID:        types.BuiltinSmartReasoningID,
				TenantID:  caller.TenantID,
				IsBuiltin: true,
				Config: types.CustomAgentConfig{
					AgentMode: types.AgentModeSmartReasoning,
				},
			}
		} else {
			cp := *autoAgent
			autoAgent = &cp
		}
		autoAgent.EnsureDefaults()
		if modelID != "" {
			autoAgent.Config.ModelID = modelID
		}
		go func() {
			runCtx, cancel := context.WithTimeout(bgBase, aiDirectiveExecTimeout)
			defer cancel()

			bus := event.NewEventBus()
			var mu sync.Mutex
			var runErr error
			bus.On(event.EventAgentComplete, func(_ context.Context, evt event.Event) error {
				data, ok := evt.Data.(event.AgentCompleteData)
				if !ok {
					return nil
				}
				mu.Lock()
				defer mu.Unlock()
				answer.Content = data.FinalAnswer
				answer.AgentDurationMs = data.TotalDurationMs
				if steps, ok := data.AgentSteps.([]types.AgentStep); ok {
					answer.AgentSteps = tools.SanitizeAgentStepsForStorage(steps)
				}
				if u, ok := data.Usage.(*types.TokenUsage); ok {
					answer.Usage = u
				}
				return nil
			})
			bus.On(event.EventError, func(_ context.Context, evt event.Event) error {
				if data, ok := evt.Data.(event.ErrorData); ok {
					mu.Lock()
					runErr = fmt.Errorf("%s", data.Error)
					mu.Unlock()
				}
				return nil
			})

			qaErr := func() (err error) {
				defer func() {
					if p := recover(); p != nil {
						err = fmt.Errorf("automation directive panicked: %v", p)
					}
				}()
				unattendedCtx := types.WithMCPOAuthNonInteractive(runCtx)
				return e.sessions.AgentQA(unattendedCtx, &types.QARequest{
					Session:            createdSession,
					Query:              query,
					AssistantMessageID: answer.ID,
					UserMessageID:      userMsg.ID,
					CustomAgent:        autoAgent,
					SummaryModelID:     modelID,
					WebSearchEnabled:   autoAgent.Config.WebSearchEnabled,
					Mode:               types.RunModeUnattended,
				}, bus)
			}()

			mu.Lock()
			if qaErr == nil {
				qaErr = runErr
			}
			answer.IsCompleted = true
			answer.UpdatedAt = e.now()
			if qaErr != nil && strings.TrimSpace(answer.Content) == "" {
				answer.Content = "AI 指令执行失败，请稍后重试。"
			}
			mu.Unlock()

			persistCtx, persistCancel := context.WithTimeout(context.WithoutCancel(runCtx), 10*time.Second)
			defer persistCancel()
			if updateErr := e.messages.UpdateMessage(persistCtx, answer); updateErr != nil {
				logger.Warnf(persistCtx, "update AI automation directive answer failed directive=%s: %v", directiveID, updateErr)
			}
			if onComplete != nil {
				if qaErr != nil {
					onComplete(persistCtx, directiveID, types.DirectiveStatusFailed, "", "automation_execution_failed")
				} else {
					onComplete(persistCtx, directiveID, types.DirectiveStatusCompleted, createdSession.ID, "automation_execution_completed")
				}
			}
		}()

		return createdSession.ID, nil
	}

	if e.automations == nil {
		return "", werrors.NewServiceUnavailableError("automation subsystem is not configured")
	}
	run, err := e.automations.TriggerSharedSeatRun(ctx, directive.TargetEntityID, directive.TargetDeptTenantID)
	if err != nil {
		return "", err
	}
	if onComplete != nil {
		bgBase := context.WithoutCancel(ctx)
		directiveID := directive.ID
		runID := run.ID
		go func() {
			watchCtx, cancel := context.WithTimeout(bgBase, aiDirectiveExecTimeout)
			defer cancel()
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-watchCtx.Done():
					onComplete(context.WithoutCancel(watchCtx), directiveID, types.DirectiveStatusFailed, "", "automation_execution_timeout")
					return
				case <-ticker.C:
					cur, getErr := e.automations.GetSharedSeatRun(watchCtx, runID)
					if getErr != nil || cur == nil {
						continue
					}
					switch cur.Status {
					case types.AutomationRunSucceeded:
						onComplete(context.WithoutCancel(watchCtx), directiveID, types.DirectiveStatusCompleted, cur.SessionID, "automation_execution_completed")
						return
					case types.AutomationRunFailed, types.AutomationRunCancelled,
						types.AutomationRunSkipped, types.AutomationRunNeedsAttention:
						onComplete(context.WithoutCancel(watchCtx), directiveID, types.DirectiveStatusFailed, cur.SessionID, "automation_execution_failed")
						return
					}
				}
			}
		}()
	}
	return run.SessionID, nil
}
