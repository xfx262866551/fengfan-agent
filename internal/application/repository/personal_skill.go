package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// PersonalSkillRepository persists the pure-instruction skills a person authors
// for themselves (任务172/A67).
//
// Every method scopes by (tenant_id, user_id). That is not defensive habit: a
// personal skill is one person's working notes, and the only thing standing
// between a leaked ID and a leaked prompt is this pair being in every WHERE.
// A row belonging to somebody else is therefore indistinguishable from a row
// that does not exist, which is what lets the handler answer 404 for both.
type PersonalSkillRepository interface {
	// CreateSkill inserts one personal skill.
	CreateSkill(ctx context.Context, e *types.PersonalSkill) error
	// GetSkill returns nil (no error) when the row does not exist, was soft
	// deleted, or belongs to another person.
	GetSkill(ctx context.Context, tenantID uint64, userID, id string) (*types.PersonalSkill, error)
	// GetSkillByName is the uniqueness probe for create and rename.
	GetSkillByName(ctx context.Context, tenantID uint64, userID, name string) (*types.PersonalSkill, error)
	// ListSkills returns every undeleted skill of one person, enabled or not,
	// for the management panel.
	ListSkills(ctx context.Context, tenantID uint64, userID string) ([]*types.PersonalSkill, error)
	// ListEnabledSkills returns only the enabled ones, which is the set a chat
	// turn and the @ picker may see.
	ListEnabledSkills(ctx context.Context, tenantID uint64, userID string) ([]*types.PersonalSkill, error)
	// CountSkills counts undeleted rows of one person, for the per-user cap.
	CountSkills(ctx context.Context, tenantID uint64, userID string) (int64, error)
	// UpdateSkill writes the mutable fields of a row the caller already owns.
	UpdateSkill(ctx context.Context, e *types.PersonalSkill) error
	// SetEnabled flips visibility without touching the text.
	SetEnabled(ctx context.Context, tenantID uint64, userID, id string, enabled bool) error
	// DeleteSkill soft-deletes one owned row. Matching nothing succeeds.
	DeleteSkill(ctx context.Context, tenantID uint64, userID, id string) error
}

// ErrPersonalSkillNotFound is never returned by this repository: an unscoped
// lookup answers nil, nil so callers render the same 404 they would for a
// missing row. It exists for callers that need to tell "no row" from "error".
var ErrPersonalSkillNotFound = errors.New("personal skill not found")

type personalSkillRepository struct {
	db *gorm.DB
}

// NewPersonalSkillRepository builds the repository over the shared handle.
func NewPersonalSkillRepository(db *gorm.DB) PersonalSkillRepository {
	return &personalSkillRepository{db: db}
}

func (r *personalSkillRepository) CreateSkill(ctx context.Context, e *types.PersonalSkill) error {
	return r.db.WithContext(ctx).Create(e).Error
}

func (r *personalSkillRepository) GetSkill(
	ctx context.Context, tenantID uint64, userID, id string,
) (*types.PersonalSkill, error) {
	if id == "" {
		return nil, nil
	}
	var row types.PersonalSkill
	err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ? AND user_id = ?", id, tenantID, userID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *personalSkillRepository) GetSkillByName(
	ctx context.Context, tenantID uint64, userID, name string,
) (*types.PersonalSkill, error) {
	if name == "" {
		return nil, nil
	}
	var row types.PersonalSkill
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND name = ?", tenantID, userID, name).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *personalSkillRepository) ListSkills(
	ctx context.Context, tenantID uint64, userID string,
) ([]*types.PersonalSkill, error) {
	var rows []*types.PersonalSkill
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ?", tenantID, userID).
		Order("created_at DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *personalSkillRepository) ListEnabledSkills(
	ctx context.Context, tenantID uint64, userID string,
) ([]*types.PersonalSkill, error) {
	var rows []*types.PersonalSkill
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND enabled = ?", tenantID, userID, true).
		Order("name ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *personalSkillRepository) CountSkills(
	ctx context.Context, tenantID uint64, userID string,
) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&types.PersonalSkill{}).
		Where("tenant_id = ? AND user_id = ?", tenantID, userID).
		Count(&count).Error
	return count, err
}

func (r *personalSkillRepository) UpdateSkill(ctx context.Context, e *types.PersonalSkill) error {
	if e == nil || e.ID == "" {
		return nil
	}
	// Scoped by owner as well as id: an ID that belongs to somebody else updates
	// nothing rather than somebody else's row.
	return r.db.WithContext(ctx).
		Model(&types.PersonalSkill{}).
		Where("id = ? AND tenant_id = ? AND user_id = ?", e.ID, e.TenantID, e.UserID).
		Updates(map[string]any{
			"name":         e.Name,
			"description":  e.Description,
			"instructions": e.Instructions,
			"enabled":      e.Enabled,
			"updated_at":   time.Now().UTC(),
		}).Error
}

func (r *personalSkillRepository) SetEnabled(
	ctx context.Context, tenantID uint64, userID, id string, enabled bool,
) error {
	if id == "" {
		return nil
	}
	return r.db.WithContext(ctx).
		Model(&types.PersonalSkill{}).
		Where("id = ? AND tenant_id = ? AND user_id = ?", id, tenantID, userID).
		Updates(map[string]any{"enabled": enabled, "updated_at": time.Now().UTC()}).Error
}

func (r *personalSkillRepository) DeleteSkill(
	ctx context.Context, tenantID uint64, userID, id string,
) error {
	if id == "" {
		return nil
	}
	return r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ? AND user_id = ?", id, tenantID, userID).
		Delete(&types.PersonalSkill{}).Error
}
