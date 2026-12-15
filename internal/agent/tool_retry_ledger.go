package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/Tencent/WeKnora/internal/logger"
)

// A turn allows one correction after a failure, even if arguments change.
// Reserve also bounds concurrent duplicates before either result is known.
const maxToolExecutionsPerSignature = 2

type toolFailureClass int

const (
	// failureRetryable 参数类/业务类错误：模型读错误信息后改参数可能成功。
	failureRetryable toolFailureClass = iota
	// failurePermission 权限类（403）：改参数也过不了，不重试。
	failurePermission
	// failureToolMissing 工具不存在：换个参数也调不到，不重试。
	failureToolMissing
)

type toolSignatureState struct {
	executions int
	blocked    string
}

// ToolRetryLedger serializes completion order across parallel tool calls.
type ToolRetryLedger struct {
	mu         sync.Mutex
	states     map[string]*toolSignatureState
	firstKey   string
	firstError string
	terminal   string
}

func (l *ToolRetryLedger) terminalError() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.terminal
}

func newToolRetryLedger() *ToolRetryLedger {
	return &ToolRetryLedger{states: make(map[string]*toolSignatureState)}
}

// toolRetrySignature keys one call point: tool name + a hash of the resolved
// arguments. Marshalled maps are deterministic (sorted keys), so two rounds
// emitting the same call produce the same signature, and a corrected payload
// produces a different one.
func toolRetrySignature(toolName string, args any) string {
	raw, err := json.Marshal(args)
	if err != nil {
		raw = []byte(fmt.Sprintf("%v", args))
	}
	sum := sha256.Sum256(raw)
	return toolName + "\x00" + hex.EncodeToString(sum[:8])
}

// classifyToolFailure buckets a failure message into the retry classes of
// spec §2.3. Only the error text is available at this layer; tools that can
// classify more precisely should put a marker into the message.
func classifyToolFailure(errText string) toolFailureClass {
	lower := strings.ToLower(errText)
	switch {
	case strings.Contains(lower, "tool not found"),
		strings.Contains(lower, "unknown tool"),
		strings.Contains(lower, "not registered"):
		return failureToolMissing
	case strings.Contains(lower, "403"),
		strings.Contains(lower, "forbidden"),
		strings.Contains(lower, "unauthorized"),
		strings.Contains(lower, "permission"),
		strings.Contains(lower, "权限不足"),
		strings.Contains(lower, "无权"):
		return failurePermission
	default:
		return failureRetryable
	}
}

// Reserve keeps in-flight duplicates and non-retryable failures scoped to
// their arguments. The correction budget spans signatures within the turn.
func (l *ToolRetryLedger) Reserve(toolName string, args any) (attempt int, refusal string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.terminal != "" {
		return maxToolExecutionsPerSignature + 1, l.terminal
	}
	key := toolRetrySignature(toolName, args)
	state := l.states[key]
	if state == nil {
		state = &toolSignatureState{}
		l.states[key] = state
	}
	if state.blocked != "" {
		return state.executions + 1, state.blocked
	}
	if state.executions >= maxToolExecutionsPerSignature {
		return state.executions + 1, fmt.Sprintf("工具 %s 的相同调用已达上限，请等待执行结果。", toolName)
	}
	state.executions++
	return state.executions, ""
}

// Complete releases successful reservations and clears the preceding failure,
// without releasing unrelated in-flight calls or permanent denials.
func (l *ToolRetryLedger) Complete(toolName string, args any, errText string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.terminal != "" {
		return ""
	}
	key := toolRetrySignature(toolName, args)
	state := l.states[key]
	if state == nil {
		state = &toolSignatureState{executions: 1}
		l.states[key] = state
	}
	if errText == "" {
		state.executions--
		if prev := l.states[l.firstKey]; prev != nil {
			prev.executions--
			if prev.executions == 0 {
				delete(l.states, l.firstKey)
			}
		}
		if state.executions == 0 {
			delete(l.states, key)
		}
		l.firstKey, l.firstError = "", ""
		return ""
	}
	var guidance string
	switch classifyToolFailure(errText) {
	case failurePermission:
		guidance = "\n该错误属于权限类，重试不会成功，请调整权限或把失败如实告知用户。"
	case failureToolMissing:
		guidance = "\n工具不存在或不可用，请换用其他工具。"
	}
	if guidance != "" {
		state.blocked = fmt.Sprintf("工具 %s 执行失败：%s%s", toolName, errText, guidance)
		return guidance
	}
	if l.firstError == "" {
		l.firstKey, l.firstError = key, toolName+"："+errText
		return ""
	}
	guidance = fmt.Sprintf("\n第一次：%s\n修正后：%s：%s\n已尝试修正一次仍失败，本轮已停止，请检查参数或数据源配置。",
		l.firstError, toolName, errText)
	l.terminal = "工具调用失败" + guidance
	return guidance
}

// Executions reports how many slots were consumed for the signature. It exists
// for assertions and diagnostics (acceptance ③), not for gating.
func (l *ToolRetryLedger) Executions(toolName string, args any) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if state := l.states[toolRetrySignature(toolName, args)]; state != nil {
		return state.executions
	}
	return 0
}

// gateOneExecution reserves one execution slot and, when the budget is spent,
// returns the refusal the model should see instead of a live run. Refusals are
// written to the retry audit trail so every attempt is recorded, including the
// ones that never reached a tool.
func (e *AgentEngine) gateOneExecution(
	ctx context.Context, toolName string, args any,
) (attempt int, refusal string) {
	attempt, refusal = e.toolRetryLedger.Reserve(toolName, args)
	if refusal == "" {
		return attempt, ""
	}
	logger.Warnf(ctx, "[Agent][ToolRetry] Refusing execution %d of %q (cap=%d): %s",
		attempt, toolName, maxToolExecutionsPerSignature, refusal)
	if e.toolRegistry != nil {
		e.toolRegistry.AuditToolRetry(ctx, toolName, attempt, true, false, refusal)
	}
	return attempt, refusal
}

// completeOneExecution records the outcome, mirrors it into the retry audit
// trail (acceptance ⑥: attempt number, error text, final result) and returns
// the guidance to append to the tool result the model sees.
func (e *AgentEngine) completeOneExecution(
	ctx context.Context, toolName string, args any, attempt int, resultSuccess bool, errText string,
) (guidance string) {
	guidance = e.toolRetryLedger.Complete(toolName, args, errText)
	auditText := errText
	if guidance != "" {
		auditText += guidance
	}
	if e.toolRegistry != nil {
		e.toolRegistry.AuditToolRetry(ctx, toolName, attempt, false, resultSuccess, auditText)
	}
	return guidance
}
