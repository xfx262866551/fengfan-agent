package pool

import (
	"context"
	"slices"

	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
)

// FailoverEmbedder schedules embedding calls across homogeneous pool members.
// Each member holds its own concurrency_wrapper inside.
type FailoverEmbedder struct {
	scheduler *Scheduler
	members   []embedding.Embedder
	byID      map[string]embedding.Embedder
	recorder  UsageRecorder
	pooler    embedding.EmbedderPooler
}

// NewFailoverEmbedder builds an embedding failover pool.
func NewFailoverEmbedder(
	scheduler *Scheduler,
	members []embedding.Embedder,
	recorder UsageRecorder,
	pooler embedding.EmbedderPooler,
) (*FailoverEmbedder, error) {
	byID, err := indexMembersByKey(scheduler, members, "embedding")
	if err != nil {
		return nil, err
	}
	return &FailoverEmbedder{
		scheduler: scheduler,
		members:   members,
		byID:      byID,
		recorder:  recorder,
		pooler:    pooler,
	}, nil
}

// GetModelID returns the routing marker only (never for llm_usage.model_id).
func (p *FailoverEmbedder) GetModelID() string   { return types.PoolRefPrefix + p.scheduler.PoolID() }
func (p *FailoverEmbedder) GetModelName() string { return p.scheduler.PoolName() }

func (p *FailoverEmbedder) GetDimensions() int {
	for _, m := range p.members {
		if dim := m.GetDimensions(); dim > 0 {
			return dim
		}
	}
	return 0
}

func (p *FailoverEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	return executeWithFailover(ctx, p.scheduler, p.byID, p.recorder, types.ModelTypeEmbedding, types.SceneKBIngest,
		func(callCtx context.Context, _ Member, inst embedding.Embedder) ([]float32, types.TokenUsage, int64, error) {
			vec, err := inst.Embed(callCtx, text)
			return vec, approxTokens([]string{text}), 0, err
		})
}

func (p *FailoverEmbedder) BatchEmbed(ctx context.Context, texts []string) ([][]float32, error) {
	return executeWithFailover(ctx, p.scheduler, p.byID, p.recorder, types.ModelTypeEmbedding, types.SceneKBIngest,
		func(callCtx context.Context, _ Member, inst embedding.Embedder) ([][]float32, types.TokenUsage, int64, error) {
			vecs, err := inst.BatchEmbed(callCtx, texts)
			return vecs, approxTokens(texts), 0, err
		})
}

// BatchEmbedWithPool fans sub-batches out over pooler targeting p.BatchEmbed so
// each sub-batch gets failover, per-member concurrency gating, and one usage row.
func (p *FailoverEmbedder) BatchEmbedWithPool(
	ctx context.Context, _ embedding.Embedder, texts []string,
) ([][]float32, error) {
	if p.pooler != nil {
		return p.pooler.BatchEmbedWithPool(ctx, p, texts)
	}
	return p.BatchEmbed(ctx, texts)
}

// AcceptsImages reports true only if every member supports image embeddings.
func (p *FailoverEmbedder) AcceptsImages() bool {
	if len(p.members) == 0 {
		return false
	}
	for _, m := range p.members {
		if _, ok := embedding.AsImageEmbedder(m); !ok {
			return false
		}
	}
	return true
}

// ImageLimits returns the strictest positive limits shared by all members.
func (p *FailoverEmbedder) ImageLimits() embedding.ImageLimits {
	var out embedding.ImageLimits
	for _, m := range p.members {
		ie, ok := embedding.AsImageEmbedder(m)
		if !ok {
			return embedding.ImageLimits{}
		}
		lim := ie.ImageLimits()
		if lim.MaxBytes > 0 && (out.MaxBytes == 0 || lim.MaxBytes < out.MaxBytes) {
			out.MaxBytes = lim.MaxBytes
		}
		if len(lim.MIMETypes) > 0 {
			if len(out.MIMETypes) == 0 {
				out.MIMETypes = slices.Clone(lim.MIMETypes)
			} else {
				out.MIMETypes = intersectStrings(out.MIMETypes, lim.MIMETypes)
			}
		}
	}
	return out
}

func (p *FailoverEmbedder) BatchEmbedImages(ctx context.Context, images []embedding.Image) ([][]float32, error) {
	if !p.AcceptsImages() {
		return nil, embedding.ErrImagesUnsupported
	}
	return executeWithFailover(ctx, p.scheduler, p.byID, p.recorder, types.ModelTypeEmbedding, types.SceneKBIngest,
		func(callCtx context.Context, _ Member, inst embedding.Embedder) ([][]float32, types.TokenUsage, int64, error) {
			ie, ok := embedding.AsImageEmbedder(inst)
			if !ok {
				return nil, types.TokenUsage{}, 0, embedding.ErrImagesUnsupported
			}
			vecs, err := ie.BatchEmbedImages(callCtx, images)
			return vecs, types.TokenUsage{}, int64(len(images)), err
		})
}

func intersectStrings(a, b []string) []string {
	set := make(map[string]struct{}, len(b))
	for _, v := range b {
		set[v] = struct{}{}
	}
	out := make([]string, 0, len(a))
	for _, v := range a {
		if _, ok := set[v]; ok {
			out = append(out, v)
		}
	}
	return out
}
