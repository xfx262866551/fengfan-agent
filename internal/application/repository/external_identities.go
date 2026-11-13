package repository

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// externalIdentityRepository implements interfaces.ExternalIdentityRepository
// (schema: migrations/versioned/000137_enterprise_kb_access.up.sql external_identities).
type externalIdentityRepository struct {
	db *gorm.DB
}

// NewExternalIdentityRepository constructs the GORM-backed implementation.
func NewExternalIdentityRepository(db *gorm.DB) interfaces.ExternalIdentityRepository {
	return &externalIdentityRepository{db: db}
}

// FindByExternalUserID resolves the mapping by the source system's userid.
func (r *externalIdentityRepository) FindByExternalUserID(
	ctx context.Context, source, externalUserID string,
) (*types.ExternalIdentity, error) {
	var identity types.ExternalIdentity
	err := r.db.WithContext(ctx).
		Where("source = ? AND external_user_id = ? AND deleted_at IS NULL", source, externalUserID).
		First(&identity).Error
	if err != nil {
		return nil, err
	}
	return &identity, nil
}

// FindByUnionID resolves by unionid (stable across dingtalk apps).
func (r *externalIdentityRepository) FindByUnionID(
	ctx context.Context, source, unionID string,
) (*types.ExternalIdentity, error) {
	var identity types.ExternalIdentity
	err := r.db.WithContext(ctx).
		Where("source = ? AND external_union_id = ? AND deleted_at IS NULL", source, unionID).
		First(&identity).Error
	if err != nil {
		return nil, err
	}
	return &identity, nil
}

// Create inserts a new mapping.
func (r *externalIdentityRepository) Create(ctx context.Context, identity *types.ExternalIdentity) error {
	return r.db.WithContext(ctx).Create(identity).Error
}
