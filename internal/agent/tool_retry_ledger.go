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

// 任务87/A45：工具失败单轮修正的重试台账。
//
// 关键约束（spec §2.2）：重试上限硬编码在代码里，不依赖模型自觉。执行层在
// 每次工具执行前向台账「占位」，同一「工具名 + 参数指纹」的组合最多占
// maxToolExecutionsPerSignature 个执行位（1 次原始 + 1 次修正）；权限类（403）
// 与工具不存在类错误首次失败即封锁，不再给第二次机会。
//
// 台账随引擎生命周期 = 随一次用户提问（NewAgentEngine 每次 QA 新建），
// 所以「单轮」天然成立：新一轮用户提问从空台账开始。
//
// Reserve/Complete 两段式是有意为之：如果先 Check 再 Record，同一回合里两个
// 并行的相同调用可能同时通过检查，把硬上限撑成 3 次。占位在执行前原子完成，
// 并发下也不会超限。

// maxToolExecutionsPerSignature is the hard cap on executions of one
// (tool, arguments) signature within a turn: 1 original + 1 correction.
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
	firstError string
	lastError  string
	// blocked is set when the signature may never run again: a non-retryable
	// failure class, or the execution budget is spent on retryable failures.
	blocked   bool
	blockedBy toolFailureClass
	// exhaustedExplained suppresses a second copy of the two-error guidance
	// once it has been attached to a result.
	exhaustedExplained bool
}

// ToolRetryLedger tracks per-turn (tool, arguments) executions so the retry
// budget is enforced by code instead of model discipline.
type ToolRetryLedger struct {
	mu     sync.Mutex
	states map[string]*toolSignatureState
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

// Reserve atomically claims one execution slot for the signature. attempt is
// the 1-based execution number this call would be; refusal is non-empty when
// the call must not run, and carries the user/model-facing message of
// spec §2.4 (both errors plus what to do next).
func (l *ToolRetryLedger) Reserve(toolName string, args any) (attempt int, refusal string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := toolRetrySignature(toolName, args)
	state := l.states[key]
	if state == nil {
		l.states[key] = &toolSignatureState{executions: 1}
		return 1, ""
	}
	if state.blocked || state.executions >= maxToolExecutionsPerSignature {
		return state.executions + 1, retryRefusalMessage(toolName, state)
	}
	state.executions++
	return state.executions, ""
}

// retryRefusalMessage renders the refusal for a blocked signature. When the
// signature failed twice it lists both failures (spec §3 ⑦).
func retryRefusalMessage(toolName string, state *toolSignatureState) string {
	if state.blocked && state.blockedBy == failurePermission {
		return fmt.Sprintf(
			"工具 `%s` 执行失败：%s\n该错误属于权限类，重试不会成功；请调整权限或把失败如实告知用户。",
			toolName, state.lastError)
	}
	if state.blocked && state.blockedBy == failureToolMissing {
		return fmt.Sprintf(
			"工具 `%s` 不存在或不可用：%s\n重试或改参数都不会成功，请换用其他工具。",
			toolName, state.lastError)
	}
	if state.firstError != "" && state.lastError != "" {
		return fmt.Sprintf(
			"工具 `%s` 执行失败\n第一次：%s\n修正后：%s\n已尝试修正一次仍失败，请检查参数或数据源配置；或换用其他工具完成任务。",
			toolName, state.firstError, state.lastError)
	}
	if state.lastError != "" {
		return fmt.Sprintf(
			"工具 `%s` 执行失败：%s\n同一工具与参数本轮已执行 %d 次，已达上限，不再重复执行。",
			toolName, state.lastError, state.executions)
	}
	return fmt.Sprintf(
		"工具 `%s` 与相同参数本轮已执行 %d 次，已达上限，不再重复执行；如需继续请调整参数或换用其他工具。",
		toolName, state.executions)
}

// Complete records the outcome of a reserved execution and returns the
// guidance the model (and the transcript) should see alongside this result.
// errText is empty on success. A success does not free the slot: the cap is on
// executions, not on failures (spec §2.2), so an identical third call is still
// refused. Non-retryable classes return their guidance on the first failure;
// a retryable failure that spends the last slot returns both errors
// (spec §2.4 / acceptance ⑦) so the user sees the explanation even when the
// model does not attempt a third identical call.
func (l *ToolRetryLedger) Complete(toolName string, args any, errText string) (guidance string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := toolRetrySignature(toolName, args)
	state := l.states[key]
	if state == nil {
		// Complete without Reserve: keep the bookkeeping consistent.
		state = &toolSignatureState{executions: 1}
		l.states[key] = state
	}
	if errText == "" {
		return ""
	}
	state.lastError = errText
	if state.firstError == "" {
		state.firstError = errText
	}
	switch class := classifyToolFailure(errText); class {
	case failurePermission:
		state.blocked = true
		state.blockedBy = class
		return "\n该错误属于权限类，重试不会成功；请调整权限或把失败如实告知用户。"
	case failureToolMissing:
		state.blocked = true
		state.blockedBy = class
		return "\n工具不存在或不可用，重试或改参数都不会成功，请换用其他工具。"
	}
	if state.executions >= maxToolExecutionsPerSignature && !state.exhaustedExplained {
		state.exhaustedExplained = true
		return fmt.Sprintf(
			"\n第一次：%s\n修正后：%s\n已尝试修正一次仍失败，请检查参数或数据源配置；或换用其他工具完成任务。",
			state.firstError, state.lastError)
	}
	return ""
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
