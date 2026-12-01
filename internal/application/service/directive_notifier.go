package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// 任务180↔181 联动（返工 P1-3b）：指令触达的站内 SSE 实现。
//
// 指令下发/已读/回复/完结都**不是**「工作态」变化，不写 presence 状态机；
// 它们改变的是「待确认批示数」与 3D 角标，所以这里只唤醒聚合器的订阅者，
// 让它们重新拉一次快照（快照里含 pending_directive_count）。
//
// 为什么不直接推「指令对象」：那会把指令正文带上 SSE。看板只需要知道
// 「有变化」，具体内容由 /directives 端点按权限拉取。
type SSEDirectiveNotifier struct {
	presence *TeamPresenceAggregator
}

// NewSSEDirectiveNotifier 构造站内推达器。
func NewSSEDirectiveNotifier(presence *TeamPresenceAggregator) *SSEDirectiveNotifier {
	return &SSEDirectiveNotifier{presence: presence}
}

// NotifyDirective 实现 DirectiveNotifier：唤醒订阅者刷新快照。
//
// 只有 web_sse 渠道会被这里处理；IM 渠道由组合实现另行分发
// （见 CompositeDirectiveNotifier）。
func (n *SSEDirectiveNotifier) NotifyDirective(
	ctx context.Context, directive *types.SupervisorDirective, channel types.DirectiveChannel,
) error {
	if n == nil || n.presence == nil || directive == nil {
		return nil
	}
	if channel != types.DirectiveChannelWebSSE {
		// 非站内渠道交给组合实现，这里不重复推。
		return nil
	}
	logger.Infof(ctx, "directive sse notify: id=%s target=%s status=%s",
		directive.ID, directive.TargetUserID, directive.Status)
	n.presence.NotifyChanged()
	return nil
}

// CompositeDirectiveNotifier 依次调用多个 Notify 实现（站内 + IM）。
//
// 任一失败不影响其他：站内推送挂了不该拦住 IM 卡片，反之亦然。
type CompositeDirectiveNotifier struct {
	notifiers []DirectiveNotifier
}

// NewCompositeDirectiveNotifier 组合多个推达器（nil 项自动跳过）。
func NewCompositeDirectiveNotifier(notifiers ...DirectiveNotifier) *CompositeDirectiveNotifier {
	out := &CompositeDirectiveNotifier{}
	for _, n := range notifiers {
		if n != nil {
			out.notifiers = append(out.notifiers, n)
		}
	}
	return out
}

// NotifyDirective 逐个调用并在失败时记日志（不中断）。
func (c *CompositeDirectiveNotifier) NotifyDirective(
	ctx context.Context, directive *types.SupervisorDirective, channel types.DirectiveChannel,
) error {
	if c == nil {
		return nil
	}
	for _, n := range c.notifiers {
		if err := n.NotifyDirective(ctx, directive, channel); err != nil {
			logger.Warnf(ctx, "directive notify failed (channel=%s): %v", channel, err)
		}
	}
	return nil
}
