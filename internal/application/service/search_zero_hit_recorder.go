package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

const (
	zeroHitDedupWindow  = 10 * time.Minute
	zeroHitDedupMaxKeys = 2048
)

// SearchZeroHitRecorder bridges Agent-mode SearchKnowledgeTool zero-hit events into no_answer_records (任务202/A109).
// Deduplicates identical (tenant, session, normalized query) misses within a bounded window so multi-step
// Agent retries within a single turn do not inflate blind-spot statistics, and skips evaluation benchmark runs.
type SearchZeroHitRecorder struct {
	repo interfaces.NoAnswerRecordRepository
	mu   sync.Mutex
	seen map[string]time.Time
}

var _ tools.ZeroHitRecorder = (*SearchZeroHitRecorder)(nil)

// NewSearchZeroHitRecorder constructs a SearchZeroHitRecorder backed by NoAnswerRecordRepository.
func NewSearchZeroHitRecorder(repo interfaces.NoAnswerRecordRepository) *SearchZeroHitRecorder {
	return &SearchZeroHitRecorder{
		repo: repo,
		seen: make(map[string]time.Time, 128),
	}
}

// RecordSearchZeroHit implements tools.ZeroHitRecorder.
func (r *SearchZeroHitRecorder) RecordSearchZeroHit(ctx context.Context, query string, rerankRejected int) {
	if r == nil || r.repo == nil || ctx == nil {
		return
	}
	// Skip evaluation benchmark runs so synthetic golden-set negative controls never pollute blind-spot analytics.
	if ctx.Value(types.EvalSuperviseKBsContextKey) != nil || types.SceneFromContext(ctx) == types.SceneEval {
		return
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return
	}
	tenantID, _ := types.TenantIDFromContext(ctx)
	caller := types.CallerFromContext(ctx)
	if tenantID == 0 {
		tenantID = caller.TenantID
	}
	if tenantID == 0 {
		return
	}
	userID := caller.UserID
	if userID == "" {
		userID, _ = types.UserIDFromContext(ctx)
	}
	sessionID, _ := types.SessionIDFromContext(ctx)

	normKey := fmt.Sprintf("%d|%s|%s", tenantID, sessionID, strings.ToLower(strings.Join(strings.Fields(trimmed), " ")))
	now := time.Now()
	if !r.allowRecord(normKey, now) {
		return
	}

	reason := "no_results"
	if rerankRejected > 0 {
		reason = "low_confidence"
	}
	rec := &types.NoAnswerRecord{
		ID:        uuid.NewString(),
		TenantID:  tenantID,
		UserID:    userID,
		Question:  truncateField(trimmed, 500),
		SessionID: truncateField(sessionID, 64),
		Channel:   "web_agent",
		Reason:    reason,
		CreatedAt: now,
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := r.repo.Create(writeCtx, rec); err != nil {
		logger.Warnf(ctx, "[zero-hit] persist agent search miss failed: %v", err)
	}
}

func (r *SearchZeroHitRecorder) allowRecord(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if last, ok := r.seen[key]; ok && now.Sub(last) < zeroHitDedupWindow {
		return false
	}
	if len(r.seen) >= zeroHitDedupMaxKeys {
		for k, ts := range r.seen {
			if now.Sub(ts) >= zeroHitDedupWindow {
				delete(r.seen, k)
			}
		}
		if len(r.seen) >= zeroHitDedupMaxKeys {
			r.seen = make(map[string]time.Time, 128)
		}
	}
	r.seen[key] = now
	return true
}
