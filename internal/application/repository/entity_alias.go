package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// EntityAliasRepository persists the enterprise entity-alias word list
// (任务176/A87).
//
// 与个人技能的最大不同：这里的行跨租户可见（公司词表全公司可用、部门词表
// 该部门可用），因此仓储**不做**用户维度裁剪——裁剪发生在读取侧，由
// service 只传入调用者 SearchTargets 交集的 kb 集合 / 租户集合。仓储负责
// 精确执行给定的范围条件，不自行放宽。
type EntityAliasRepository interface {
	// Create inserts one alias row.
	Create(ctx context.Context, e *types.EntityAlias) error
	// GetByID returns nil (no error) when the row does not exist or was deleted.
	// 租户由调用方传入并要求匹配：越租户按不存在处理。
	GetByID(ctx context.Context, tenantID uint64, id string) (*types.EntityAlias, error)
	// FindByAlias is the uniqueness probe: same (tenant, kb, alias) active row.
	FindByAlias(ctx context.Context, tenantID uint64, kbID, aliasName string) (*types.EntityAlias, error)
	// ListByScope returns the management list for one admin surface:
	// scope_type + tenant (+ optional kb filter), enabled or not.
	ListByScope(ctx context.Context, tenantID uint64, scopeType, kbID string) ([]*types.EntityAlias, error)
	// ListActiveForSearch returns enabled aliases that may participate in a
	// retrieval expansion — restricted to the caller-authorized KB set and the
	// two tenant-level scopes that apply to them. It is the ONLY method the
	// retrieval path uses, so the authorization boundary lives here once.
	ListActiveForSearch(ctx context.Context, q types.EntityAliasSearchScope) ([]*types.EntityAlias, error)
	// Update writes the mutable fields of one existing row.
	Update(ctx context.Context, e *types.EntityAlias) error
	// SetEnabled flips participation without touching the text.
	SetEnabled(ctx context.Context, tenantID uint64, id string, enabled bool) error
	// Delete soft-deletes one row.
	Delete(ctx context.Context, tenantID uint64, id string) error
}

type entityAliasRepository struct {
	db *gorm.DB
}

// NewEntityAliasRepository builds the repository over the shared handle.
func NewEntityAliasRepository(db *gorm.DB) EntityAliasRepository {
	return &entityAliasRepository{db: db}
}

func (r *entityAliasRepository) Create(ctx context.Context, e *types.EntityAlias) error {
	return r.db.WithContext(ctx).Create(e).Error
}

func (r *entityAliasRepository) GetByID(
	ctx context.Context, tenantID uint64, id string,
) (*types.EntityAlias, error) {
	if id == "" {
		return nil, nil
	}
	var row types.EntityAlias
	err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *entityAliasRepository) FindByAlias(
	ctx context.Context, tenantID uint64, kbID, aliasName string,
) (*types.EntityAlias, error) {
	if aliasName == "" {
		return nil, nil
	}
	var row types.EntityAlias
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND kb_id = ? AND alias_name = ?", tenantID, kbID, aliasName).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *entityAliasRepository) ListByScope(
	ctx context.Context, tenantID uint64, scopeType, kbID string,
) ([]*types.EntityAlias, error) {
	q := r.db.WithContext(ctx).
		Where("tenant_id = ? AND scope_type = ?", tenantID, scopeType)
	if kbID != "" {
		q = q.Where("kb_id = ?", kbID)
	}
	var rows []*types.EntityAlias
	if err := q.Order("canonical_name ASC, alias_name ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListActiveForSearch 只返回调用者有权检索范围（SearchTargets 交集）内可能生效的
// 词条。三个来源分别限定：
//
//	kb          → kb_id IN (授权库集合)
//	department  → tenant_id IN (授权库所属租户集合)，且 kb_id = ''
//	company     → tenant_id = 公司根租户，且 kb_id = ''
//
// 任一集合为空则对应来源不参与，绝不回退成「查全表」。
func (r *entityAliasRepository) ListActiveForSearch(
	ctx context.Context, q types.EntityAliasSearchScope,
) ([]*types.EntityAlias, error) {
	if len(q.KBIDs) == 0 && len(q.TenantIDs) == 0 {
		return nil, nil
	}
	query := r.db.WithContext(ctx).Where("enabled = ?", true)

	var clauses []string
	var args []interface{}
	if len(q.KBIDs) > 0 {
		clauses = append(clauses, "(scope_type = ? AND kb_id IN ?)")
		args = append(args, types.EntityAliasScopeKB, q.KBIDs)
	}
	if len(q.TenantIDs) > 0 {
		clauses = append(clauses,
			"(scope_type = ? AND kb_id = '' AND tenant_id IN ?)",
			"(scope_type = ? AND kb_id = '' AND tenant_id IN ?)")
		args = append(args, types.EntityAliasScopeDepartment, q.TenantIDs,
			types.EntityAliasScopeCompany, q.TenantIDs)
	}
	if len(clauses) == 0 {
		return nil, nil
	}
	query = query.Where(strings.Join(clauses, " OR "), args...)

	var rows []*types.EntityAlias
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *entityAliasRepository) Update(ctx context.Context, e *types.EntityAlias) error {
	return r.db.WithContext(ctx).
		Model(&types.EntityAlias{}).
		Where("id = ? AND tenant_id = ?", e.ID, e.TenantID).
		Updates(map[string]interface{}{
			"canonical_name": e.CanonicalName,
			"alias_name":     e.AliasName,
			"enabled":        e.Enabled,
		}).Error
}

func (r *entityAliasRepository) SetEnabled(
	ctx context.Context, tenantID uint64, id string, enabled bool,
) error {
	return r.db.WithContext(ctx).
		Model(&types.EntityAlias{}).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		Update("enabled", enabled).Error
}

func (r *entityAliasRepository) Delete(ctx context.Context, tenantID uint64, id string) error {
	return r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		Delete(&types.EntityAlias{}).Error
}
