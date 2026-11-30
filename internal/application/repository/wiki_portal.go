package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// WikiPortalRepository 持久化只读知识门户（任务179/A90）。
//
// 与词表一样：仓储不做用户维度裁剪，只精确执行给定的范围条件。访问门控
// 全部在服务层（ResolvePortalAccess），仓储存的是事实（哪一行、什么档位、
// 什么哈希），不是决策。
type WikiPortalRepository interface {
	// Create 插入门户。kb_id/slug 唯一约束由数据库保证，冲突返回 ErrPortalConflict。
	Create(ctx context.Context, p *types.WikiPortal) error
	// GetByKBID 按知识库取门户；不存在返回 (nil, nil)。
	GetByKBID(ctx context.Context, kbID string) (*types.WikiPortal, error)
	// GetBySlug 按对外 slug 取门户；不存在返回 (nil, nil)。
	GetBySlug(ctx context.Context, slug string) (*types.WikiPortal, error)
	// ListByTenant 列出租户下的门户（管理面用）。
	ListByTenant(ctx context.Context, tenantID uint64) ([]*types.WikiPortal, error)
	// Update 写可变字段（title/description/access_mode/expires_at/status/token_hash）。
	Update(ctx context.Context, p *types.WikiPortal) error
	// DeleteByKBID 物理删门户（门户是配置不是内容，删除不留软删行）。
	DeleteByKBID(ctx context.Context, kbID string) error
}

type wikiPortalRepository struct {
	db *gorm.DB
}

// NewWikiPortalRepository 用共享句柄构造仓储。
func NewWikiPortalRepository(db *gorm.DB) WikiPortalRepository {
	return &wikiPortalRepository{db: db}
}

func (r *wikiPortalRepository) Create(ctx context.Context, p *types.WikiPortal) error {
	err := r.db.WithContext(ctx).Create(p).Error
	if err != nil && isUniqueViolation(err) {
		return types.ErrPortalConflict
	}
	return err
}

func (r *wikiPortalRepository) GetByKBID(
	ctx context.Context, kbID string,
) (*types.WikiPortal, error) {
	if kbID == "" {
		return nil, nil
	}
	var row types.WikiPortal
	err := r.db.WithContext(ctx).Where("kb_id = ?", kbID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *wikiPortalRepository) GetBySlug(
	ctx context.Context, slug string,
) (*types.WikiPortal, error) {
	if slug == "" {
		return nil, nil
	}
	var row types.WikiPortal
	err := r.db.WithContext(ctx).Where("slug = ?", slug).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *wikiPortalRepository) ListByTenant(
	ctx context.Context, tenantID uint64,
) ([]*types.WikiPortal, error) {
	var rows []*types.WikiPortal
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("created_at DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *wikiPortalRepository) Update(ctx context.Context, p *types.WikiPortal) error {
	if p == nil || p.ID == "" {
		return types.ErrPortalNotFound
	}
	// 只更新可变字段：id/kb_id/tenant_id/slug 一旦发布就不该改，
	// 改 slug 会让已散发的链接全部失效，改 kb_id 等于把门户挪到别的库。
	result := r.db.WithContext(ctx).
		Model(&types.WikiPortal{}).
		Where("id = ?", p.ID).
		Updates(map[string]interface{}{
			"title":       p.Title,
			"description": p.Description,
			"access_mode": string(p.AccessMode),
			"expires_at":  p.ExpiresAt,
			"status":      string(p.Status),
			"token_hash":  p.TokenHash,
			"updated_at":  p.UpdatedAt,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return types.ErrPortalNotFound
	}
	return nil
}

func (r *wikiPortalRepository) DeleteByKBID(ctx context.Context, kbID string) error {
	if kbID == "" {
		return nil
	}
	return r.db.WithContext(ctx).Where("kb_id = ?", kbID).Delete(&types.WikiPortal{}).Error
}
