package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 任务180/A91：把业务事件接到态势聚合器（design D5 的「挂接 EventBus」）。
//
// **只做映射，不读原文**：事件的 Data 载荷可能含检索词、问题、回答片段，
// 这里只取「谁 + 什么动作」，主题一律留空——比「读了再脱敏」更安全，
// 因为原文根本没进入聚合器。
//
// 上报的 tenant/user 从 ctx 取（与请求上下文一致）。取不到就丢弃：
// 没有身份的态势条目会串到别人的看板上。

// WireOfficePresenceToEventBus 订阅 EventBus 上的关键节点并转成态势事件。
//
// 订阅范围刻意只覆盖「有明确工作语义」的节点：
//
//	retrieval.start / retrieval.complete  → 检索知识库
//	chat.start / chat.complete            → 起草/生成
//	agent.tool                            → 问数/出图等工具（按工具名归类）
//
// 不做 chat.stream：流式碎片每秒几十条，会把聚合器变成热路径。
func WireOfficePresenceToEventBus(bus *event.EventBus, agg *TeamPresenceAggregator) {
	if bus == nil || agg == nil {
		return
	}
	report := func(ctx context.Context, kind types.OfficePresenceEventKind) {
		caller := types.CallerFromContext(ctx)
		if caller.UserID == "" || caller.TenantID == 0 {
			// 无身份上下文（后台任务/系统调用）不参与团队态势。
			return
		}
		agg.Report(ctx, types.OfficePresenceReport{
			UserID:   caller.UserID,
			TenantID: caller.TenantID,
			Kind:     kind,
			// 主题留空：事件载荷里的 query/answer 属于原文，不进入态势。
			Topic: "",
		})
	}

	bus.On(event.EventRetrievalStart, func(ctx context.Context, _ event.Event) error {
		report(ctx, types.PresenceEventSearchStart)
		return nil
	})
	bus.On(event.EventRetrievalComplete, func(ctx context.Context, _ event.Event) error {
		report(ctx, types.PresenceEventSearchEnd)
		return nil
	})
	bus.On(event.EventChatStart, func(ctx context.Context, _ event.Event) error {
		report(ctx, types.PresenceEventDraftStart)
		return nil
	})
	bus.On(event.EventChatComplete, func(ctx context.Context, _ event.Event) error {
		report(ctx, types.PresenceEventDraftEnd)
		return nil
	})
}

// WireOfficePresenceReporter 把聚合器接到检索/工作流服务上（任务180/A91 返工 P1-2）。
//
// 为什么必须显式接线：EventBus 上的 retrieval.start / chat.start **在生产代码里
// 0 处发布**（复核 :18081 实测真实 knowledge-search 后 timeline_events_recorded=0）。
// 只订阅 EventBus 等于挂了一组死事件，永远不会触发。这里直接在业务入口调用。
func WireOfficePresenceReporter(
	svc interfaces.KnowledgeBaseService, agg *TeamPresenceAggregator,
) {
	if agg == nil {
		return
	}
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	kbs.WithOfficePresenceReporter(agg)
}

// WireDocWorkflowPresenceReporter 把聚合器接到文档工作流服务上。
//
// 参数用既有的 DocWorkflowWiringTarget（已加 WithOfficePresence），
// 容器可直接解析，且仍是命名接口——保持 0 匿名断言。
func WireDocWorkflowPresenceReporter(
	svc DocWorkflowWiringTarget, agg *TeamPresenceAggregator,
) {
	if svc == nil || agg == nil {
		return
	}
	svc.WithOfficePresence(agg)
}

// WireOfficePresenceEventBusFromContainer 是容器装配用的便捷入口（具体类型）。
func WireOfficePresenceEventBusFromContainer(bus *event.EventBus, agg *TeamPresenceAggregator) {
	WireOfficePresenceToEventBus(bus, agg)
}
