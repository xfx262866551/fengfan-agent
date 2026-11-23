package pool

import (
	"context"

	"github.com/Tencent/WeKnora/internal/models/vlm"
	"github.com/Tencent/WeKnora/internal/types"
)

// FailoverVLM schedules vision-language calls across pool members.
type FailoverVLM struct {
	scheduler *Scheduler
	members   []vlm.VLM
	byID      map[string]vlm.VLM
	recorder  UsageRecorder
}

// NewFailoverVLM builds a VLM failover pool.
func NewFailoverVLM(
	scheduler *Scheduler,
	members []vlm.VLM,
	recorder UsageRecorder,
) (*FailoverVLM, error) {
	byID, err := indexMembersByKey(scheduler, members, "vlm")
	if err != nil {
		return nil, err
	}
	return &FailoverVLM{
		scheduler: scheduler,
		members:   members,
		byID:      byID,
		recorder:  recorder,
	}, nil
}

// GetModelID returns the routing marker only (never for llm_usage.model_id).
func (p *FailoverVLM) GetModelID() string   { return types.PoolRefPrefix + p.scheduler.PoolID() }
func (p *FailoverVLM) GetModelName() string { return p.scheduler.PoolName() }

func (p *FailoverVLM) Predict(ctx context.Context, imgBytes [][]byte, prompt string) (string, error) {
	return p.PredictWithOptions(ctx, imgBytes, prompt, nil)
}

func (p *FailoverVLM) PredictWithOptions(
	ctx context.Context, imgBytes [][]byte, prompt string, opts *vlm.PredictOptions,
) (string, error) {
	usage := approxTokens([]string{prompt})
	units := int64(len(imgBytes))
	return executeWithFailover(ctx, p.scheduler, p.byID, p.recorder, types.ModelTypeVLLM, types.SceneVLMVision,
		func(callCtx context.Context, _ Member, inst vlm.VLM) (string, types.TokenUsage, int64, error) {
			out, err := inst.PredictWithOptions(callCtx, imgBytes, prompt, opts)
			return out, usage, units, err
		})
}
