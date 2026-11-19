package repository

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// ExternalOrgNodeRepository reads the dingtalk/feishu/wecom department →
// sub-tenant mapping (external_org_nodes; task 19 department-dimension
// reporting and the directory sync both depend on it).
type ExternalOrgNodeRepository interface {
	// ListBySource returns every node of one source.
	ListBySource(ctx context.Context, source string) ([]*types.ExternalOrgNode, error)
	// ListAll returns every node across sources (used for tenant grouping).
	ListAll(ctx context.Context) ([]*types.ExternalOrgNode, error)
}

type externalOrgNodeRepository struct {
	db *gorm.DB
}

// NewExternalOrgNodeRepository constructs the GORM-backed implementation.
func NewExternalOrgNodeRepository(db *gorm.DB) ExternalOrgNodeRepository {
	return &externalOrgNodeRepository{db: db}
}

// ListBySource returns every node of one source.
func (r *externalOrgNodeRepository) ListBySource(
	ctx context.Context, source string,
) ([]*types.ExternalOrgNode, error) {
	var rows []*types.ExternalOrgNode
	err := r.db.WithContext(ctx).
		Where("source = ?", source).
		Order("external_dept_id ASC").
		Find(&rows).Error
	return rows, err
}

// ListAll returns every node across sources.
func (r *externalOrgNodeRepository) ListAll(ctx context.Context) ([]*types.ExternalOrgNode, error) {
	var rows []*types.ExternalOrgNode
	err := r.db.WithContext(ctx).
		Order("source ASC, external_dept_id ASC").
		Find(&rows).Error
	return rows, err
}
