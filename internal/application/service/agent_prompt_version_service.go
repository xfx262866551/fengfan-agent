package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// AgentServiceForPrompt is the narrow tenant-scoped store interface needed by S4.
type AgentServiceForPrompt interface {
	GetAgent(ctx context.Context, tenantID uint64, id string) (*types.CustomAgent, error)
	UpdateAgentFields(ctx context.Context, tenantID uint64, id string, fields map[string]interface{}) error
}

// AgentPromptVersionService manages immutable prompt versions and A/B traffic splitting
// with strict tenant and private-agent visibility isolation.
type AgentPromptVersionService struct {
	repo     *repository.AgentPromptVersionRepository
	agentSvc AgentServiceForPrompt
}

// NewAgentPromptVersionService constructs the service.
func NewAgentPromptVersionService(
	repo *repository.AgentPromptVersionRepository,
	agentSvc AgentServiceForPrompt,
) *AgentPromptVersionService {
	return &AgentPromptVersionService{repo: repo, agentSvc: agentSvc}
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
		isAdmin := caller.Role == types.TenantRoleAdmin || caller.Role == types.TenantRoleOwner
		if !isAdmin && (caller.UserID == "" || caller.UserID != agent.CreatedBy) {
			// Return not found to avoid leaking existence of another user's private agent.
			return nil, ErrPromptAgentNotFound
		}
	}
	return agent, nil
}

// CreateVersion creates a new immutable prompt version with monotonic version_number.
func (s *AgentPromptVersionService) CreateVersion(
	ctx context.Context, tenantID uint64, agentID, content, description, createdBy string,
) (*types.AgentPromptVersion, error) {
	if strings.TrimSpace(content) == "" {
		return nil, werrors.NewBadRequestError("prompt content cannot be empty")
	}
	if isBuiltinAgentID(agentID) {
		return nil, ErrPromptBuiltinImmutable
	}
	if _, err := s.loadAuthorizedAgent(ctx, tenantID, agentID); err != nil {
		return nil, err
	}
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
		return nil, fmt.Errorf("create prompt version: %w", err)
	}
	return v, nil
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

// SetActiveVersion switches the production active_prompt_version pointer for an agent.
func (s *AgentPromptVersionService) SetActiveVersion(
	ctx context.Context, tenantID uint64, agentID string, versionNumber int,
) error {
	if isBuiltinAgentID(agentID) {
		return ErrPromptBuiltinImmutable
	}
	if _, err := s.loadAuthorizedAgent(ctx, tenantID, agentID); err != nil {
		return err
	}
	if _, err := s.repo.GetByVersion(ctx, tenantID, agentID, versionNumber); err != nil {
		if errors.Is(err, repository.ErrPromptVersionNotFound) {
			return werrors.NewNotFoundError("prompt version not found")
		}
		return err
	}
	return s.agentSvc.UpdateAgentFields(ctx, tenantID, agentID, map[string]interface{}{
		"active_prompt_version": versionNumber,
	})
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
	if _, err := s.loadAuthorizedAgent(ctx, tenantID, agentID); err != nil {
		return err
	}
	if config != nil {
		if config.Control <= 0 || config.Variant <= 0 {
			return werrors.NewBadRequestError("control and variant version numbers must be positive")
		}
		if _, err := s.repo.GetByVersion(ctx, tenantID, agentID, config.Control); err != nil {
			return werrors.NewBadRequestError("control version not found")
		}
		if _, err := s.repo.GetByVersion(ctx, tenantID, agentID, config.Variant); err != nil {
			return werrors.NewBadRequestError("variant version not found")
		}
		if config.Split < 0 || config.Split > 1 {
			return werrors.NewBadRequestError("split must be between 0.0 and 1.0")
		}
	}
	var configVal interface{}
	if config != nil {
		configVal = *config
	}
	return s.agentSvc.UpdateAgentFields(ctx, tenantID, agentID, map[string]interface{}{
		"ab_test_config": configVal,
	})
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
