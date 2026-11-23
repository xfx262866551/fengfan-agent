package pool

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

func indexMembersByKey[M any](sched *Scheduler, members []M, kind string) (map[string]M, error) {
	if sched == nil {
		return nil, errors.New("model pool: scheduler is nil")
	}
	configured := sched.Members()
	if len(configured) != len(members) {
		return nil, fmt.Errorf(
			"model pool: %d configured members but %d %s instances", len(configured), len(members), kind)
	}
	out := make(map[string]M, len(members))
	for i, inst := range members {
		var zero any = inst
		if zero == nil {
			return nil, fmt.Errorf("model pool: member %q has no %s instance", configured[i].ID, kind)
		}
		out[configured[i].Key()] = inst
	}
	return out, nil
}

// executeWithFailover runs one non-streaming call across healthy members in
// scheduler order, attributing every attempt to the concrete member (never
// pool:<id>) via recorder.
func executeWithFailover[M any, R any](
	ctx context.Context,
	sched *Scheduler,
	byID map[string]M,
	recorder UsageRecorder,
	modelType types.ModelType,
	defaultScene string,
	call func(ctx context.Context, member Member, inst M) (R, types.TokenUsage, int64, error),
) (R, error) {
	var zero R
	order := sched.Order(ctx, types.PreferModelIDFromContext(ctx))
	if len(order) == 0 {
		return zero, ErrNoMember
	}

	callCtx := ctx
	if types.SceneFromContext(callCtx) == "" && defaultScene != "" {
		callCtx = types.WithUsageScene(callCtx, defaultScene)
	}

	var firstFailure string
	var lastErr error

	for _, member := range order {
		if err := callCtx.Err(); err != nil {
			return zero, err
		}
		inst := byID[member.Key()]
		started := time.Now()
		res, usage, units, err := call(callCtx, member, inst)
		elapsed := time.Since(started)
		recCtx := context.WithoutCancel(callCtx)

		if err == nil {
			sched.RecordSuccess(recCtx, member.Key())
			if recorder != nil {
				recorder.RecordUsage(recCtx, UsageRecord{
					MemberID:      member.ID,
					MemberName:    member.Name,
					Provider:      member.Provider,
					UpstreamModel: member.UpstreamModel,
					PoolID:        sched.PoolID(),
					FailoverFrom:  firstFailure,
					Duration:      elapsed,
					Usage:         usage,
					ModelType:     modelType,
					UnitCount:     units,
				})
			}
			return res, nil
		}

		outcome := ClassifyError(err)
		if recorder != nil {
			recorder.RecordUsage(recCtx, UsageRecord{
				MemberID:      member.ID,
				MemberName:    member.Name,
				Provider:      member.Provider,
				UpstreamModel: member.UpstreamModel,
				PoolID:        sched.PoolID(),
				FailoverFrom:  firstFailure,
				Duration:      elapsed,
				ModelType:     modelType,
				Err:           err,
			})
		}
		if outcome == OutcomeFatal {
			return zero, fmt.Errorf("%w: %v", ErrFatal, err)
		}
		if firstFailure == "" {
			firstFailure = member.ID
		}
		lastErr = err
		sched.RecordFailure(recCtx, member.Key(), outcome, err.Error())
		logger.Warnf(ctx, "model pool %s (%s): member %s failed (%s), trying next",
			sched.PoolID(), modelType, member.ID, err.Error())
	}
	return zero, lastErr
}

// approxTokens estimates input tokens (~4 chars/token) when a non-chat vendor
// omits token usage (aligned with internal/models/metering).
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
