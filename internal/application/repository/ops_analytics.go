package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// OpsAnalyticsRepository provides cross-table AgentOps trace correlation, business outcome ROI,
// and knowledge blind-spot aggregations across PostgreSQL and SQLite (任务201-202 / A108-A109).
//
// Privacy invariants:
//   - Trace queries NEVER read messages content, workflow_runs.{input_json,output_json,variables_json},
//     workflow_node_executions.{input_json,output_json}, or audit_logs.details.
//   - BlindSpot queries NEVER touch no_answer_records.question or message_feedback.question unless
//     includeQuestionClusters == true (CompanyAdmin only), and apply caller-provided PII masking.
type OpsAnalyticsRepository struct {
	db         *gorm.DB
	tableCache sync.Map
}

// NewOpsAnalyticsRepository constructs an OpsAnalyticsRepository.
func NewOpsAnalyticsRepository(db *gorm.DB) *OpsAnalyticsRepository {
	return &OpsAnalyticsRepository{db: db}
}

// OpsTraceFilter filters recent cross-table execution traces.
type OpsTraceFilter struct {
	Since         time.Time
	Until         time.Time
	Outcome       string
	MinDurationMS int64
	HasFailover   bool
	SessionID     string
	RequestID     string
	Limit         int
}

// OpsTraceListItem summarizes one agent turn or workflow execution trace (zero raw text).
type OpsTraceListItem struct {
	TraceKey            string    `json:"trace_key" extensions:"x-agent"`
	SourceKind          string    `json:"source_kind" extensions:"x-agent"` // "agent_turn" | "workflow_run"
	TenantID            uint64    `json:"tenant_id" extensions:"x-agent"`
	SessionID           string    `json:"session_id,omitempty" extensions:"x-agent"`
	RequestID           string    `json:"request_id,omitempty" extensions:"x-agent"`
	WorkflowRunID       string    `json:"workflow_run_id,omitempty" extensions:"x-agent"`
	AgentID             string    `json:"agent_id,omitempty" extensions:"x-agent"`
	Outcome             string    `json:"outcome" extensions:"x-agent"`
	TotalSteps          int       `json:"total_steps" extensions:"x-agent"`
	RetryCount          int       `json:"retry_count" extensions:"x-agent"`
	FailoverCount       int64     `json:"failover_count" extensions:"x-agent"`
	TotalTokens         int64     `json:"total_tokens" extensions:"x-agent"`
	EstimatedCostMicros int64     `json:"estimated_cost_micros" extensions:"x-agent"`
	DurationMS          int64     `json:"duration_ms" extensions:"x-agent"`
	CreatedAt           time.Time `json:"created_at" extensions:"x-agent"`
}

// OpsTimelineQuery identifies the cross-table trace to reconstruct.
type OpsTimelineQuery struct {
	SessionID     string
	RequestID     string
	WorkflowRunID string
}

// OpsTimelineEvent represents one chronological step across trajectories, workflow nodes, LLM calls, or audit logs.
type OpsTimelineEvent struct {
	Kind                string    `json:"kind" extensions:"x-agent"` // "tool_step" | "workflow_node" | "llm_call" | "audit_event"
	Title               string    `json:"title" extensions:"x-agent"`
	Status              string    `json:"status" extensions:"x-agent"`
	Timestamp           time.Time `json:"timestamp" extensions:"x-agent"`
	DurationMS          int64     `json:"duration_ms,omitempty" extensions:"x-agent"`
	Attempt             int       `json:"attempt,omitempty" extensions:"x-agent"`
	Digest              string    `json:"digest,omitempty" extensions:"x-agent"`
	NodeID              string    `json:"node_id,omitempty" extensions:"x-agent"`
	NodeType            string    `json:"node_type,omitempty" extensions:"x-agent"`
	WorkflowRunID       string    `json:"workflow_run_id,omitempty" extensions:"x-agent"`
	Scene               string    `json:"scene,omitempty" extensions:"x-agent"`
	Model               string    `json:"model,omitempty" extensions:"x-agent"`
	ModelID             string    `json:"model_id,omitempty" extensions:"x-agent"`
	FailoverFromModelID string    `json:"failover_from_model_id,omitempty" extensions:"x-agent"`
	InputTokens         int64     `json:"input_tokens,omitempty" extensions:"x-agent"`
	OutputTokens        int64     `json:"output_tokens,omitempty" extensions:"x-agent"`
	EstimatedCostMicros int64     `json:"estimated_cost_micros,omitempty" extensions:"x-agent"`
	ErrorSummary        string    `json:"error_summary,omitempty" extensions:"x-agent"`
}

// OpsTraceSummary aggregates latency, retry, failover, cost, and bottleneck diagnosis for a trace.
type OpsTraceSummary struct {
	SessionID            string   `json:"session_id,omitempty" extensions:"x-agent"`
	RequestID            string   `json:"request_id,omitempty" extensions:"x-agent"`
	WorkflowRunIDs       []string `json:"workflow_run_ids,omitempty" extensions:"x-agent"`
	TotalDurationMS      int64    `json:"total_duration_ms" extensions:"x-agent"`
	TotalInputTokens     int64    `json:"total_input_tokens" extensions:"x-agent"`
	TotalOutputTokens    int64    `json:"total_output_tokens" extensions:"x-agent"`
	EstimatedCostMicros  int64    `json:"estimated_cost_micros" extensions:"x-agent"`
	ToolStepCount        int      `json:"tool_step_count" extensions:"x-agent"`
	WorkflowNodeCount    int      `json:"workflow_node_count" extensions:"x-agent"`
	LLMCallCount         int      `json:"llm_call_count" extensions:"x-agent"`
	AuditEventCount      int      `json:"audit_event_count" extensions:"x-agent"`
	ToolRetryCount       int      `json:"tool_retry_count" extensions:"x-agent"`
	ModelFailoverCount   int      `json:"model_failover_count" extensions:"x-agent"`
	BottleneckKind       string   `json:"bottleneck_kind,omitempty" extensions:"x-agent"`
	BottleneckName       string   `json:"bottleneck_name,omitempty" extensions:"x-agent"`
	BottleneckDurationMS int64    `json:"bottleneck_duration_ms" extensions:"x-agent"`
	FailureSummary       string   `json:"failure_summary,omitempty" extensions:"x-agent"`
}

// OpsTraceTimeline is the cross-table troubleshooting timeline response payload.
type OpsTraceTimeline struct {
	Summary OpsTraceSummary    `json:"summary" extensions:"x-agent"`
	Events  []OpsTimelineEvent `json:"events" extensions:"x-agent"`
}

// OpsSceneCostRow breaks down LLM token and cost consumption by business scene.
type OpsSceneCostRow struct {
	Scene               string `json:"scene" extensions:"x-agent"`
	Calls               int64  `json:"calls" extensions:"x-agent"`
	TotalTokens         int64  `json:"total_tokens" extensions:"x-agent"`
	EstimatedCostMicros int64  `json:"estimated_cost_micros" extensions:"x-agent"`
}

// OpsOutcomeSummary reports real closed-loop business task counts and unit economics (zero fake numbers).
type OpsOutcomeSummary struct {
	DocApprovedOrPublished     int64             `json:"doc_approved_or_published" extensions:"x-agent"`
	DocInReview                int64             `json:"doc_in_review" extensions:"x-agent"`
	WorkflowRunsCompleted      int64             `json:"workflow_runs_completed" extensions:"x-agent"`
	WorkflowRunsFailed         int64             `json:"workflow_runs_failed" extensions:"x-agent"`
	WorkflowSuccessRate        float64           `json:"workflow_success_rate" extensions:"x-agent"`
	AutomationRunsSucceeded    int64             `json:"automation_runs_succeeded" extensions:"x-agent"`
	AutomationRunsFailed       int64             `json:"automation_runs_failed" extensions:"x-agent"`
	HumanDirectivesCompleted   int64             `json:"human_directives_completed" extensions:"x-agent"`
	AIDirectivesCompleted      int64             `json:"ai_directives_completed" extensions:"x-agent"`
	AgentCompletedTurns        int64             `json:"agent_completed_turns" extensions:"x-agent"`
	AgentTotalTurns            int64             `json:"agent_total_turns" extensions:"x-agent"`
	AutonomousCompletionRate   float64           `json:"autonomous_completion_rate" extensions:"x-agent"`
	TotalClosedTasks           int64             `json:"total_closed_tasks" extensions:"x-agent"`
	TotalTokens                int64             `json:"total_tokens" extensions:"x-agent"`
	TotalCostMicros            int64             `json:"total_cost_micros" extensions:"x-agent"`
	AvgTokensPerClosedTask     int64             `json:"avg_tokens_per_closed_task" extensions:"x-agent"`
	AvgCostMicrosPerClosedTask int64             `json:"avg_cost_micros_per_closed_task" extensions:"x-agent"`
	SceneBreakdown             []OpsSceneCostRow `json:"scene_breakdown" extensions:"x-agent"`
}

// OpsReasonCount pairs a reason enum with its occurrence count.
type OpsReasonCount struct {
	Reason string `json:"reason" extensions:"x-agent"`
	Count  int64  `json:"count" extensions:"x-agent"`
}

// OpsZeroHitDocBrief exposes non-personal zero-hit KB document metadata.
type OpsZeroHitDocBrief struct {
	KnowledgeID     string     `json:"knowledge_id" extensions:"x-agent"`
	Title           string     `json:"title" extensions:"x-agent"`
	KnowledgeBaseID string     `json:"knowledge_base_id" extensions:"x-agent"`
	TenantID        uint64     `json:"tenant_id" extensions:"x-agent"`
	HitCount        int64      `json:"hit_count" extensions:"x-agent"`
	CreatedAt       time.Time  `json:"created_at" extensions:"x-agent"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
}

// OpsUnansweredCluster groups normalized unanswered queries for CompanyAdmin only.
// Deliberately carries NO `extensions:"x-agent"` tag so assistant projections never include user queries.
type OpsUnansweredCluster struct {
	QuestionMasked string    `json:"question_masked"`
	Count          int64     `json:"count"`
	DominantReason string    `json:"dominant_reason"`
	LastSeenAt     time.Time `json:"last_seen_at"`
}

// OpsBlindSpotSummary aggregates zero-hit queries, thumbs-down feedback, and zero-hit documents.
type OpsBlindSpotSummary struct {
	TotalNoAnswer         int64                  `json:"total_no_answer" extensions:"x-agent"`
	NoAnswerByReason      []OpsReasonCount       `json:"no_answer_by_reason" extensions:"x-agent"`
	TotalThumbsDown       int64                  `json:"total_thumbs_down" extensions:"x-agent"`
	PendingThumbsDown     int64                  `json:"pending_thumbs_down" extensions:"x-agent"`
	PromotedFAQCount      int64                  `json:"promoted_faq_count" extensions:"x-agent"`
	ThumbsDownByReason    []OpsReasonCount       `json:"thumbs_down_by_reason" extensions:"x-agent"`
	ZeroHitDocCount       int64                  `json:"zero_hit_doc_count" extensions:"x-agent"`
	ZeroHitDocs           []OpsZeroHitDocBrief   `json:"zero_hit_docs" extensions:"x-agent"`
	TopUnansweredClusters []OpsUnansweredCluster `json:"top_unanswered_clusters"`
}

type usageRollup struct {
	tokens    int64
	cost      int64
	failovers int64
}

// ListTraces returns recent agent turns and standalone workflow runs within tenantIDs.
func (r *OpsAnalyticsRepository) ListTraces(
	ctx context.Context, tenantIDs []uint64, f OpsTraceFilter,
) ([]OpsTraceListItem, error) {
	if len(tenantIDs) == 0 {
		return []OpsTraceListItem{}, nil
	}
	limit := f.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	items := make([]OpsTraceListItem, 0, limit)
	sessionSet := map[string]struct{}{}
	reqSet := map[string]struct{}{}

	if r.hasTable("agent_trajectories") {
		var rows []types.AgentTrajectory
		q := r.db.WithContext(ctx).Model(&types.AgentTrajectory{}).
			Where("tenant_id IN ? AND created_at >= ? AND created_at <= ?", tenantIDs, f.Since, f.Until)
		if f.Outcome != "" {
			q = q.Where("outcome = ?", f.Outcome)
		}
		if f.MinDurationMS > 0 {
			q = q.Where("total_duration_ms >= ?", f.MinDurationMS)
		}
		if f.SessionID != "" {
			q = q.Where("session_id = ?", f.SessionID)
		}
		if f.RequestID != "" {
			q = q.Where("request_id = ?", f.RequestID)
		}
		if f.HasFailover && r.hasTable("llm_usage") {
			q = q.Where(`EXISTS (
				SELECT 1 FROM llm_usage lu
				WHERE lu.tenant_id = agent_trajectories.tenant_id
				  AND lu.failover_from_model_id IS NOT NULL AND lu.failover_from_model_id <> ''
				  AND (
				    (agent_trajectories.request_id <> '' AND lu.request_id = agent_trajectories.request_id)
				    OR (agent_trajectories.request_id = '' AND agent_trajectories.session_id <> '' AND lu.session_id = agent_trajectories.session_id)
				  )
			)`)
		}
		if err := q.Order("created_at DESC").Limit(limit * 2).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, tr := range rows {
			if tr.SessionID != "" {
				sessionSet[tr.SessionID] = struct{}{}
			}
			if tr.RequestID != "" {
				reqSet[tr.RequestID] = struct{}{}
			}
			items = append(items, OpsTraceListItem{
				TraceKey:   fmt.Sprintf("traj:%d", tr.ID),
				SourceKind: "agent_turn",
				TenantID:   tr.TenantID,
				SessionID:  tr.SessionID,
				RequestID:  tr.RequestID,
				AgentID:    tr.AgentID,
				Outcome:    tr.Outcome,
				TotalSteps: tr.TotalSteps,
				RetryCount: tr.RetryCount,
				DurationMS: tr.TotalDurationMS,
				CreatedAt:  tr.CreatedAt,
			})
		}
	}

	if r.hasTable("workflow_runs") {
		type wfLite struct {
			ID          string
			WorkflowID  string
			TenantID    uint64
			SessionID   string
			RequestID   string
			Status      string
			StartedAt   *time.Time
			CompletedAt *time.Time
			CreatedAt   time.Time
		}
		var wfRows []wfLite
		wq := r.db.WithContext(ctx).Table("workflow_runs").
			Select("id, workflow_id, tenant_id, session_id, request_id, status, started_at, completed_at, created_at").
			Where("tenant_id IN ? AND created_at >= ? AND created_at <= ?", tenantIDs, f.Since, f.Until)
		if f.Outcome != "" {
			wq = wq.Where("status = ?", f.Outcome)
		}
		if f.SessionID != "" {
			wq = wq.Where("session_id = ?", f.SessionID)
		} else {
			// Standalone workflow runs (session-linked runs appear inside the session timeline).
			wq = wq.Where("session_id = ''")
		}
		if f.RequestID != "" {
			wq = wq.Where("request_id = ?", f.RequestID)
		}
		if f.MinDurationMS > 0 {
			wq = wq.Where("started_at IS NOT NULL AND completed_at IS NOT NULL")
			if r.isPostgres() {
				wq = wq.Where("EXTRACT(EPOCH FROM (completed_at - started_at)) * 1000 >= ?", f.MinDurationMS)
			} else {
				wq = wq.Where("(julianday(completed_at) - julianday(started_at)) * 86400000 >= ?", f.MinDurationMS)
			}
		}
		if f.HasFailover && r.hasTable("llm_usage") {
			wq = wq.Where(`EXISTS (
				SELECT 1 FROM llm_usage lu
				WHERE lu.tenant_id = workflow_runs.tenant_id
				  AND lu.failover_from_model_id IS NOT NULL AND lu.failover_from_model_id <> ''
				  AND (
				    (workflow_runs.request_id <> '' AND lu.request_id = workflow_runs.request_id)
				    OR (workflow_runs.request_id = '' AND workflow_runs.session_id <> '' AND lu.session_id = workflow_runs.session_id)
				  )
			)`)
		}
		if err := wq.Order("created_at DESC").Limit(limit).Scan(&wfRows).Error; err != nil {
			return nil, err
		}
		for _, wr := range wfRows {
			var dur int64
			if wr.StartedAt != nil && wr.CompletedAt != nil {
				dur = wr.CompletedAt.Sub(*wr.StartedAt).Milliseconds()
			}
			if f.MinDurationMS > 0 && dur < f.MinDurationMS {
				continue
			}
			if wr.RequestID != "" {
				reqSet[wr.RequestID] = struct{}{}
			}
			items = append(items, OpsTraceListItem{
				TraceKey:      "wf:" + wr.ID,
				SourceKind:    "workflow_run",
				TenantID:      wr.TenantID,
				SessionID:     wr.SessionID,
				RequestID:     wr.RequestID,
				WorkflowRunID: wr.ID,
				Outcome:       wr.Status,
				DurationMS:    dur,
				CreatedAt:     wr.CreatedAt,
			})
		}
	}

	bySess, byReq := r.lookupUsageRollups(ctx, tenantIDs, sessionSet, reqSet)
	filtered := make([]OpsTraceListItem, 0, len(items))
	for _, it := range items {
		var ru usageRollup
		if it.RequestID != "" {
			if v, ok := byReq[it.RequestID]; ok {
				ru = v
			}
		} else if it.SessionID != "" {
			if v, ok := bySess[it.SessionID]; ok {
				ru = v
			}
		}
		it.TotalTokens = ru.tokens
		it.EstimatedCostMicros = ru.cost
		it.FailoverCount = ru.failovers
		if f.HasFailover && it.FailoverCount == 0 {
			continue
		}
		filtered = append(filtered, it)
	}

	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
	})
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, nil
}

func (r *OpsAnalyticsRepository) lookupUsageRollups(
	ctx context.Context,
	tenantIDs []uint64,
	sessionSet, reqSet map[string]struct{},
) (map[string]usageRollup, map[string]usageRollup) {
	bySess := map[string]usageRollup{}
	byReq := map[string]usageRollup{}
	if !r.hasTable("llm_usage") || (len(sessionSet) == 0 && len(reqSet) == 0) {
		return bySess, byReq
	}
	if len(sessionSet) > 0 {
		sids := make([]string, 0, len(sessionSet))
		for k := range sessionSet {
			sids = append(sids, k)
		}
		type row struct {
			Key       string
			Tokens    int64
			Cost      int64
			Failovers int64
		}
		var rows []row
		_ = r.db.WithContext(ctx).Raw(`
SELECT session_id AS key,
       COALESCE(SUM(input_tokens + output_tokens), 0) AS tokens,
       COALESCE(SUM(estimated_cost_micros), 0) AS cost,
       COALESCE(SUM(CASE WHEN failover_from_model_id IS NOT NULL AND failover_from_model_id <> '' THEN 1 ELSE 0 END), 0) AS failovers
FROM llm_usage
WHERE tenant_id IN ? AND session_id IN ?
GROUP BY session_id`, tenantIDs, sids).Scan(&rows).Error
		for _, rw := range rows {
			bySess[rw.Key] = usageRollup{tokens: rw.Tokens, cost: rw.Cost, failovers: rw.Failovers}
		}
	}
	if len(reqSet) > 0 {
		rids := make([]string, 0, len(reqSet))
		for k := range reqSet {
			rids = append(rids, k)
		}
		type row struct {
			Key       string
			Tokens    int64
			Cost      int64
			Failovers int64
		}
		var rows []row
		_ = r.db.WithContext(ctx).Raw(`
SELECT request_id AS key,
       COALESCE(SUM(input_tokens + output_tokens), 0) AS tokens,
       COALESCE(SUM(estimated_cost_micros), 0) AS cost,
       COALESCE(SUM(CASE WHEN failover_from_model_id IS NOT NULL AND failover_from_model_id <> '' THEN 1 ELSE 0 END), 0) AS failovers
FROM llm_usage
WHERE tenant_id IN ? AND request_id IN ?
GROUP BY request_id`, tenantIDs, rids).Scan(&rows).Error
		for _, rw := range rows {
			byReq[rw.Key] = usageRollup{tokens: rw.Tokens, cost: rw.Cost, failovers: rw.Failovers}
		}
	}
	return bySess, byReq
}

// CheckTraceOutOfScope detects when any explicitly requested session/request/workflow_run key
// belongs exclusively to a tenant outside allowedTenantIDs so callers receive 403 Forbidden.
func (r *OpsAnalyticsRepository) CheckTraceOutOfScope(
	ctx context.Context, allowedTenantIDs []uint64, q OpsTimelineQuery,
) (bool, error) {
	if len(allowedTenantIDs) == 0 {
		return true, nil
	}
	keyOutOfScope := func(val string, checks [][2]string) (bool, error) {
		val = strings.TrimSpace(val)
		if val == "" {
			return false, nil
		}
		var inCnt, outCnt int64
		for _, pair := range checks {
			table, col := pair[0], pair[1]
			if !r.hasTable(table) {
				continue
			}
			var cIn, cOut int64
			if err := r.db.WithContext(ctx).Table(table).Where(col+" = ? AND tenant_id IN ?", val, allowedTenantIDs).Count(&cIn).Error; err != nil {
				return false, err
			}
			if err := r.db.WithContext(ctx).Table(table).Where(col+" = ? AND tenant_id NOT IN ?", val, allowedTenantIDs).Count(&cOut).Error; err != nil {
				return false, err
			}
			inCnt += cIn
			outCnt += cOut
		}
		return inCnt == 0 && outCnt > 0, nil
	}
	if out, err := keyOutOfScope(q.SessionID, [][2]string{
		{"agent_trajectories", "session_id"},
		{"workflow_runs", "session_id"},
		{"llm_usage", "session_id"},
		{"sessions", "id"},
	}); err != nil || out {
		return out, err
	}
	if out, err := keyOutOfScope(q.RequestID, [][2]string{
		{"agent_trajectories", "request_id"},
		{"workflow_runs", "request_id"},
		{"llm_usage", "request_id"},
	}); err != nil || out {
		return out, err
	}
	if out, err := keyOutOfScope(q.WorkflowRunID, [][2]string{
		{"workflow_runs", "id"},
	}); err != nil || out {
		return out, err
	}
	return false, nil
}

// GetTraceTimeline merges trajectories, workflow node executions, LLM calls, and audit events
// into a single chronological, privacy-redacted timeline.
func (r *OpsAnalyticsRepository) GetTraceTimeline(
	ctx context.Context,
	allowedTenantIDs []uint64,
	q OpsTimelineQuery,
	sanitizeErr func(string) string,
) (*OpsTraceTimeline, error) {
	out := &OpsTraceTimeline{
		Summary: OpsTraceSummary{
			SessionID: q.SessionID,
			RequestID: q.RequestID,
		},
		Events: []OpsTimelineEvent{},
	}
	if len(allowedTenantIDs) == 0 {
		return out, nil
	}
	if sanitizeErr == nil {
		sanitizeErr = func(s string) string { return s }
	}

	sessionID := strings.TrimSpace(q.SessionID)
	requestID := strings.TrimSpace(q.RequestID)
	workflowRunID := strings.TrimSpace(q.WorkflowRunID)
	// When requestID is explicitly provided, scope turn-level tables strictly to requestID
	// so multi-turn conversations never contaminate a single-turn troubleshooting timeline.
	singleTurnByRequest := requestID != ""
	var turnStart, turnEnd time.Time
	recordWindow := func(ts time.Time) {
		if ts.IsZero() {
			return
		}
		if turnStart.IsZero() || ts.Before(turnStart) {
			turnStart = ts
		}
		if turnEnd.IsZero() || ts.After(turnEnd) {
			turnEnd = ts
		}
	}

	var trajTotalDurMS int64
	var toolStepSumDurMS int64
	var wfRunWallDurMS int64
	var wfNodeSumDurMS int64
	var llmSumDurMS int64

	// 1) Resolve workflow_runs strictly within allowedTenantIDs first (never pre-seeding unverified workflowRunID).
	runIDSet := map[string]struct{}{}
	if r.hasTable("workflow_runs") && (workflowRunID != "" || sessionID != "" || requestID != "") {
		type wfHeader struct {
			ID           string
			WorkflowID   string
			SessionID    string
			RequestID    string
			Status       string
			ErrorMessage string
			StartedAt    *time.Time
			CompletedAt  *time.Time
			CreatedAt    time.Time
		}
		wq := r.db.WithContext(ctx).Table("workflow_runs").
			Select("id, workflow_id, session_id, request_id, status, error_message, started_at, completed_at, created_at").
			Where("tenant_id IN ?", allowedTenantIDs)
		if workflowRunID != "" {
			wq = wq.Where("id = ?", workflowRunID)
		} else if singleTurnByRequest {
			wq = wq.Where("request_id = ?", requestID)
		} else {
			wq = wq.Where("session_id = ?", sessionID)
		}
		var wfRuns []wfHeader
		if err := wq.Order("created_at ASC").Scan(&wfRuns).Error; err != nil {
			return nil, err
		}
		for _, wr := range wfRuns {
			runIDSet[wr.ID] = struct{}{}
			out.Summary.WorkflowRunIDs = append(out.Summary.WorkflowRunIDs, wr.ID)
			recordWindow(wr.CreatedAt)
			if wr.CompletedAt != nil {
				recordWindow(*wr.CompletedAt)
				if wr.StartedAt != nil && wr.CompletedAt.After(*wr.StartedAt) {
					wfRunWallDurMS += wr.CompletedAt.Sub(*wr.StartedAt).Milliseconds()
				}
			}
			if sessionID == "" && wr.SessionID != "" {
				sessionID = wr.SessionID
				out.Summary.SessionID = sessionID
			}
			if requestID == "" && wr.RequestID != "" {
				requestID = wr.RequestID
				out.Summary.RequestID = requestID
				if workflowRunID != "" {
					singleTurnByRequest = true
				}
			}
			if wr.Status == types.WorkflowRunFailed && out.Summary.FailureSummary == "" && wr.ErrorMessage != "" {
				out.Summary.FailureSummary = sanitizeErr(wr.ErrorMessage)
			}
		}
	}

	// 2) Agent Trajectories (expands whitelisted ToolSequence steps; zero user/assistant text).
	if r.hasTable("agent_trajectories") && (sessionID != "" || requestID != "") {
		tq := r.db.WithContext(ctx).Model(&types.AgentTrajectory{}).
			Where("tenant_id IN ?", allowedTenantIDs)
		if singleTurnByRequest {
			tq = tq.Where("request_id = ?", requestID)
		} else {
			tq = tq.Where("session_id = ?", sessionID)
		}
		var trajs []types.AgentTrajectory
		if err := tq.Order("created_at ASC, id ASC").Find(&trajs).Error; err != nil {
			return nil, err
		}
		for _, tr := range trajs {
			recordWindow(tr.CreatedAt.Add(-time.Duration(tr.TotalDurationMS) * time.Millisecond))
			recordWindow(tr.CreatedAt)
			trajTotalDurMS += tr.TotalDurationMS
			if out.Summary.SessionID == "" && tr.SessionID != "" {
				sessionID = tr.SessionID
				out.Summary.SessionID = sessionID
			}
			if out.Summary.RequestID == "" && tr.RequestID != "" {
				requestID = tr.RequestID
				out.Summary.RequestID = requestID
			}
			out.Summary.ToolRetryCount += tr.RetryCount
			var steps []types.ToolStep
			_ = json.Unmarshal([]byte(tr.ToolSequence), &steps)
			var offsetMS int64
			baseTime := tr.CreatedAt.Add(-time.Duration(tr.TotalDurationMS) * time.Millisecond)
			for _, st := range steps {
				status := "completed"
				errSum := ""
				if !st.Success {
					status = "failed"
					errSum = "tool_call_failed:" + st.Tool
					if out.Summary.FailureSummary == "" {
						out.Summary.FailureSummary = errSum
					}
				}
				ts := baseTime.Add(time.Duration(offsetMS) * time.Millisecond)
				offsetMS += st.DurationMS
				out.Summary.ToolStepCount++
				toolStepSumDurMS += st.DurationMS
				recordBottleneck(&out.Summary, "tool_step", st.Tool, st.DurationMS)
				out.Events = append(out.Events, OpsTimelineEvent{
					Kind:         "tool_step",
					Title:        st.Tool,
					Status:       status,
					Timestamp:    ts,
					DurationMS:   st.DurationMS,
					Attempt:      st.RetryAttempt,
					Digest:       st.ArgsDigest,
					ErrorSummary: errSum,
				})
			}
		}
	}

	// 3) Workflow Node Executions (physically omits input_json and output_json!).
	if len(runIDSet) > 0 && r.hasTable("workflow_node_executions") {
		rids := make([]string, 0, len(runIDSet))
		for k := range runIDSet {
			rids = append(rids, k)
		}
		type nodeLite struct {
			ID           string
			RunID        string
			NodeID       string
			NodeType     string
			NodeLabel    string
			Status       string
			Attempt      int
			ErrorMessage string
			StartedAt    *time.Time
			CreatedAt    time.Time
			DurationMS   int64
		}
		var nodes []nodeLite
		if err := r.db.WithContext(ctx).Table("workflow_node_executions").
			Select("id, run_id, node_id, node_type, node_label, status, attempt, error_message, started_at, created_at, duration_ms").
			Where("run_id IN ?", rids).
			Order("created_at ASC, id ASC").
			Scan(&nodes).Error; err != nil {
			return nil, err
		}
		for _, nd := range nodes {
			ts := nd.CreatedAt
			if nd.StartedAt != nil && !nd.StartedAt.IsZero() {
				ts = *nd.StartedAt
			}
			title := nd.NodeLabel
			if strings.TrimSpace(title) == "" {
				title = nd.NodeType + ":" + nd.NodeID
			}
			errSum := sanitizeErr(nd.ErrorMessage)
			if nd.Status == types.WorkflowRunFailed && out.Summary.FailureSummary == "" && errSum != "" {
				out.Summary.FailureSummary = title + ": " + errSum
			}
			out.Summary.WorkflowNodeCount++
			wfNodeSumDurMS += nd.DurationMS
			recordBottleneck(&out.Summary, "workflow_node", title, nd.DurationMS)
			out.Events = append(out.Events, OpsTimelineEvent{
				Kind:          "workflow_node",
				Title:         title,
				Status:        nd.Status,
				Timestamp:     ts,
				DurationMS:    nd.DurationMS,
				Attempt:       nd.Attempt,
				NodeID:        nd.NodeID,
				NodeType:      nd.NodeType,
				WorkflowRunID: nd.RunID,
				ErrorSummary:  errSum,
			})
		}
	}

	// 4) LLM Usage calls (captures model latency, tokens, cost, and pool failover switches).
	if r.hasTable("llm_usage") && (sessionID != "" || requestID != "") {
		type llmLite struct {
			Scene               string
			Model               string
			ModelID             string
			FailoverFromModelID string
			InputTokens         int64
			OutputTokens        int64
			DurationMS          int64
			EstimatedCostMicros int64
			CreatedAt           time.Time
		}
		lq := r.db.WithContext(ctx).Table("llm_usage").
			Select("scene, model, model_id, failover_from_model_id, input_tokens, output_tokens, duration_ms, estimated_cost_micros, created_at").
			Where("tenant_id IN ?", allowedTenantIDs)
		if singleTurnByRequest {
			lq = lq.Where("request_id = ?", requestID)
		} else {
			lq = lq.Where("session_id = ?", sessionID)
		}
		var calls []llmLite
		if err := lq.Order("created_at ASC").Scan(&calls).Error; err != nil {
			return nil, err
		}
		for _, c := range calls {
			if c.DurationMS > 0 {
				recordWindow(c.CreatedAt.Add(-time.Duration(c.DurationMS) * time.Millisecond))
			}
			recordWindow(c.CreatedAt)
			llmSumDurMS += c.DurationMS
			out.Summary.LLMCallCount++
			out.Summary.TotalInputTokens += c.InputTokens
			out.Summary.TotalOutputTokens += c.OutputTokens
			out.Summary.EstimatedCostMicros += c.EstimatedCostMicros
			status := "completed"
			if c.FailoverFromModelID != "" {
				out.Summary.ModelFailoverCount++
				status = "failover_recovered"
			} else if c.InputTokens == 0 && c.OutputTokens == 0 {
				status = "failed_attempt"
			}
			title := c.Model
			if title == "" {
				title = c.ModelID
			}
			recordBottleneck(&out.Summary, "llm_call", title, c.DurationMS)
			out.Events = append(out.Events, OpsTimelineEvent{
				Kind:                "llm_call",
				Title:               title,
				Status:              status,
				Timestamp:           c.CreatedAt,
				DurationMS:          c.DurationMS,
				Scene:               c.Scene,
				Model:               c.Model,
				ModelID:             c.ModelID,
				FailoverFromModelID: c.FailoverFromModelID,
				InputTokens:         c.InputTokens,
				OutputTokens:        c.OutputTokens,
				EstimatedCostMicros: c.EstimatedCostMicros,
			})
		}
	}

	// 5) Audit Logs (physically omits details JSON to prevent leaking any contextual metadata).
	if r.hasTable("audit_logs") && (sessionID != "" || len(runIDSet) > 0) {
		type auditLite struct {
			Action     string
			Outcome    string
			TargetType string
			TargetID   string
			CreatedAt  time.Time
		}
		targetIDs := make([]string, 0, len(runIDSet)+1)
		if sessionID != "" {
			targetIDs = append(targetIDs, sessionID)
		}
		for k := range runIDSet {
			targetIDs = append(targetIDs, k)
		}
		aq := r.db.WithContext(ctx).Table("audit_logs").
			Select("action, outcome, target_type, target_id, created_at").
			Where("tenant_id IN ?", allowedTenantIDs)
		if singleTurnByRequest {
			runTargets := make([]string, 0, len(runIDSet))
			for k := range runIDSet {
				runTargets = append(runTargets, k)
			}
			if sessionID != "" && !turnStart.IsZero() {
				wFrom := turnStart.Add(-5 * time.Second)
				wTo := turnEnd.Add(5 * time.Second)
				if len(runTargets) > 0 {
					aq = aq.Where("((scope_type = 'session' AND scope_id = ? AND created_at >= ? AND created_at <= ?) OR target_id IN ?)",
						sessionID, wFrom, wTo, runTargets)
				} else {
					aq = aq.Where("scope_type = 'session' AND scope_id = ? AND created_at >= ? AND created_at <= ?",
						sessionID, wFrom, wTo)
				}
			} else if len(runTargets) > 0 {
				aq = aq.Where("target_id IN ?", runTargets)
			} else {
				aq = aq.Where("1 = 0")
			}
		} else if sessionID != "" {
			aq = aq.Where("(scope_type = 'session' AND scope_id = ?) OR target_id IN ?", sessionID, targetIDs)
		} else {
			aq = aq.Where("target_id IN ?", targetIDs)
		}
		var audits []auditLite
		if err := aq.Order("created_at ASC, id ASC").Limit(100).Scan(&audits).Error; err != nil {
			return nil, err
		}
		for _, a := range audits {
			out.Summary.AuditEventCount++
			if (a.Outcome == string(types.AuditOutcomeDenied) || a.Outcome == string(types.AuditOutcomeFailed)) &&
				out.Summary.FailureSummary == "" {
				out.Summary.FailureSummary = a.Action + " (" + a.Outcome + ")"
			}
			out.Events = append(out.Events, OpsTimelineEvent{
				Kind:      "audit_event",
				Title:     a.Action,
				Status:    a.Outcome,
				Timestamp: a.CreatedAt,
				Digest:    a.TargetType,
			})
		}
	}

	// 任务203/R2-#15：根轨迹总耗时按最外层执行跨度计算，避免嵌套工作流重复叠加且补齐纯问答 llm_call 耗时。
	switch {
	case trajTotalDurMS > 0:
		out.Summary.TotalDurationMS = trajTotalDurMS
	case toolStepSumDurMS > 0 && wfRunWallDurMS == 0:
		out.Summary.TotalDurationMS = toolStepSumDurMS + llmSumDurMS
	case wfRunWallDurMS > 0:
		out.Summary.TotalDurationMS = wfRunWallDurMS
	case wfNodeSumDurMS > 0:
		out.Summary.TotalDurationMS = wfNodeSumDurMS
	case llmSumDurMS > 0:
		out.Summary.TotalDurationMS = llmSumDurMS
	case !turnStart.IsZero() && turnEnd.After(turnStart):
		out.Summary.TotalDurationMS = turnEnd.Sub(turnStart).Milliseconds()
	}

	sort.SliceStable(out.Events, func(i, j int) bool {
		return out.Events[i].Timestamp.Before(out.Events[j].Timestamp)
	})
	return out, nil
}

func recordBottleneck(sum *OpsTraceSummary, kind, name string, durMS int64) {
	if sum == nil || durMS <= sum.BottleneckDurationMS {
		return
	}
	sum.BottleneckDurationMS = durMS
	sum.BottleneckKind = kind
	sum.BottleneckName = name
}

// Outcomes computes real closed-loop business task counts and unit economics within [since, until].
func (r *OpsAnalyticsRepository) Outcomes(
	ctx context.Context,
	tenantIDs []uint64,
	rootTenantID uint64,
	fullCompany bool,
	since, until time.Time,
) (*OpsOutcomeSummary, error) {
	out := &OpsOutcomeSummary{
		SceneBreakdown: []OpsSceneCostRow{},
	}
	if len(tenantIDs) == 0 {
		return out, nil
	}

	// 1) Document Workflows (document_workflows table has no soft-delete deleted_at column)
	if r.hasTable("document_workflows") {
		_ = r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(CASE WHEN status IN ('approved', 'published') THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN status = 'in_review' THEN 1 ELSE 0 END), 0)
FROM document_workflows
WHERE tenant_id IN ? AND updated_at >= ? AND updated_at <= ?`,
			tenantIDs, since, until,
		).Row().Scan(&out.DocApprovedOrPublished, &out.DocInReview)
	}

	// 2) S1 Visual Workflow Runs
	if r.hasTable("workflow_runs") {
		_ = r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(CASE WHEN status = 'completed' THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0)
FROM workflow_runs
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ?`,
			tenantIDs, since, until,
		).Row().Scan(&out.WorkflowRunsCompleted, &out.WorkflowRunsFailed)
		wfFinished := out.WorkflowRunsCompleted + out.WorkflowRunsFailed
		if wfFinished > 0 {
			out.WorkflowSuccessRate = roundPct2(float64(out.WorkflowRunsCompleted) * 100.0 / float64(wfFinished))
		}
	}

	// 3) Stage 3 Automation Runs
	if r.hasTable("automation_runs") {
		_ = r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(CASE WHEN status = 'succeeded' THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0)
FROM automation_runs
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ?`,
			tenantIDs, since, until,
		).Row().Scan(&out.AutomationRunsSucceeded, &out.AutomationRunsFailed)
	}

	// 4) Office Supervisor Directives (human + AI seat)
	if r.hasTable("supervisor_directives") {
		if fullCompany && rootTenantID > 0 {
			_ = r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(CASE WHEN status = 'completed' AND (target_kind = 'human' OR target_kind = '') THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN status = 'completed' AND target_kind IN ('ai_agent', 'ai_automation') THEN 1 ELSE 0 END), 0)
FROM supervisor_directives
WHERE company_tenant_id = ? AND updated_at >= ? AND updated_at <= ?`,
				rootTenantID, since, until,
			).Row().Scan(&out.HumanDirectivesCompleted, &out.AIDirectivesCompleted)
		} else {
			_ = r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(CASE WHEN status = 'completed' AND (target_kind = 'human' OR target_kind = '') THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN status = 'completed' AND target_kind IN ('ai_agent', 'ai_automation') THEN 1 ELSE 0 END), 0)
FROM supervisor_directives
WHERE target_dept_tenant_id IN ? AND updated_at >= ? AND updated_at <= ?`,
				tenantIDs, since, until,
			).Row().Scan(&out.HumanDirectivesCompleted, &out.AIDirectivesCompleted)
		}
	}

	// 5) Agent Autonomous Trajectories
	if r.hasTable("agent_trajectories") {
		_ = r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(CASE WHEN outcome = 'completed' THEN 1 ELSE 0 END), 0),
  COUNT(*)
FROM agent_trajectories
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ?`,
			tenantIDs, since, until,
		).Row().Scan(&out.AgentCompletedTurns, &out.AgentTotalTurns)
		if out.AgentTotalTurns > 0 {
			out.AutonomousCompletionRate = roundPct2(float64(out.AgentCompletedTurns) * 100.0 / float64(out.AgentTotalTurns))
		}
	}

	// 6) LLM Token & Cost Totals + Scene Breakdown
	if r.hasTable("llm_usage") {
		_ = r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(input_tokens + output_tokens), 0),
  COALESCE(SUM(estimated_cost_micros), 0)
FROM llm_usage
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ?`,
			tenantIDs, since, until,
		).Row().Scan(&out.TotalTokens, &out.TotalCostMicros)

		var scenes []OpsSceneCostRow
		if err := r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(NULLIF(scene, ''), 'unspecified') AS scene,
  COUNT(*) AS calls,
  COALESCE(SUM(input_tokens + output_tokens), 0) AS total_tokens,
  COALESCE(SUM(estimated_cost_micros), 0) AS estimated_cost_micros
FROM llm_usage
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ?
GROUP BY COALESCE(NULLIF(scene, ''), 'unspecified')
ORDER BY estimated_cost_micros DESC, total_tokens DESC`,
			tenantIDs, since, until,
		).Scan(&scenes).Error; err == nil && scenes != nil {
			out.SceneBreakdown = scenes
		}
	}

	out.TotalClosedTasks = out.DocApprovedOrPublished +
		out.WorkflowRunsCompleted +
		out.AutomationRunsSucceeded +
		out.HumanDirectivesCompleted +
		out.AIDirectivesCompleted +
		out.AgentCompletedTurns
	if out.TotalClosedTasks > 0 {
		out.AvgTokensPerClosedTask = out.TotalTokens / out.TotalClosedTasks
		out.AvgCostMicrosPerClosedTask = out.TotalCostMicros / out.TotalClosedTasks
	}
	return out, nil
}

// BlindSpots aggregates unanswered queries and thumbs-down feedback across tenantIDs.
// When includeQuestionClusters == false (e.g. DeptAdmin), question columns are NEVER selected.
func (r *OpsAnalyticsRepository) BlindSpots(
	ctx context.Context,
	tenantIDs []uint64,
	since, until time.Time,
	includeQuestionClusters bool,
	maskFn func(string) string,
) (*OpsBlindSpotSummary, error) {
	out := &OpsBlindSpotSummary{
		NoAnswerByReason:      []OpsReasonCount{},
		ThumbsDownByReason:    []OpsReasonCount{},
		ZeroHitDocs:           []OpsZeroHitDocBrief{},
		TopUnansweredClusters: []OpsUnansweredCluster{},
	}
	if len(tenantIDs) == 0 {
		return out, nil
	}
	if maskFn == nil {
		maskFn = func(s string) string { return s }
	}

	if r.hasTable("no_answer_records") {
		var reasons []OpsReasonCount
		if err := r.db.WithContext(ctx).Raw(`
SELECT COALESCE(NULLIF(reason, ''), 'no_results') AS reason, COUNT(*) AS count
FROM no_answer_records
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ?
GROUP BY COALESCE(NULLIF(reason, ''), 'no_results')
ORDER BY count DESC`,
			tenantIDs, since, until,
		).Scan(&reasons).Error; err == nil {
			for _, rc := range reasons {
				out.TotalNoAnswer += rc.Count
			}
			if reasons != nil {
				out.NoAnswerByReason = reasons
			}
		}

		// CompanyAdmin ONLY: cluster recent unanswered queries after PII masking & length truncation.
		if includeQuestionClusters && out.TotalNoAnswer > 0 {
			type qRow struct {
				Question  string
				Reason    string
				CreatedAt time.Time
			}
			var qRows []qRow
			if err := r.db.WithContext(ctx).Table("no_answer_records").
				Select("question, reason, created_at").
				Where("tenant_id IN ? AND created_at >= ? AND created_at <= ?", tenantIDs, since, until).
				Order("created_at DESC").
				Limit(1000).
				Scan(&qRows).Error; err == nil {
				type agg struct {
					masked     string
					count      int64
					reasonFreq map[string]int64
					lastSeen   time.Time
				}
				buckets := map[string]*agg{}
				for _, qr := range qRows {
					masked := strings.TrimSpace(maskFn(qr.Question))
					if masked == "" {
						continue
					}
					runes := []rune(masked)
					if len(runes) > 80 {
						masked = string(runes[:80]) + "…"
					}
					norm := strings.ToLower(strings.Join(strings.Fields(masked), " "))
					b, exists := buckets[norm]
					if !exists {
						b = &agg{
							masked:     masked,
							reasonFreq: map[string]int64{},
							lastSeen:   qr.CreatedAt,
						}
						buckets[norm] = b
					}
					b.count++
					rsn := qr.Reason
					if rsn == "" {
						rsn = "no_results"
					}
					b.reasonFreq[rsn]++
					if qr.CreatedAt.After(b.lastSeen) {
						b.lastSeen = qr.CreatedAt
					}
				}
				clusters := make([]OpsUnansweredCluster, 0, len(buckets))
				for _, b := range buckets {
					domReason := "no_results"
					var maxC int64
					for rsn, cnt := range b.reasonFreq {
						if cnt > maxC {
							maxC = cnt
							domReason = rsn
						}
					}
					clusters = append(clusters, OpsUnansweredCluster{
						QuestionMasked: b.masked,
						Count:          b.count,
						DominantReason: domReason,
						LastSeenAt:     b.lastSeen,
					})
				}
				sort.Slice(clusters, func(i, j int) bool {
					if clusters[i].Count != clusters[j].Count {
						return clusters[i].Count > clusters[j].Count
					}
					return clusters[i].LastSeenAt.After(clusters[j].LastSeenAt)
				})
				if len(clusters) > 15 {
					clusters = clusters[:15]
				}
				out.TopUnansweredClusters = clusters
			}
		}
	}

	if r.hasTable("message_feedback") {
		if err := r.db.WithContext(ctx).Raw(`
SELECT
  COUNT(*),
  COALESCE(SUM(CASE WHEN used_in_golden = ? THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN used_in_golden = ? THEN 1 ELSE 0 END), 0)
FROM message_feedback
WHERE tenant_id IN ? AND rating = 'down' AND created_at >= ? AND created_at <= ?`,
			false, true, tenantIDs, since, until,
		).Row().Scan(&out.TotalThumbsDown, &out.PendingThumbsDown, &out.PromotedFAQCount); err != nil {
			return nil, err
		}

		var fbReasons []OpsReasonCount
		if err := r.db.WithContext(ctx).Raw(`
SELECT COALESCE(NULLIF(reason, ''), 'unspecified') AS reason, COUNT(*) AS count
FROM message_feedback
WHERE tenant_id IN ? AND rating = 'down' AND created_at >= ? AND created_at <= ?
GROUP BY COALESCE(NULLIF(reason, ''), 'unspecified')
ORDER BY count DESC`,
			tenantIDs, since, until,
		).Scan(&fbReasons).Error; err == nil && fbReasons != nil {
			out.ThumbsDownByReason = fbReasons
		}
	}

	return out, nil
}

// CountNoAnswerByReasonMulti sums no_answer_records grouped by reason across multiple tenantIDs.
func (r *OpsAnalyticsRepository) CountNoAnswerByReasonMulti(
	ctx context.Context, tenantIDs []uint64, since time.Time,
) (map[string]int64, error) {
	out := map[string]int64{}
	if len(tenantIDs) == 0 || !r.hasTable("no_answer_records") {
		return out, nil
	}
	var rows []OpsReasonCount
	if err := r.db.WithContext(ctx).Raw(`
SELECT COALESCE(NULLIF(reason, ''), 'no_results') AS reason, COUNT(*) AS count
FROM no_answer_records
WHERE tenant_id IN ? AND created_at >= ?
GROUP BY COALESCE(NULLIF(reason, ''), 'no_results')`,
		tenantIDs, since,
	).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, rw := range rows {
		out[rw.Reason] = rw.Count
	}
	return out, nil
}

func (r *OpsAnalyticsRepository) isPostgres() bool {
	return r != nil && r.db != nil && r.db.Dialector != nil && r.db.Dialector.Name() == "postgres"
}

func (r *OpsAnalyticsRepository) hasTable(name string) bool {
	if r == nil || r.db == nil {
		return false
	}
	if _, ok := r.tableCache.Load(name); ok {
		return true
	}
	if r.db.Migrator().HasTable(name) {
		r.tableCache.Store(name, true)
		return true
	}
	return false
}

func roundPct2(v float64) float64 {
	return math.Round(v*100) / 100
}
