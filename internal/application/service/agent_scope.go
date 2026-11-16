package service

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// A35 / PRD 7.2-35：agent 可检索范围由权限计算。
//
// The read decision itself stays in one place: the wire-time enterprise tier
// gate (access.EnterpriseGates.CheckReadableForKB), which already composes
// same-tenant access, organization shares, approved grants, personal-tier
// ownership and the sensitive-tier agreement switch. This file only exposes
// that gate to the two agent entry points and resolves the rollout switch.
//
// Unwired (nil switch / nil gate) keeps the previous behaviour: tests and
// deployments that never ran WireEnterpriseTierGate are unaffected.

// agentScopeByPermissionEnabled reports the A35 switch value for this request.
func (s *knowledgeBaseService) agentScopeByPermissionEnabled(ctx context.Context) bool {
	if s == nil || s.enterpriseAgentScopeByPermission == nil {
		return false
	}
	return s.enterpriseAgentScopeByPermission(ctx)
}

// SetEnterpriseAgentScopeByPermission injects the switch resolver.
func (s *knowledgeBaseService) SetEnterpriseAgentScopeByPermission(fn func(context.Context) bool) {
	s.enterpriseAgentScopeByPermission = fn
}

// SetKBAccessRequestRepository injects the approved-grant enumerator.
func (s *knowledgeBaseService) SetKBAccessRequestRepository(repo interfaces.KBAccessRequestRepository) {
	s.kbAccessRequests = repo
}

// checkReadableForCaller forwards the enterprise tier gate to same-package
// callers. checked=false means no gate is wired, so the caller keeps its
// legacy permission check.
func (s *knowledgeBaseService) checkReadableForCaller(
	ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole,
) (allowed, checked bool, err error) {
	if s == nil || s.enterpriseTierGate == nil {
		return false, false, nil
	}
	allowed, err = s.enterpriseTierGate.CheckReadableForKB(ctx, kbID, kbTenantID, required)
	return allowed, true, err
}

// approvedKBGrantIDs returns the KB IDs for which the user holds an approved,
// non-expired access grant. Used only to widen agent "all" mode; every ID is
// still re-checked through the tier gate before it reaches a search target.
func (s *knowledgeBaseService) approvedKBGrantIDs(ctx context.Context, userID string) []string {
	if s == nil || s.kbAccessRequests == nil || userID == "" {
		return nil
	}
	rows, err := s.kbAccessRequests.ListByRequester(ctx, userID)
	if err != nil {
		logger.Warnf(ctx, "Failed to list approved KB grants for user %s: %v", userID, err)
		return nil
	}
	now := time.Now()
	seen := make(map[string]bool, len(rows))
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row == nil || row.KnowledgeBaseID == "" || row.RequesterUserID != userID {
			continue
		}
		if types.KBAccessRequestStatus(row.Status) != types.KBAccessRequestApproved {
			continue
		}
		if row.ExpiresAt != nil && !row.ExpiresAt.After(now) {
			continue
		}
		if seen[row.KnowledgeBaseID] {
			continue
		}
		seen[row.KnowledgeBaseID] = true
		ids = append(ids, row.KnowledgeBaseID)
	}
	return ids
}

// WireEnterpriseAgentScope wires the A35 switch to system settings. settings
// nil keeps the switch enabled (the production default), so a partially wired
// container still delivers the required behaviour.
func WireEnterpriseAgentScope(
	svc interfaces.KnowledgeBaseService, settings interfaces.SystemSettingService,
) {
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	if settings == nil {
		kbs.SetEnterpriseAgentScopeByPermission(func(context.Context) bool { return true })
		return
	}
	kbs.SetEnterpriseAgentScopeByPermission(func(ctx context.Context) bool {
		return settings.GetBool(ctx,
			"enterprise.agent_scope_by_permission",
			"ENTERPRISE_AGENT_SCOPE_BY_PERMISSION", true)
	})
}

// agentScopeKBService is the narrow same-package view of knowledgeBaseService
// used by sessionService/agentService. Keeping it an assertion (not a public
// interface method) avoids breaking every KnowledgeBaseService fake.
type agentScopeKBService interface {
	agentScopeByPermissionEnabled(context.Context) bool
	checkReadableForCaller(context.Context, string, uint64, types.OrgMemberRole) (bool, bool, error)
	approvedKBGrantIDs(context.Context, string) []string
}

// agentScopeEnabled reports whether A35's permission-computed scope is active
// for this request. Unknown service implementations keep legacy behaviour.
func agentScopeEnabled(ctx context.Context, svc interfaces.KnowledgeBaseService) bool {
	checker, ok := svc.(agentScopeKBService)
	return ok && checker.agentScopeByPermissionEnabled(ctx)
}

// checkAgentScopeKBReadable runs the tier gate for one KB when A35 is active.
// checked=false means the caller should fall back to its legacy check.
func checkAgentScopeKBReadable(
	ctx context.Context, svc interfaces.KnowledgeBaseService, kbID string, kbTenantID uint64,
) (allowed, checked bool) {
	if !agentScopeEnabled(ctx, svc) {
		return false, false
	}
	return checkAgentScopeKBReadableEnabled(ctx, svc, kbID, kbTenantID)
}

// checkAgentScopeKBReadableEnabled is the per-KB form for callers that already
// resolved the switch once for this request.
func checkAgentScopeKBReadableEnabled(
	ctx context.Context, svc interfaces.KnowledgeBaseService, kbID string, kbTenantID uint64,
) (allowed, checked bool) {
	checker, ok := svc.(agentScopeKBService)
	if !ok {
		return false, false
	}
	allowed, checked, err := checker.checkReadableForCaller(ctx, kbID, kbTenantID, types.OrgRoleViewer)
	if err != nil {
		logger.Warnf(ctx, "Agent scope: tier check failed for kb %s: %v", kbID, err)
		return false, true
	}
	return allowed, checked
}

// agentScopeApprovedGrantIDs returns approved-grant KBs for agent "all" mode
// when A35 is active.
func agentScopeApprovedGrantIDs(
	ctx context.Context, svc interfaces.KnowledgeBaseService, userID string,
) []string {
	if !agentScopeEnabled(ctx, svc) {
		return nil
	}
	checker, ok := svc.(agentScopeKBService)
	if !ok {
		return nil
	}
	return checker.approvedKBGrantIDs(ctx, userID)
}
