package repository

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// EnterpriseTierMetaRepository 提供 KB 层级元数据与协议开关的查询端口
// （access 层分层门的生产实现依赖此接口）。
type EnterpriseTierMetaRepository interface {
	GetKBTierMeta(ctx context.Context, kbID string) (types.EnterpriseKBColumns, bool, error)
	// ListPersonalKBIDs returns the subset of kbIDs that are personal-tier.
	// 个人库禁止任何形式共享（A31），共享列表/权限判定用它做批量过滤。
	ListPersonalKBIDs(ctx context.Context, kbIDs []string) (map[string]struct{}, error)
	AgreementSigned(ctx context.Context) (bool, error)
}

// enterpriseTierMetaRepository 实现 access 层的元数据查询端口
// （design D1：层级/分级列在 knowledge_bases 表，000137 迁移）。
type enterpriseTierMetaRepository struct {
	db *gorm.DB
}

// NewEnterpriseTierMetaRepository constructs the db-backed lookups.
func NewEnterpriseTierMetaRepository(db *gorm.DB) EnterpriseTierMetaRepository {
	return &enterpriseTierMetaRepository{db: db}
}

// GetKBTierMeta loads tier metadata for one KB. ok=false when the KB is absent.
func (r *enterpriseTierMetaRepository) GetKBTierMeta(
	ctx context.Context, kbID string,
) (types.EnterpriseKBColumns, bool, error) {
	var kb types.EnterpriseKBColumns
	err := r.db.WithContext(ctx).Where("id = ?", kbID).First(&kb).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return types.EnterpriseKBColumns{}, false, nil
		}
		return types.EnterpriseKBColumns{}, false, err
	}
	return kb, true, nil
}

// ListPersonalKBIDs returns the subset of kbIDs whose hierarchy is personal.
// Deleted KBs are excluded (EnterpriseKBColumns has no DeletedAt field, so the
// predicate is explicit).
func (r *enterpriseTierMetaRepository) ListPersonalKBIDs(
	ctx context.Context, kbIDs []string,
) (map[string]struct{}, error) {
	result := make(map[string]struct{})
	if len(kbIDs) == 0 {
		return result, nil
	}
	var ids []string
	if err := r.db.WithContext(ctx).
		Model(&types.EnterpriseKBColumns{}).
		Where("id IN ? AND hierarchy = ? AND deleted_at IS NULL",
			kbIDs, string(types.KBHierarchyPersonal)).
		Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	for _, id := range ids {
		result[id] = struct{}{}
	}
	return result, nil
}

// AgreementSigned reads the single-row settings table; missing row = false
// (fail-safe default, A5).
func (r *enterpriseTierMetaRepository) AgreementSigned(ctx context.Context) (bool, error) {
	var settings types.EnterprisePlatformSettings
	err := r.db.WithContext(ctx).Where("id = ?", 1).First(&settings).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return false, nil
		}
		return false, err
	}
	return settings.EnterpriseAgreementSigned, nil
}
