package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// PersonalSkillRepository persists the pure-instruction skills a person authors
// for themselves (任务172/A67).
//
// Every method scopes by (tenant_id, user_id). That pair is what makes a
// personal skill personal: a row belonging to somebody else answers the same
// nil/zero as a row that does not exist, so no caller can tell the difference
// and none needs to.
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
