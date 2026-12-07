package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const maxPromptVersionRunes = 64000

const (
	auditPromptVersionCreated   types.AuditAction = "prompt_version.created"
	auditPromptVersionActivated types.AuditAction = "prompt_version.activated"
	auditPromptVersionABUpdated types.AuditAction = "prompt_version.ab_updated"
)

// AgentServiceForPrompt is the narrow tenant-scoped store interface needed by S4.
type AgentServiceForPrompt interface {
	GetAgent(ctx context.Context, tenantID uint64, id string) (*types.CustomAgent, error)
	UpdateAgentFields(ctx context.Context, tenantID uint64, id string, fields map[string]interface{}) error
}

// AgentPromptVersionService manages immutable prompt versions and A/B traffic splitting
// with strict tenant, owner-or-admin, archive read-only, and audit trail guarantees.
type AgentPromptVersionService struct {
	repo        *repository.AgentPromptVersionRepository
	agentSvc    AgentServiceForPrompt
	auditSvc    interfaces.AuditLogService
	releaseGate PromptReleaseGate
}

// NewAgentPromptVersionService constructs the service.
func NewAgentPromptVersionService(
	repo *repository.AgentPromptVersionRepository,
	agentSvc AgentServiceForPrompt,
) *AgentPromptVersionService {
	return &AgentPromptVersionService{repo: repo, agentSvc: agentSvc}
}

// SetAuditService attaches enterprise audit logging for S4 prompt governance operations.
func (s *AgentPromptVersionService) SetAuditService(audit interfaces.AuditLogService) {
	if s != nil {
		s.auditSvc = audit
	}
}

// SetReleaseGate attaches the AgentOps pre-release evaluation gate (任务200/A107).
func (s *AgentPromptVersionService) SetReleaseGate(gate PromptReleaseGate) {
	if s != nil {
		s.releaseGate = gate
	}
}

// PreviewReleaseGate returns the current release-gate readiness verdict for (agentID, versionNumber).
func (s *AgentPromptVersionService) PreviewReleaseGate(
	ctx context.Context, tenantID uint64, agentID string, versionNumber int,
) (*ReleaseGateVerdict, error) {
	agent, err := s.loadAuthorizedAgent(ctx, tenantID, agentID)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.GetByVersion(ctx, tenantID, agentID, versionNumber); err != nil {
		if errors.Is(err, repository.ErrPromptVersionNotFound) {
			return nil, werrors.NewNotFoundError("prompt version not found")
		}
		return nil, err
	}
	activeVer := 0
	if agent.ActivePromptVersion != nil {
		activeVer = *agent.ActivePromptVersion
	}
	if s.releaseGate == nil {
		return &ReleaseGateVerdict{
			GateEnabled:   false,
			Mode:          ReleaseGateModeOff,
			Passed:        true,
			TargetKind:    ReleaseGateTargetAgentPrompt,
			TargetID:      agentID,
			TargetVersion: versionNumber,
		}, nil
	}
	return s.releaseGate.PreviewAgentPromptGate(ctx, tenantID, agentID, versionNumber, activeVer)
}

// loadAuthorizedAgent verifies the agent exists inside tenantID and enforces Task 171
// private visibility (a private agent is visible only to its creator or Admin/Owner).
func (s *AgentPromptVersionService) loadAuthorizedAgent(
	ctx context.Context, tenantID uint64, agentID string,
) (*types.CustomAgent, error) {
	if tenantID == 0 {
		return nil, ErrPromptAgentNotFound
	}
	agent, err := s.agentSvc.GetAgent(ctx, tenantID, agentID)
	if err != nil {
		return nil, err
	}
	if agent.Visibility == types.AgentVisibilityPrivate {
		caller := types.CallerFromContext(ctx)
		isAdmin := caller.Role == types.TenantRoleAdmin || caller.Role == types.TenantRoleOwner || types.IsSystemAdminFromContext(ctx)
		if !isAdmin && (caller.UserID == "" || caller.UserID != agent.CreatedBy) {
			return nil, ErrPromptAgentNotFound
		}
	}
	return agent, nil
}

// loadEditableAgent enforces P1-18: mutations on prompt versions / active pointer / A/B test
// require Agent owner or Admin/Owner (matching PUT /agents/:id) and reject archived read-only agents.
func (s *AgentPromptVersionService) loadEditableAgent(
	ctx context.Context, tenantID uint64, agentID string,
) (*types.CustomAgent, error) {
	agent, err := s.loadAuthorizedAgent(ctx, tenantID, agentID)
	if err != nil {
		return nil, err
	}
	if agent.Config.ArchivedReadOnly {
		return nil, werrors.NewForbiddenError("该智能体已归档为只读，无法修改提示词版本")
	}
	caller := types.CallerFromContext(ctx)
	actorID := caller.UserID
	if actorID == "" {
		actorID, _ = types.UserIDFromContext(ctx)
	}
	isAdmin := caller.Role == types.TenantRoleAdmin || caller.Role == types.TenantRoleOwner || types.IsSystemAdminFromContext(ctx)
	// Enforce owner-or-admin when caller role/identity is present in context.
	if !isAdmin && (caller.Role != "" || actorID != "") {
		if actorID == "" || agent.CreatedBy == "" || actorID != agent.CreatedBy {
			return nil, werrors.NewForbiddenError("仅智能体创建者或管理员可管理生产提示词版本与 A/B 实验")
		}
	}
	return agent, nil
}

// CreateVersion creates a new immutable prompt version with monotonic version_number and unique-conflict retry.
func (s *AgentPromptVersionService) CreateVersion(
	ctx context.Context, tenantID uint64, agentID, content, description, createdBy string,
) (*types.AgentPromptVersion, error) {
	if strings.TrimSpace(content) == "" {
		return nil, werrors.NewBadRequestError("prompt content cannot be empty")
	}
	if strings.ContainsRune(content, '\x00') {
		return nil, werrors.NewBadRequestError("prompt content contains invalid NUL control characters")
	}
	if utf8.RuneCountInString(content) > maxPromptVersionRunes {
		return nil, werrors.NewBadRequestError("prompt content exceeds maximum length (64000 characters)")
	}
	if isBuiltinAgentID(agentID) {
		return nil, ErrPromptBuiltinImmutable
	}
	if _, err := s.loadEditableAgent(ctx, tenantID, agentID); err != nil {
		return nil, err
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		latest, err := s.repo.GetLatestVersionNumber(ctx, tenantID, agentID)
		if err != nil {
			return nil, fmt.Errorf("get latest version: %w", err)
		}
		v := &types.AgentPromptVersion{
			AgentID:       agentID,
			TenantID:      tenantID,
			VersionNumber: latest + 1,
			Content:       content,
			Description:   strings.TrimSpace(description),
			CreatedBy:     createdBy,
		}
		if err := s.repo.Create(ctx, v); err != nil {
			lastErr = err
			errLower := strings.ToLower(err.Error())
			if strings.Contains(errLower, "unique") || strings.Contains(errLower, "duplicate") {
				continue
			}
			return nil, fmt.Errorf("create prompt version: %w", err)
		}
		s.emitAudit(ctx, tenantID, createdBy, auditPromptVersionCreated, agentID, map[string]any{
			"version_number": v.VersionNumber,
			"description":    v.Description,
		})
		return v, nil
	}
	return nil, werrors.NewConflictError(fmt.Sprintf("concurrent prompt version creation conflict: %v", lastErr))
}

// ListVersions lists all immutable versions for an agent in tenantID (newest first).
func (s *AgentPromptVersionService) ListVersions(
	ctx context.Context, tenantID uint64, agentID string,
) ([]*types.AgentPromptVersion, error) {
	if _, err := s.loadAuthorizedAgent(ctx, tenantID, agentID); err != nil {
		return nil, err
	}
	return s.repo.ListByAgent(ctx, tenantID, agentID)
}

// GetVersion retrieves one immutable prompt version in tenantID.
func (s *AgentPromptVersionService) GetVersion(
	ctx context.Context, tenantID uint64, agentID string, versionNumber int,
) (*types.AgentPromptVersion, error) {
	if _, err := s.loadAuthorizedAgent(ctx, tenantID, agentID); err != nil {
		return nil, err
	}
	return s.repo.GetByVersion(ctx, tenantID, agentID, versionNumber)
}

// SetActiveVersion switches the production active_prompt_version pointer for an agent
// and synchronizes Config.SystemPrompt. Rejects silent no-op switches while an A/B test is active (P1-19).
func (s *AgentPromptVersionService) SetActiveVersion(
	ctx context.Context, tenantID uint64, agentID string, versionNumber int,
) error {
	if isBuiltinAgentID(agentID) {
		return ErrPromptBuiltinImmutable
	}
	agent, err := s.loadEditableAgent(ctx, tenantID, agentID)
	if err != nil {
		return err
	}
	if agent.ABTestConfig != nil && agent.ABTestConfig.Control > 0 {
		return werrors.NewConflictError("当前智能体正在进行 A/B 实验，请先结束 A/B 实验后再切换生效版本")
	}
	ver, err := s.repo.GetByVersion(ctx, tenantID, agentID, versionNumber)
	if err != nil {
		if errors.Is(err, repository.ErrPromptVersionNotFound) {
			return werrors.NewNotFoundError("prompt version not found")
		}
		return err
	}
	if s.releaseGate != nil {
		activeVer := 0
		if agent.ActivePromptVersion != nil {
			activeVer = *agent.ActivePromptVersion
		}
		actorID := types.CallerFromContext(ctx).UserID
		if gErr := s.releaseGate.EnforceAgentPromptRelease(ctx, tenantID, actorID, agentID, versionNumber, activeVer); gErr != nil {
			return gErr
		}
	}
	updatedCfg := agent.Config
	updatedCfg.SystemPrompt = ver.Content
	if err := s.agentSvc.UpdateAgentFields(ctx, tenantID, agentID, map[string]interface{}{
		"active_prompt_version": versionNumber,
		"config":                updatedCfg,
	}); err != nil {
		return err
	}
	s.emitAudit(ctx, tenantID, "", auditPromptVersionActivated, agentID, map[string]any{
		"active_version": versionNumber,
	})
	return nil
}

// PromoteABWinner atomically validates the release gate FIRST (preserving the running A/B experiment if blocked),
// then clears ab_test_config and promotes promoteVersion to active_prompt_version in a single update.
func (s *AgentPromptVersionService) PromoteABWinner(
	ctx context.Context, tenantID uint64, agentID string, promoteVersion int,
) error {
	if isBuiltinAgentID(agentID) {
		return ErrPromptBuiltinImmutable
	}
	agent, err := s.loadEditableAgent(ctx, tenantID, agentID)
	if err != nil {
		return err
	}
	ver, err := s.repo.GetByVersion(ctx, tenantID, agentID, promoteVersion)
	if err != nil {
		if errors.Is(err, repository.ErrPromptVersionNotFound) {
			return werrors.NewNotFoundError("prompt version not found")
		}
		return err
	}
	if s.releaseGate != nil {
		baselineVer := 0
		if agent.ABTestConfig != nil && agent.ABTestConfig.Control > 0 {
			baselineVer = agent.ABTestConfig.Control
		} else if agent.ActivePromptVersion != nil {
			baselineVer = *agent.ActivePromptVersion
		}
		actorID := types.CallerFromContext(ctx).UserID
		if gErr := s.releaseGate.EnforceAgentPromptRelease(ctx, tenantID, actorID, agentID, promoteVersion, baselineVer); gErr != nil {
			return gErr
		}
	}
	updatedCfg := agent.Config
	updatedCfg.SystemPrompt = ver.Content
	if err := s.agentSvc.UpdateAgentFields(ctx, tenantID, agentID, map[string]interface{}{
		"ab_test_config":        nil,
		"active_prompt_version": promoteVersion,
		"config":                updatedCfg,
	}); err != nil {
		return err
	}
	s.emitAudit(ctx, tenantID, "", auditPromptVersionActivated, agentID, map[string]any{
		"active_version":   promoteVersion,
		"promoted_from_ab": true,
	})
	return nil
}

// GetActiveVersion returns the current active_prompt_version pointer (nil if unset).
func (s *AgentPromptVersionService) GetActiveVersion(
	ctx context.Context, tenantID uint64, agentID string,
) (*int, error) {
	agent, err := s.loadAuthorizedAgent(ctx, tenantID, agentID)
	if err != nil {
		return nil, err
	}
	return agent.ActivePromptVersion, nil
}

// SetABTest updates or clears the A/B split configuration for an agent in tenantID.
func (s *AgentPromptVersionService) SetABTest(
	ctx context.Context, tenantID uint64, agentID string, config *types.ABTestConfig,
) error {
	if isBuiltinAgentID(agentID) {
		return ErrPromptBuiltinImmutable
	}
	agentDef, err := s.loadEditableAgent(ctx, tenantID, agentID)
	if err != nil {
		return err
	}
	if config != nil {
		if config.Control <= 0 || config.Variant <= 0 {
			return werrors.NewBadRequestError("control and variant version numbers must be positive")
		}
		if config.Control == config.Variant {
			return werrors.NewBadRequestError("control and variant versions must be distinct")
		}
		if _, err := s.repo.GetByVersion(ctx, tenantID, agentID, config.Control); err != nil {
			return werrors.NewBadRequestError("control version not found")
		}
		if _, err := s.repo.GetByVersion(ctx, tenantID, agentID, config.Variant); err != nil {
			return werrors.NewBadRequestError("variant version not found")
		}
		if config.Split <= 0 || config.Split > 0.5 {
			return werrors.NewBadRequestError("A/B experiment split must be > 0 and <= 0.5 (use promote_version or SetActiveVersion for 100% full production release)")
		}
		// PROD-P0-09 / P1-7: Enforce AgentOps release gate on A/B variant (and non-active control)
		// before routing live traffic when enterprise.eval_release_gate is enabled.
		if s.releaseGate != nil {
			actorID := types.CallerFromContext(ctx).UserID
			activeVer := 0
			if agentDef != nil && agentDef.ActivePromptVersion != nil {
				activeVer = *agentDef.ActivePromptVersion
			}
			if gateErr := s.releaseGate.EnforceAgentPromptRelease(ctx, tenantID, actorID, agentID, config.Variant, activeVer); gateErr != nil {
				return gateErr
			}
			if config.Control != activeVer {
				if gateErr := s.releaseGate.EnforceAgentPromptRelease(ctx, tenantID, actorID, agentID, config.Control, activeVer); gateErr != nil {
					return gateErr
				}
			}
		}
	}
	var configVal interface{}
	if config != nil {
		configVal = *config
	}
	if err := s.agentSvc.UpdateAgentFields(ctx, tenantID, agentID, map[string]interface{}{
		"ab_test_config": configVal,
	}); err != nil {
		return err
	}
	details := map[string]any{"enabled": config != nil}
	if config != nil {
		details["control"] = config.Control
		details["variant"] = config.Variant
		details["split"] = config.Split
	}
	s.emitAudit(ctx, tenantID, "", auditPromptVersionABUpdated, agentID, details)
	return nil
}

// GetABTest returns the active A/B test configuration for an agent in tenantID (nil if off).
func (s *AgentPromptVersionService) GetABTest(
	ctx context.Context, tenantID uint64, agentID string,
) (*types.ABTestConfig, error) {
	agent, err := s.loadAuthorizedAgent(ctx, tenantID, agentID)
	if err != nil {
		return nil, err
	}
	if agent.ABTestConfig == nil || (agent.ABTestConfig.Control == 0 && agent.ABTestConfig.Variant == 0) {
		return nil, nil
	}
	cp := *agent.ABTestConfig
	return &cp, nil
}

// ResolvePromptForSession is the chat pipeline hook (S4-A4/A5/A7).
// Uses agentTenantID (the owning tenant of customAgent, supporting shared agents too)
// to select the A/B variant or active prompt version deterministically by sessionID.
// Returns ("", "", 0, nil) when no prompt version is configured.
func (s *AgentPromptVersionService) ResolvePromptForSession(
	ctx context.Context, agentTenantID uint64, agentID, sessionID string,
) (content string, variantLabel string, versionNumber int, err error) {
	if agentTenantID == 0 || isBuiltinAgentID(agentID) {
		return "", "", 0, nil
	}
	agent, err := s.agentSvc.GetAgent(ctx, agentTenantID, agentID)
	if err != nil {
		return "", "", 0, err
	}

	// 1. Active A/B split configuration takes precedence over static active version.
	if agent.ABTestConfig != nil && agent.ABTestConfig.Control > 0 {
		selectedVersion, label := agent.ABTestConfig.ResolvePromptVariant(sessionID)
		v, vErr := s.repo.GetByVersion(ctx, agentTenantID, agentID, selectedVersion)
		if vErr != nil {
			logger.Warnf(ctx, "S4: AB test version %d not found for agent %s (tenant=%d), falling back",
				selectedVersion, agentID, agentTenantID)
		} else {
			return v.Content, label, v.VersionNumber, nil
		}
	}

	// 2. Active production version pointer.
	if agent.ActivePromptVersion != nil && *agent.ActivePromptVersion > 0 {
		v, vErr := s.repo.GetByVersion(ctx, agentTenantID, agentID, *agent.ActivePromptVersion)
		if vErr != nil {
			logger.Warnf(ctx, "S4: active version %d not found for agent %s (tenant=%d), falling back",
				*agent.ActivePromptVersion, agentID, agentTenantID)
		} else {
			return v.Content, "active", v.VersionNumber, nil
		}
	}

	return "", "", 0, nil
}

func (s *AgentPromptVersionService) emitAudit(
	ctx context.Context, tenantID uint64, explicitActor string, action types.AuditAction, agentID string, details map[string]any,
) {
	if s.auditSvc == nil {
		return
	}
	caller := types.CallerFromContext(ctx)
	actorID := strings.TrimSpace(explicitActor)
	if actorID == "" {
		actorID = caller.UserID
	}
	if actorID == "" {
		actorID, _ = types.UserIDFromContext(ctx)
	}
	var raw types.JSON
	if len(details) > 0 {
		if b, err := json.Marshal(details); err == nil {
			raw = types.JSON(b)
		}
	}
	_ = s.auditSvc.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		ActorRole:   string(caller.Role),
		Action:      action,
		TargetType:  "custom_agent",
		TargetID:    agentID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     raw,
	})
}
