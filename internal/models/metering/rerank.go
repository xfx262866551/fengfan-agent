package metering

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/types"
)

// Reranker 包装一个 Reranker，把每次重排调用上报为 kb_rerank。
//
// 计费口径：多数供应商按「每千文档」计价，因此 unit_count 记**实际送去重排
// 的文档片数**，而不是调用次数。报表用这个数就能算出片数成本。
type Reranker struct {
	rerank.Reranker
	emitter *Emitter
}

// WrapReranker 给 reranker 套上计量。emitter 为 nil 时原样返回。
func WrapReranker(r rerank.Reranker, emitter *Emitter) rerank.Reranker {
	if r == nil || emitter == nil {
		return r
	}
	return &Reranker{Reranker: r, emitter: emitter}
}

func (w *Reranker) Rerank(
	ctx context.Context, query string, documents []string,
) ([]rerank.RankResult, error) {
	started := time.Now()
	res, err := w.Reranker.Rerank(ctx, query, documents)
	// 输入 token 按 query + 全部文档估算（与 langfuse 装饰器同口径）。
	texts := make([]string, 0, len(documents)+1)
	texts = append(texts, query)
	texts = append(texts, documents...)
	usage := approxTokens(texts)
	if types.SceneFromContext(ctx) == "" {
		ctx = types.WithUsageScene(ctx, types.SceneKBRerank)
	}
	w.emitter.Emit(ctx, time.Since(started), usage, int64(len(documents)), err)
	return res, err
}
