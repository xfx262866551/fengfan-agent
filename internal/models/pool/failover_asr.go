package pool

import (
	"context"

	"github.com/Tencent/WeKnora/internal/models/asr"
	"github.com/Tencent/WeKnora/internal/types"
)

const asrBytesPerSecond = 16 * 1024

// FailoverASR schedules ASR transcription calls across pool members.
type FailoverASR struct {
	scheduler *Scheduler
	members   []asr.ASR
	byID      map[string]asr.ASR
	recorder  UsageRecorder
}

// NewFailoverASR builds an ASR failover pool.
func NewFailoverASR(
	scheduler *Scheduler,
	members []asr.ASR,
	recorder UsageRecorder,
) (*FailoverASR, error) {
	byID, err := indexMembersByKey(scheduler, members, "asr")
	if err != nil {
		return nil, err
	}
	return &FailoverASR{
		scheduler: scheduler,
		members:   members,
		byID:      byID,
		recorder:  recorder,
	}, nil
}

// GetModelID returns the routing marker only (never for llm_usage.model_id).
func (p *FailoverASR) GetModelID() string   { return types.PoolRefPrefix + p.scheduler.PoolID() }
func (p *FailoverASR) GetModelName() string { return p.scheduler.PoolName() }

func (p *FailoverASR) Transcribe(
	ctx context.Context, audioBytes []byte, fileName string,
) (*asr.TranscriptionResult, error) {
	return executeWithFailover(ctx, p.scheduler, p.byID, p.recorder, types.ModelTypeASR, types.SceneASRVoice,
		func(callCtx context.Context, _ Member, inst asr.ASR) (*asr.TranscriptionResult, types.TokenUsage, int64, error) {
			res, err := inst.Transcribe(callCtx, audioBytes, fileName)
			var seconds int64
			if err == nil {
				if res != nil && res.Duration > 0 {
					seconds = int64(res.Duration + 0.5)
				} else if len(audioBytes) > 0 {
					seconds = int64(len(audioBytes) / asrBytesPerSecond)
					if seconds == 0 {
						seconds = 1
					}
				}
			}
			return res, types.TokenUsage{}, seconds, err
		})
}
