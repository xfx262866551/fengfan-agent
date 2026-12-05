package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/agent"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ErrOpsInvalidTimelineQuery indicates none of session_id, request_id, or workflow_run_id was provided.
var ErrOpsInvalidTimelineQuery = errors.New("operation trace: at least one of session_id, request_id, or workflow_run_id is required")

// SetAnalyticsRepository attaches cross-table AgentOps analytics queries (任务201-202 / A108-A109).
func (s *OpsService) SetAnalyticsRepository(r *repository.OpsAnalyticsRepository) {
	if s != nil {
		s.analytics = r
	}
}

// SetKnowledgeQualityRepository attaches zero-hit KB document inspection for the blind-spot dashboard.
func (s *OpsService) SetKnowledgeQualityRepository(q interfaces.KnowledgeQualityRepository) {
	if s != nil {
		s.quality = q
	}
}

// SetAuditService attaches RBAC denial audit logging for cross-department trace/ops probes.
func (s *OpsService) SetAuditService(a interfaces.AuditLogService) {
	if s != nil {
		s.audit = a
	}
}

// EmitAccessDeniedAudit records an rbac.access_denied audit entry when an unauthorized caller probes ops endpoints.
func (s *OpsService) EmitAccessDeniedAudit(ctx context.Context, targetType, targetID string) {
	if s == nil || s.audit == nil {
		return
	}
	caller := types.CallerFromContext(ctx)
	details, _ := json.Marshal(map[string]any{
		"surface": "operations",
		"target":  targetType,
	})
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    caller.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      "rbac.access_denied",
		TargetType:  targetType,
		TargetID:    targetID,
		Outcome:     types.AuditOutcomeDenied,
		Details:     types.JSON(details),
	})
}

func (s *OpsService) effectiveScopeTenants(scope *OpsScope, departmentTenantID uint64) ([]uint64, error) {
	if scope == nil || len(scope.TenantIDs) == 0 {
		return nil, ErrOpsForbidden
	}
	if departmentTenantID > 0 {
		if err := s.RequireDepartmentAccess(scope, departmentTenantID); err != nil {
			return nil, err
		}
		return []uint64{departmentTenantID}, nil
	}
	return scope.TenantIDs, nil
}

// Traces lists recent cross-table execution traces within the caller's authorized scope (任务201/A108).
func (s *OpsService) Traces(
	ctx context.Context,
	scope *OpsScope,
	departmentTenantID uint64,
	filter repository.OpsTraceFilter,
) ([]repository.OpsTraceListItem, error) {
	targetTenants, err := s.effectiveScopeTenants(scope, departmentTenantID)
	if err != nil {
		return nil, err
	}
	if s.analytics == nil {
		return []repository.OpsTraceListItem{}, nil
	}
	return s.analytics.ListTraces(ctx, targetTenants, filter)
}

// TraceTimeline builds the privacy-redacted 4-table troubleshooting timeline for a session/request/workflow_run (任务201/A108).
func (s *OpsService) TraceTimeline(
	ctx context.Context,
	scope *OpsScope,
	q repository.OpsTimelineQuery,
) (*repository.OpsTraceTimeline, error) {
	if scope == nil || len(scope.TenantIDs) == 0 {
		return nil, ErrOpsForbidden
	}
	q.SessionID = strings.TrimSpace(q.SessionID)
	q.RequestID = strings.TrimSpace(q.RequestID)
	q.WorkflowRunID = strings.TrimSpace(q.WorkflowRunID)
	if q.SessionID == "" && q.RequestID == "" && q.WorkflowRunID == "" {
		return nil, ErrOpsInvalidTimelineQuery
	}
	if s.analytics == nil {
		return &repository.OpsTraceTimeline{Events: []repository.OpsTimelineEvent{}}, nil
	}
	outOfScope, err := s.analytics.CheckTraceOutOfScope(ctx, scope.TenantIDs, q)
	if err != nil {
		return nil, err
	}
	if outOfScope {
		return nil, ErrOpsForbidden
	}
	return s.analytics.GetTraceTimeline(ctx, scope.TenantIDs, q, sanitizeOpsTimelineError)
}

// Outcomes aggregates real closed-loop business task outcomes and unit economics within [since, until] (任务202/A109).
func (s *OpsService) Outcomes(
	ctx context.Context,
	scope *OpsScope,
	departmentTenantID uint64,
	since, until time.Time,
) (*repository.OpsOutcomeSummary, error) {
	targetTenants, err := s.effectiveScopeTenants(scope, departmentTenantID)
	if err != nil {
		return nil, err
	}
	if s.analytics == nil {
		return &repository.OpsOutcomeSummary{SceneBreakdown: []repository.OpsSceneCostRow{}}, nil
	}
	var rootID uint64
	if s.tenants != nil {
		if root, rErr := s.tenants.GetCompanyRootTenant(ctx); rErr == nil && root != nil {
			rootID = root.ID
		}
	}
	fullCompany := scope.IsCompanyAdmin && departmentTenantID == 0
	return s.analytics.Outcomes(ctx, targetTenants, rootID, fullCompany, since, until)
}

// BlindSpots aggregates unanswered queries, thumbs-down feedback, and non-personal zero-hit KB docs (任务202/A109).
// Enforces role privacy: DeptAdmin NEVER receives unanswered question clusters (only counts & doc titles).
func (s *OpsService) BlindSpots(
	ctx context.Context,
	scope *OpsScope,
	departmentTenantID uint64,
	since, until time.Time,
) (*repository.OpsBlindSpotSummary, error) {
	targetTenants, err := s.effectiveScopeTenants(scope, departmentTenantID)
	if err != nil {
		return nil, err
	}
	if s.analytics == nil {
		return &repository.OpsBlindSpotSummary{
			NoAnswerByReason:      []repository.OpsReasonCount{},
			ThumbsDownByReason:    []repository.OpsReasonCount{},
			ZeroHitDocs:           []repository.OpsZeroHitDocBrief{},
			TopUnansweredClusters: []repository.OpsUnansweredCluster{},
		}, nil
	}
	includeQuestions := scope.IsCompanyAdmin
	res, err := s.analytics.BlindSpots(ctx, targetTenants, since, until, includeQuestions, agent.MaskSensitiveOutput)
	if err != nil {
		return nil, err
	}
	if s.quality != nil {
		if docs, dErr := s.quality.ZeroHitDocs(ctx, targetTenants, since, 0, 200); dErr == nil {
			res.ZeroHitDocCount = int64(len(docs))
			capLen := len(docs)
			if capLen > 20 {
				capLen = 20
			}
			briefs := make([]repository.OpsZeroHitDocBrief, 0, capLen)
			for i := 0; i < capLen; i++ {
				d := docs[i]
				if d == nil {
					continue
				}
				briefs = append(briefs, repository.OpsZeroHitDocBrief{
					KnowledgeID:     d.KnowledgeID,
					Title:           d.Title,
					KnowledgeBaseID: d.KnowledgeBaseID,
					TenantID:        d.TenantID,
					HitCount:        d.HitCount,
					CreatedAt:       d.CreatedAt,
					ExpiresAt:       d.ExpiresAt,
				})
			}
			res.ZeroHitDocs = briefs
		}
	}
	if !scope.IsCompanyAdmin {
		res.TopUnansweredClusters = []repository.OpsUnansweredCluster{}
	}
	return res, nil
}

// CountNoAnswerByScope aggregates no_answer_records:
//   - when targetTenantID is the company root tenant and caller is CompanyAdmin, rolls up all scope.TenantIDs;
//   - when targetTenantID is a specific child department, scopes strictly to [targetTenantID] so per-department stats match Token totals 1-to-1.
func (s *OpsService) CountNoAnswerByScope(
	ctx context.Context, caller *types.Caller, targetTenantID uint64, since time.Time,
) (map[string]int64, bool, error) {
	if s == nil || s.analytics == nil {
		return nil, false, nil
	}
	scope, err := s.ResolveScope(ctx, caller)
	if err != nil || scope == nil || len(scope.TenantIDs) == 0 {
		if targetTenantID > 0 {
			m, cErr := s.analytics.CountNoAnswerByReasonMulti(ctx, []uint64{targetTenantID}, since)
			return m, true, cErr
		}
		return nil, false, nil
	}
	var rootID uint64
	if s.tenants != nil {
		if root, rErr := s.tenants.GetCompanyRootTenant(ctx); rErr == nil && root != nil {
			rootID = root.ID
		}
	}
	if scope.IsCompanyAdmin && (targetTenantID == 0 || (rootID > 0 && targetTenantID == rootID)) {
		m, cErr := s.analytics.CountNoAnswerByReasonMulti(ctx, scope.TenantIDs, since)
		return m, true, cErr
	}
	if targetTenantID > 0 {
		if err := s.RequireDepartmentAccess(scope, targetTenantID); err != nil {
			return nil, true, err
		}
		m, cErr := s.analytics.CountNoAnswerByReasonMulti(ctx, []uint64{targetTenantID}, since)
		return m, true, cErr
	}
	m, cErr := s.analytics.CountNoAnswerByReasonMulti(ctx, scope.TenantIDs, since)
	return m, true, cErr
}

func sanitizeOpsTimelineError(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	masked := agent.MaskSensitiveOutput(SanitizeHealthError(trimmed))
	runes := []rune(masked)
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return string(runes)
}
