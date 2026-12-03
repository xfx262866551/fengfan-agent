package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrExternalIdentityConflict indicates a 1-to-1 binding conflict inside repository Upsert.
var ErrExternalIdentityConflict = errors.New("external identity binding conflict")

// externalIdentityRepository implements interfaces.ExternalIdentityRepository
// (schema: migrations/versioned/000137_enterprise_kb_access.up.sql external_identities,
// 000163_external_identity_union_unique.up.sql).
type externalIdentityRepository struct {
	db *gorm.DB
}

// NewExternalIdentityRepository constructs the GORM-backed implementation.
func NewExternalIdentityRepository(db *gorm.DB) interfaces.ExternalIdentityRepository {
	return &externalIdentityRepository{db: db}
}

// FindByID resolves an active mapping by its primary key.
func (r *externalIdentityRepository) FindByID(
	ctx context.Context, id string,
) (*types.ExternalIdentity, error) {
	if strings.TrimSpace(id) == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var identity types.ExternalIdentity
	err := r.db.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", id).
		First(&identity).Error
	if err != nil {
		return nil, err
	}
	return &identity, nil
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
	if strings.TrimSpace(unionID) == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var identity types.ExternalIdentity
	err := r.db.WithContext(ctx).
		Where("source = ? AND external_union_id = ? AND deleted_at IS NULL", source, unionID).
		First(&identity).Error
	if err != nil {
		return nil, err
	}
	return &identity, nil
}

// FindByUserAndSource resolves an active mapping for a platform user on a specific channel source.
func (r *externalIdentityRepository) FindByUserAndSource(
	ctx context.Context, userID, source string,
) (*types.ExternalIdentity, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(source) == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var identity types.ExternalIdentity
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND source = ? AND deleted_at IS NULL", userID, source).
		First(&identity).Error
	if err != nil {
		return nil, err
	}
	return &identity, nil
}

// ListByUser returns all active external identity mappings for one platform user.
func (r *externalIdentityRepository) ListByUser(
	ctx context.Context, userID string,
) ([]*types.ExternalIdentity, error) {
	var rows []*types.ExternalIdentity
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND deleted_at IS NULL", userID).
		Order("created_at ASC, id ASC").
		Find(&rows).Error
	return rows, err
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

// Upsert creates or idempotently refreshes the mapping for (source, external_user_id).
// Enforces strict 1-to-1 ownership: never overwrites user_id or a conflicting union_id.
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
		if existing.UserID != identity.UserID {
			return ErrExternalIdentityConflict
		}
		if identity.ExternalUnionID != "" && existing.ExternalUnionID != "" &&
			existing.ExternalUnionID != identity.ExternalUnionID {
			return ErrExternalIdentityConflict
		}
		unionID := existing.ExternalUnionID
		if identity.ExternalUnionID != "" {
			unionID = identity.ExternalUnionID
		}
		orgNodeID := existing.OrgNodeExternalID
		if identity.OrgNodeExternalID != "" {
			orgNodeID = identity.OrgNodeExternalID
		}
		now := time.Now().UTC()
		updates := map[string]interface{}{
			"external_union_id":    unionID,
			"org_node_external_id": orgNodeID,
			"updated_at":           now,
		}
		if identity.SyncedAt != nil {
			updates["synced_at"] = identity.SyncedAt
		}
		if err := r.db.WithContext(ctx).Model(&types.ExternalIdentity{}).
			Where("id = ? AND deleted_at IS NULL", existing.ID).Updates(updates).Error; err != nil {
			return err
		}
		identity.ID = existing.ID
		identity.ExternalUnionID = unionID
		identity.OrgNodeExternalID = orgNodeID
		identity.CreatedAt = existing.CreatedAt
		identity.UpdatedAt = now
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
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

// DeleteByID soft-deletes one active external identity mapping by primary key.
func (r *externalIdentityRepository) DeleteByID(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return gorm.ErrRecordNotFound
	}
	res := r.db.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", id).
		Delete(&types.ExternalIdentity{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// DeleteByUserAndSource soft-deletes the caller's active binding on one channel source.
func (r *externalIdentityRepository) DeleteByUserAndSource(
	ctx context.Context, userID, source string,
) (int64, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(source) == "" {
		return 0, nil
	}
	res := r.db.WithContext(ctx).
		Where("user_id = ? AND source = ? AND deleted_at IS NULL", userID, source).
		Delete(&types.ExternalIdentity{})
	return res.RowsAffected, res.Error
}
