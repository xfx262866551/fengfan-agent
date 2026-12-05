package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func isBuiltinAgentID(id string) bool {
	trimmed := strings.TrimSpace(id)
	return types.IsBuiltinAgentID(trimmed) || strings.HasPrefix(trimmed, "builtin-")
}

// ErrPromptAgentNotFound indicates the target custom agent does not exist in the caller's tenant.
var ErrPromptAgentNotFound = errors.New("agent not found")

// ErrPromptBuiltinImmutable indicates built-in agents cannot have prompt versions modified.
var ErrPromptBuiltinImmutable = errors.New("built-in agents do not support custom prompt versions")

// dbAgentPromptStore implements AgentServiceForPrompt directly over *gorm.DB with
// mandatory tenant isolation and Task 171 private-agent visibility enforcement.
type dbAgentPromptStore struct {
	db *gorm.DB
}

// NewDBAgentPromptStore constructs a tenant-isolated AgentServiceForPrompt store.
func NewDBAgentPromptStore(db *gorm.DB) AgentServiceForPrompt {
	return &dbAgentPromptStore{db: db}
}

// GetAgent fetches a custom agent strictly scoped to tenantID.
func (s *dbAgentPromptStore) GetAgent(
	ctx context.Context, tenantID uint64, id string,
) (*types.CustomAgent, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("agent prompt store not initialized")
	}
	if tenantID == 0 {
		return nil, ErrPromptAgentNotFound
	}
	var agent types.CustomAgent
	err := s.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ? AND deleted_at IS NULL", id, tenantID).
		First(&agent).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPromptAgentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get agent %s: %w", id, err)
	}
	return &agent, nil
}

// UpdateAgentFields updates S4 prompt version / AB test columns strictly within tenantID.
func (s *dbAgentPromptStore) UpdateAgentFields(
	ctx context.Context, tenantID uint64, id string, fields map[string]interface{},
) error {
	if s == nil || s.db == nil {
		return errors.New("agent prompt store not initialized")
	}
	if tenantID == 0 {
		return ErrPromptAgentNotFound
	}
	if isBuiltinAgentID(id) {
		return ErrPromptBuiltinImmutable
	}
	result := s.db.WithContext(ctx).
		Model(&types.CustomAgent{}).
		Where("id = ? AND tenant_id = ? AND deleted_at IS NULL", id, tenantID).
		Updates(fields)
	if result.Error != nil {
		return fmt.Errorf("update agent %s: %w", id, result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrPromptAgentNotFound
	}
	return nil
}
