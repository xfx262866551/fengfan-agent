package repository

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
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

// Create inserts a new mapping. Empty string PKs are not skipped by GORM
// (unlike auto-increment ints), so the ID is generated here.
func (r *externalIdentityRepository) Create(ctx context.Context, identity *types.ExternalIdentity) error {
	if identity == nil {
		return gorm.ErrInvalidData
	}
	if identity.ID == "" {
		identity.ID = uuid.NewString()
	}
	return r.db.WithContext(ctx).Create(identity).Error
}

// Upsert creates or updates the mapping for (source, external_user_id).
// Used by admin mapping import and SSO provisioning; a re-map overwrites the
// internal user and org node.
func (r *externalIdentityRepository) Upsert(ctx context.Context, identity *types.ExternalIdentity) error {
	if identity == nil || identity.Source == "" || identity.ExternalUserID == "" || identity.UserID == "" {
		return gorm.ErrInvalidData
	}
	var existing types.ExternalIdentity
	err := r.db.WithContext(ctx).
		Where("source = ? AND external_user_id = ? AND deleted_at IS NULL",
			identity.Source, identity.ExternalUserID).
		First(&existing).Error
	switch {
	case err == nil:
		updates := map[string]interface{}{
			"user_id":              identity.UserID,
			"external_union_id":    identity.ExternalUnionID,
			"org_node_external_id": identity.OrgNodeExternalID,
		}
		return r.db.WithContext(ctx).Model(&types.ExternalIdentity{}).
			Where("id = ?", existing.ID).Updates(updates).Error
	case err == gorm.ErrRecordNotFound:
		if identity.ID == "" {
			identity.ID = uuid.NewString()
		}
		return r.db.WithContext(ctx).Create(identity).Error
	default:
		return err
	}
}

// ListBySource lists mappings of one source, newest first.
func (r *externalIdentityRepository) ListBySource(
	ctx context.Context, source string, limit int,
) ([]*types.ExternalIdentity, error) {
	if limit <= 0 {
		limit = 200
	}
	var rows []*types.ExternalIdentity
	err := r.db.WithContext(ctx).
		Where("source = ? AND deleted_at IS NULL", source).
		Order("updated_at DESC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}
