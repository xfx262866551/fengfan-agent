package pool

import (
	"context"
	"slices"

	"github.com/Tencent/WeKnora/internal/models/imageprep"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/types"
)

// FailoverReranker schedules rerank calls across pool members.
type FailoverReranker struct {
	scheduler *Scheduler
	members   []rerank.Reranker
	byID      map[string]rerank.Reranker
	recorder  UsageRecorder
}

// NewFailoverReranker builds a rerank failover pool.
func NewFailoverReranker(
	scheduler *Scheduler,
	members []rerank.Reranker,
	recorder UsageRecorder,
) (*FailoverReranker, error) {
	byID, err := indexMembersByKey(scheduler, members, "rerank")
	if err != nil {
		return nil, err
	}
	return &FailoverReranker{
		scheduler: scheduler,
		members:   members,
		byID:      byID,
		recorder:  recorder,
	}, nil
}

// GetModelID returns the routing marker only (never for llm_usage.model_id).
func (p *FailoverReranker) GetModelID() string   { return types.PoolRefPrefix + p.scheduler.PoolID() }
func (p *FailoverReranker) GetModelName() string { return p.scheduler.PoolName() }

func (p *FailoverReranker) Rerank(
	ctx context.Context, query string, documents []string,
) ([]rerank.RankResult, error) {
	texts := make([]string, 0, len(documents)+1)
	texts = append(texts, query)
	texts = append(texts, documents...)
	usage := approxTokens(texts)
	units := int64(len(documents))

	return executeWithFailover(ctx, p.scheduler, p.byID, p.recorder, types.ModelTypeRerank, types.SceneKBRerank,
		func(callCtx context.Context, _ Member, inst rerank.Reranker) ([]rerank.RankResult, types.TokenUsage, int64, error) {
			res, err := inst.Rerank(callCtx, query, documents)
			return res, usage, units, err
		})
}

// MaxPassageRunes returns the tightest positive limit across members.
func (p *FailoverReranker) MaxPassageRunes(query string) int {
	minLimit := 0
	for _, m := range p.members {
		lim := rerank.MaxPassageRunes(m, query)
		if lim > 0 && (minLimit == 0 || lim < minLimit) {
			minLimit = lim
		}
	}
	return minLimit
}

// AcceptsImages reports true only if every member supports image reranking.
func (p *FailoverReranker) AcceptsImages() bool {
	if len(p.members) == 0 {
		return false
	}
	for _, m := range p.members {
		if _, ok := rerank.AsImageReranker(m); !ok {
			return false
		}
	}
	return true
}

// ImageLimits returns the strictest positive limits shared by all members.
func (p *FailoverReranker) ImageLimits() imageprep.Limits {
	var out imageprep.Limits
	for _, m := range p.members {
		ir, ok := rerank.AsImageReranker(m)
		if !ok {
			return imageprep.Limits{}
		}
		lim := ir.ImageLimits()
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

func (p *FailoverReranker) RerankImages(
	ctx context.Context, query string, images []rerank.Image,
) ([]rerank.RankResult, error) {
	if !p.AcceptsImages() {
		return nil, rerank.ErrImagesUnsupported
	}
	usage := approxTokens([]string{query})
	units := int64(len(images))
	return executeWithFailover(ctx, p.scheduler, p.byID, p.recorder, types.ModelTypeRerank, types.SceneKBRerank,
		func(callCtx context.Context, _ Member, inst rerank.Reranker) ([]rerank.RankResult, types.TokenUsage, int64, error) {
			ir, ok := rerank.AsImageReranker(inst)
			if !ok {
				return nil, types.TokenUsage{}, 0, rerank.ErrImagesUnsupported
			}
			res, err := ir.RerankImages(callCtx, query, images)
			return res, usage, units, err
		})
}
