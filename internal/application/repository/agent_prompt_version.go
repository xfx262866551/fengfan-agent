package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// ErrPromptVersionNotFound indicates a prompt version does not exist in the caller's tenant.
var ErrPromptVersionNotFound = errors.New("prompt version not found")

// AgentPromptVersionRepository manages tenant-isolated agent prompt version CRUD.
type AgentPromptVersionRepository struct {
	db *gorm.DB
}

// NewAgentPromptVersionRepository constructs the repository.
func NewAgentPromptVersionRepository(db *gorm.DB) *AgentPromptVersionRepository {
	return &AgentPromptVersionRepository{db: db}
}

// Create inserts a new immutable prompt version.
func (r *AgentPromptVersionRepository) Create(ctx context.Context, v *types.AgentPromptVersion) error {
	return r.db.WithContext(ctx).Create(v).Error
}

// ListByAgent returns all versions for an agent strictly scoped to tenantID, newest first.
func (r *AgentPromptVersionRepository) ListByAgent(
	ctx context.Context, tenantID uint64, agentID string,
) ([]*types.AgentPromptVersion, error) {
	var versions []*types.AgentPromptVersion
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).
		Order("version_number DESC").
		Find(&versions).Error
	return versions, err
}

// GetByVersion returns a specific prompt version strictly scoped to tenantID.
func (r *AgentPromptVersionRepository) GetByVersion(
	ctx context.Context, tenantID uint64, agentID string, versionNumber int,
) (*types.AgentPromptVersion, error) {
	var v types.AgentPromptVersion
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND agent_id = ? AND version_number = ?", tenantID, agentID, versionNumber).
		First(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPromptVersionNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// GetLatestVersionNumber returns the highest version number for an agent in tenantID, or 0 if none.
func (r *AgentPromptVersionRepository) GetLatestVersionNumber(
	ctx context.Context, tenantID uint64, agentID string,
) (int, error) {
	var maxVersion *int
	err := r.db.WithContext(ctx).
		Model(&types.AgentPromptVersion{}).
		Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).
		Select("MAX(version_number)").
		Scan(&maxVersion).Error
	if err != nil {
		return 0, err
	}
	if maxVersion == nil {
		return 0, nil
	}
	return *maxVersion, nil
}
