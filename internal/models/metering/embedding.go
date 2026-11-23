package metering

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
)

// 任务149：Embedding / Rerank / VLM / ASR 的计量装饰器。
//
// 它们都套在构造完成后的最外层（embedding 的并发装饰器在里面，这样每次
// 真实供应商请求都会被计数）。共同纪律：
//   - 上报永远不阻塞、不返回错误——统计是旁路，它的失败不能让入库失败；
//   - 失败也上报：一条一直失败的渠道在报表上必须可见；
//   - 非 Token 计量走 UnitCount：ASR 秒数、Rerank 片数。

// approxTokens 按 ~4 字符 / token 估算输入 token（OpenAI 官方经验值）。
//
// 为什么要估：多数 embedding / rerank 供应商不回 usage，但成本按 token 计。
// 这个数字只用于报表，宁可有个成比例的近似值，也不要全部记成 0。
func approxTokens(texts []string) types.TokenUsage {
	total := 0
	for _, t := range texts {
		runes := len([]rune(t))
		if runes == 0 {
			continue
		}
		total += runes/4 + 1
	}
	return types.TokenUsage{PromptTokens: total, TotalTokens: total}
}

// Embedder 包装一个 Embedder，把每次真实向量化调用上报为 kb_ingest。
//
// Embed 与 BatchEmbed 都会上报；BatchEmbedWithPool 例外——它只是把批次切小，
// 真正发出去的请求会回到本装饰器的 BatchEmbed 上，再记一次就会重复计数。
type Embedder struct {
	embedding.Embedder
	emitter *Emitter
	// scene 允许调用方按用途改写（入库 kb_ingest / 查询向量化仍算 chat_rag）。
	// 空时取 context 里的标注，再退回 kb_ingest。
	scene string
}

// WrapEmbedder 给 embedder 套上计量。emitter 为 nil 时原样返回，零开销。
func WrapEmbedder(e embedding.Embedder, emitter *Emitter) embedding.Embedder {
	if e == nil || emitter == nil {
		return e
	}
	return &Embedder{Embedder: e, emitter: emitter}
}

func (w *Embedder) ctx(ctx context.Context) context.Context {
	if types.SceneFromContext(ctx) != "" {
		return ctx
	}
	if w.scene != "" {
		return types.WithUsageScene(ctx, w.scene)
	}
	return types.WithUsageScene(ctx, types.SceneKBIngest)
}

func (w *Embedder) Embed(ctx context.Context, text string) ([]float32, error) {
	started := time.Now()
	vec, err := w.Embedder.Embed(ctx, text)
	usage := approxTokens([]string{text})
	w.emitter.Emit(w.ctx(ctx), time.Since(started), usage, 0, err)
	return vec, err
}

func (w *Embedder) BatchEmbed(ctx context.Context, texts []string) ([][]float32, error) {
	started := time.Now()
	vecs, err := w.Embedder.BatchEmbed(ctx, texts)
	usage := approxTokens(texts)
	w.emitter.Emit(w.ctx(ctx), time.Since(started), usage, 0, err)
	return vecs, err
}

// BatchEmbedWithPool 不重复上报：分片后的真实请求会回到上面的 BatchEmbed。
// 把自身作为 model 传下去，确保分片调用落在这个装饰器上而不是内层。
func (w *Embedder) BatchEmbedWithPool(
	ctx context.Context, model embedding.Embedder, texts []string,
) ([][]float32, error) {
	return w.Embedder.BatchEmbedWithPool(ctx, w, texts)
}

// EmbedImages 走图片向量化（入库的图片理解），同样记 kb_ingest。
func (w *Embedder) BatchEmbedImages(
	ctx context.Context, images []embedding.Image,
) ([][]float32, error) {
	inner, ok := embedding.AsImageEmbedder(w.Embedder)
	if !ok {
		return nil, embedding.ErrImagesUnsupported
	}
	started := time.Now()
	vecs, err := inner.BatchEmbedImages(ctx, images)
	// 图片没有「字符数」口径，按张数记 unit_count；token 留 0 不编造。
	w.emitter.Emit(w.ctx(ctx), time.Since(started), types.TokenUsage{}, int64(len(images)), err)
	return vecs, err
}
