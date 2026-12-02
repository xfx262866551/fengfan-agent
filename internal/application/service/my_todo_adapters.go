package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// 任务190/A101（R1.3）：待办聚合器的三个薄适配器。
//
// 为什么需要适配器而不是让既有服务直接满足窄接口：
//   - 既有服务的方法签名是按各自业务设计的（如 `Inbox(ctx, limit)` 已符合，
//     但 `ListForScope` 需要额外参数）；
//   - 更重要的是**权限参数必须由适配器固定为调用者自身**，绝不允许从
//     HTTP 请求里透传 userID / tenantID —— 那等于把越权探测的口子开在
//     聚合接口上。
//
// 三个适配器都是命名类型（任务174 契约：容器零匿名断言）。

// PendingPromptLister 是「按用户查 pending Agent prompt」的命名窄接口。
//
// 由 `repository.AgentPromptPendingLister` 实现；容器以本类型注入，
// `container.go` 里因此不出现匿名接口断言（任务174 契约）。
type PendingPromptLister interface {
	ListPendingForUser(
		ctx context.Context, tenantID uint64, userID string, statuses []string, limit int,
	) ([]*types.AgentPrompt, error)
}

// myTodoAgentPromptAdapter 把仓储的 ListPendingForUser 收敛成
// 「当前调用者的待确认 Agent 操作」。
type myTodoAgentPromptAdapter struct {
	repo PendingPromptLister
}

// NewMyTodoAgentPromptAdapter 构造适配器（repo 为 nil 时返回 nil 源）。
func NewMyTodoAgentPromptAdapter(repo PendingPromptLister) MyTodoAgentPromptSource {
	if repo == nil {
		return nil
	}
	return &myTodoAgentPromptAdapter{repo: repo}
}

// ListPendingPromptsForUser 只查 pending 状态的行。
//
// 刻意**不含** `answered`/`executing`：那些已经过了"等用户确认"的阶段，
// 出现在待办里只会制造噪音。`suspended` 也不算——它表示运行被挂起等待
// 恢复，不是等用户点确认。
func (a *myTodoAgentPromptAdapter) ListPendingPromptsForUser(
	ctx context.Context, limit int,
) ([]*types.AgentPrompt, error) {
	if a == nil || a.repo == nil {
		return nil, nil
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" || caller.TenantID == 0 {
		return nil, nil
	}
	return a.repo.ListPendingForUser(ctx, caller.TenantID, caller.UserID,
		[]string{types.AgentPromptPending}, limit)
}
