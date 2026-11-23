// Package metering 为非聊天模型提供统一的用量上报装饰器（任务149/A75）。
//
// 为什么需要这一层：任务148 的池内下沉计量只覆盖「对话池」——因为只有池
// 才知道这一轮到底命中了哪个成员。但全链路统计还要覆盖 Embedding、Rerank、
// VLM、ASR 四类模型，它们没有池、也不需要池：调用方本来就拿着真实的
// `models.id`，直接在构造处套一层装饰器上报即可，不必改十几个业务调用点。
//
// 放置纪律（与既有 langfuse / debug 装饰器的相对顺序无关，因为它只计数不
// 改写语义）：套在**构造完成之后**，即最外层。这样一次批量分片（embedding
// 的 BatchEmbedWithPool 会把批次切成多个子批）记成多次真实调用，与实际
// 计费口径一致——按「真实发出去的请求」计数，而不是按「调用方调用了几次」。
//
// 上报本身永远不阻塞：Sink 是异步有界队列（见 service.poolUsageRecorder）。
// 队列满时丢弃并记数，绝不因为统计而拖慢入库/看图/转写。
package metering

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
)

// Sink 是一次调用的接收方。由 service.poolUsageRecorder 实现——它已经有
// 异步有界队列、context.WithoutCancel 与单价快照冻结，非聊天模型直接复用，
// 不再写第二套落库逻辑。
type Sink interface {
	RecordUsage(ctx context.Context, rec pool.UsageRecord)
}

// Emitter 是装饰器持有的上报句柄。nil 时全部方法安全跳过，方便测试与
// 「没接计量」的部署（行为与改动前完全一致）。
type Emitter struct {
	sink     Sink
	modelID  string
	name     string
	provider string
	upstream string
	kind     types.ModelType
}

// New 构造一个上报句柄。model 为 nil 时返回 nil，调用方无需判空即可用。
//
// upstream 必须是 EffectiveUpstreamModel()（真实型号），provider 是渠道厂商；
// 两者一起才能把「火山 DS」和「百炼 DS」区分开。
func New(
	sink Sink, model *types.Model, kind types.ModelType,
) *Emitter {
	if sink == nil || model == nil {
		return nil
	}
	return &Emitter{
		sink:     sink,
		modelID:  model.ID,
		name:     model.Name,
		provider: model.Parameters.Provider,
		upstream: model.EffectiveUpstreamModel(),
		kind:     kind,
	}
}

// Emit 上报一次调用。
//
// duration 由调用方实测；usage 为 token 用量（非 token 模型传零值）；
// units 是非 Token 计量（ASR 秒数 / 重排片数 / 出图张数）；err 为本次错误。
func (e *Emitter) Emit(
	ctx context.Context, duration time.Duration, usage types.TokenUsage, units int64, err error,
) {
	if e == nil || e.sink == nil {
		return
	}
	e.sink.RecordUsage(ctx, pool.UsageRecord{
		MemberID:      e.modelID,
		MemberName:    e.name,
		Provider:      e.provider,
		UpstreamModel: e.upstream,
		Duration:      duration,
		Usage:         usage,
		ModelType:     e.kind,
		UnitCount:     units,
		Err:           err,
	})
}

// ModelID returns the real models.id this emitter attributes to ("" when nil).
func (e *Emitter) ModelID() string {
	if e == nil {
		return ""
	}
	return e.modelID
}
