package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
)

// kBTaskWriteGranter 用 access.WithKBTaskWrite 为服务层直调写入授出 grant。
//
// 为什么用它而不是 access.ResolveKB：ResolveKB 需要 KBShareLookup 与
// AgentShareLookup 两个完整依赖去复算权限，而转 FAQ 的授权判定已经由
// CheckWritableForKB（A32 层级写判定 + 读门）在上一步做过。这里只需要把
// 「已经批准了这次写」这个事实带进上下文，符合 WithKBTaskWrite 对
// "trusted worker continuing an admitted operation" 的定义。
//
// 安全前提：调用方必须先跑 CheckWritableForKB 且通过。本类型不做任何
// 权限推断——它只是 grant 的传递者。
type kBTaskWriteGranter struct{}

// NewKBTaskWriteGranter exposes the granter for container wiring.
func NewKBTaskWriteGranter() kbWriteGranter { return kBTaskWriteGranter{} }

// GrantKBWrite attaches a task-scoped write grant for exactly this KB.
func (kBTaskWriteGranter) GrantKBWrite(
	ctx context.Context, _ types.Caller, kb *types.KnowledgeBase,
) (context.Context, error) {
	if kb == nil || kb.ID == "" || kb.TenantID == 0 {
		return ctx, access.ErrForbidden
	}
	return access.WithKBTaskWrite(ctx, kb, kb.TenantID)
}
