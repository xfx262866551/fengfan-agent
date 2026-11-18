package tools

// 任务46/A42（PRD 7.2-43③ / 设计 D17.3）：敏感操作二次确认 + 同轮拒绝锁。
//
// 用户 2026-11-18 确认的验收负对照：
//   拒绝 shell_exec 后，同轮再调 shell_exec_async / sandbox_write /
//   file_mutation_queue（本仓实际工具为 write_sandbox_file / edit_sandbox_file）
//   都必须被拦。
//
// 实现口径：拒绝锁锁的是「整个敏感写域」而不是单一工具名——等价工具换名
// 也绕不过用户的「不」。锁的作用域是「一轮」（Registry 每次 CreateAgentEngine
// 重建，同一轮内共享一个 ledger；拒绝判定发生在恢复运行的同一实例内）。

import (
	"context"
	"sync"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/types"
)

// RiskyDenialLedger 是一轮内的敏感操作拒绝锁。
type RiskyDenialLedger struct {
	mu       sync.Mutex
	denied   bool
	category string
}

// NewRiskyDenialLedger 创建一轮的拒绝锁（每轮一个，由 agent 服务装配）。
func NewRiskyDenialLedger() *RiskyDenialLedger {
	return &RiskyDenialLedger{}
}

// Deny 记录一次拒绝（category 只用于提示/审计，锁覆盖全部敏感写域）。
func (l *RiskyDenialLedger) Deny(category string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.denied = true
	l.category = category
}

// Denied 报告本轮是否已被拒绝。
func (l *RiskyDenialLedger) Denied() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.denied
}

// DeniedCategory 返回触发拒绝的类别（审计/提示用）。
func (l *RiskyDenialLedger) DeniedCategory() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.category
}

// NewRiskyConfirmedTool 给敏感工具加二次确认与同轮拒绝锁。
// access 传当前会话的助手权限；category 见 RiskCategoryOf；
// onDecision 用于把确认/拒绝落审计（nil = 不记）。
func NewRiskyConfirmedTool(
	inner types.Tool,
	access operations.Access,
	gate approval.BuiltinApproval,
	category string,
	ledger *RiskyDenialLedger,
	onDecision func(ctx context.Context, approved bool, reason string),
) *ConfirmedTool {
	return &ConfirmedTool{
		inner:      inner,
		risk:       operations.RiskWrite,
		access:     access,
		gate:       gate,
		category:   category,
		ledger:     ledger,
		onDecision: onDecision,
	}
}

// RequireRiskyConfirmation 对注册表中已有的工具加敏感确认（幂等：
// 已包过 ConfirmedTool 的不重复包）。
func (r *ToolRegistry) RequireRiskyConfirmation(
	name string,
	access operations.Access,
	gate approval.BuiltinApproval,
	category string,
	ledger *RiskyDenialLedger,
	onDecision func(ctx context.Context, approved bool, reason string),
) error {
	inner, err := r.GetTool(name)
	if err != nil {
		return err
	}
	if _, wrapped := inner.(*ConfirmedTool); wrapped {
		return nil
	}
	r.tools[name] = NewRiskyConfirmedTool(inner, access, gate, category, ledger, onDecision)
	return nil
}
