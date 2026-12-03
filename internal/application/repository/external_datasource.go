package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// ExternalDataSourceRepository 外部数据源的持久化（阶段3 任务31）。
//
// 所有方法都要求 tenantID：数据源含客户库凭据，跨租户读到等于拿到对方 OA
// 的钥匙。这里的 tenant 条件不是"顺手加"，而是这条数据的唯一隔离边界。
type ExternalDataSourceRepository interface {
	Create(ctx context.Context, ds *types.ExternalDataSource) error
	Get(ctx context.Context, tenantID uint64, id string) (*types.ExternalDataSource, error)
	List(ctx context.Context, tenantID uint64) ([]*types.ExternalDataSource, error)
	Update(ctx context.Context, ds *types.ExternalDataSource) error
	// SoftDelete 标记删除；返回是否命中一行。
	SoftDelete(ctx context.Context, tenantID uint64, id string) (bool, error)
}

// NewExternalDataSourceRepository constructs the repository.
func NewExternalDataSourceRepository(db *gorm.DB) ExternalDataSourceRepository {
	return &externalDataSourceRepository{db: db}
}

type externalDataSourceRepository struct{ db *gorm.DB }

func (r *externalDataSourceRepository) Create(
	ctx context.Context, ds *types.ExternalDataSource,
) error {
	if ds.TenantID == 0 || ds.ID == "" {
		return errors.New("external_datasource: tenant_id and id are required")
	}
	return r.db.WithContext(ctx).Create(ds).Error
}

func (r *externalDataSourceRepository) Get(
	ctx context.Context, tenantID uint64, id string,
) (*types.ExternalDataSource, error) {
	if tenantID == 0 || id == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var ds types.ExternalDataSource
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&ds).Error
	if err != nil {
		return nil, err
	}
	return &ds, nil
}

func (r *externalDataSourceRepository) List(
	ctx context.Context, tenantID uint64,
) ([]*types.ExternalDataSource, error) {
	if tenantID == 0 {
		return nil, nil
	}
	var rows []*types.ExternalDataSource
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("created_at DESC").
		Find(&rows).Error
	return rows, err
}

func (r *externalDataSourceRepository) Update(
	ctx context.Context, ds *types.ExternalDataSource,
) error {
	if ds.TenantID == 0 || ds.ID == "" {
		return errors.New("external_datasource: tenant_id and id are required")
	}
	ds.UpdatedAt = time.Now().UTC()
	// tenant 条件写进 WHERE：即使调用方传了一个别家租户的 id，也只会更新 0 行。
	res := r.db.WithContext(ctx).Model(&types.ExternalDataSource{}).
		Where("tenant_id = ? AND id = ?", ds.TenantID, ds.ID).
		Select("name", "driver", "host", "port", "database_name", "username",
			"password_cipher", "tls_mode", "enabled",
			"schema_scanned_at", "last_test_at", "last_test_ok", "last_test_error",
			"updated_at").
		Updates(ds)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *externalDataSourceRepository) SoftDelete(
	ctx context.Context, tenantID uint64, id string,
) (bool, error) {
	if tenantID == 0 || id == "" {
		return false, nil
	}
	res := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&types.ExternalDataSource{})
	return res.RowsAffected > 0, res.Error
}
