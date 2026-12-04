package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrTenantNotFound         = errors.New("tenant not found")
	ErrTenantHasKnowledgeBase = errors.New("tenant has associated knowledge bases")
)

// tenantRepository implements tenant repository interface
type tenantRepository struct {
	db *gorm.DB
}

// NewTenantRepository creates a new tenant repository
func NewTenantRepository(db *gorm.DB) interfaces.TenantRepository {
	return &tenantRepository{db: db}
}

// CreateTenant creates tenant (self-heals PostgreSQL tenants_id_seq if explicit-ID seed rows left sequence behind MAX(id)).
func (r *tenantRepository) CreateTenant(ctx context.Context, tenant *types.Tenant) error {
	autoID := tenant != nil && tenant.ID == 0
	err := r.db.WithContext(ctx).Create(tenant).Error
	if err != nil && autoID && r.db.Dialector != nil && r.db.Dialector.Name() == "postgres" && strings.Contains(err.Error(), "tenants_pkey") {
		logger.Warnf(ctx, "tenants_pkey conflict on auto-ID insert; syncing tenants_id_seq to MAX(id) and retrying once")
		if seqErr := r.db.WithContext(ctx).Exec(
			`SELECT setval(pg_get_serial_sequence('tenants', 'id'), COALESCE((SELECT MAX(id) FROM tenants), 1), true)`,
		).Error; seqErr == nil {
			tenant.ID = 0
			return r.db.WithContext(ctx).Create(tenant).Error
		}
	}
	return err
}

// GetTenantByID gets tenant by ID
func (r *tenantRepository) GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error) {
	var tenant types.Tenant
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&tenant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrTenantNotFound
		}
		return nil, err
	}
	return &tenant, nil
}

// GetTenantsByIDs batches GetTenantByID with a single IN-list query.
// Returns a map keyed by tenant ID; missing rows are simply absent from
// the map (no error). An empty input slice short-circuits to an empty map
// without hitting the database.
func (r *tenantRepository) GetTenantsByIDs(ctx context.Context, ids []uint64) (map[uint64]*types.Tenant, error) {
	if len(ids) == 0 {
		return map[uint64]*types.Tenant{}, nil
	}
	var tenants []*types.Tenant
	if err := r.db.WithContext(ctx).Where("id IN ?", ids).Find(&tenants).Error; err != nil {
		return nil, err
	}
	out := make(map[uint64]*types.Tenant, len(tenants))
	for _, t := range tenants {
		if t != nil {
			out[t.ID] = t
		}
	}
	return out, nil
}

// GetCompanyRootTenant returns the single company root tenant (parent_id
// IS NULL, not soft-deleted), or (nil, nil) when none exists. Migration
// 000154's unique index guarantees at most one live root.
func (r *tenantRepository) GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error) {
	var tenant types.Tenant
	err := r.db.WithContext(ctx).
		Where("parent_id IS NULL").
		Order("id ASC").
		First(&tenant).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &tenant, nil
}

// ListChildTenants returns the non-deleted tenants whose parent_id equals
// parentID, ordered by id. Departments are child tenants (阶段 1d D1).
func (r *tenantRepository) ListChildTenants(ctx context.Context, parentID uint64) ([]*types.Tenant, error) {
	var tenants []*types.Tenant
	if err := r.db.WithContext(ctx).
		Where("parent_id = ?", parentID).
		Order("id ASC").
		Find(&tenants).Error; err != nil {
		return nil, err
	}
	return tenants, nil
}

// SetTenantStatus flips tenants.status without touching other fields.
func (r *tenantRepository) SetTenantStatus(ctx context.Context, id uint64, status string) error {
	return r.db.WithContext(ctx).Model(&types.Tenant{}).
		Where("id = ?", id).
		Update("status", status).Error
}

// ListTenants lists all tenants
func (r *tenantRepository) ListTenants(ctx context.Context) ([]*types.Tenant, error) {
	var tenants []*types.Tenant
	if err := r.db.WithContext(ctx).Order("created_at DESC").Find(&tenants).Error; err != nil {
		return nil, err
	}
	return tenants, nil
}

// SearchTenants searches tenants with pagination and filters
func (r *tenantRepository) SearchTenants(ctx context.Context, keyword string, tenantID uint64, page, pageSize int) ([]*types.Tenant, int64, error) {
	var tenants []*types.Tenant
	var total int64

	query := r.db.WithContext(ctx).Model(&types.Tenant{})

	// Build search conditions
	if tenantID > 0 && keyword != "" {
		escaped := escapeLikeKeyword(keyword)
		query = query.Where(
			"id = ? OR name LIKE ? ESCAPE ? OR description LIKE ? ESCAPE ?",
			tenantID, "%"+escaped+"%", likeEscapeChar, "%"+escaped+"%", likeEscapeChar)
	} else if tenantID > 0 {
		query = query.Where("id = ?", tenantID)
	} else if keyword != "" {
		escaped := escapeLikeKeyword(keyword)
		query = query.Where(
			"name LIKE ? ESCAPE ? OR description LIKE ? ESCAPE ?",
			"%"+escaped+"%", likeEscapeChar, "%"+escaped+"%", likeEscapeChar)
	}

	// Count total
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// Apply pagination
	if page > 0 && pageSize > 0 {
		offset := (page - 1) * pageSize
		query = query.Offset(offset).Limit(pageSize)
	}

	// Order by created_at DESC
	query = query.Order("created_at DESC")

	// Execute query
	if err := query.Find(&tenants).Error; err != nil {
		return nil, 0, err
	}

	return tenants, total, nil
}

// UpdateTenant updates tenant.
func (r *tenantRepository) UpdateTenant(ctx context.Context, tenant *types.Tenant) error {
	// Settings handlers may carry an older snapshot of the whole tenant.
	// Never let an unrelated update restore a cleared KB generation or
	// re-enable indexing outside MessageService's history lock.
	return r.db.WithContext(ctx).Model(&types.Tenant{}).Where("id = ?", tenant.ID).
		Omit("ChatHistoryConfig").Updates(tenant).Error
}

func (r *tenantRepository) SetChatHistoryConfig(
	ctx context.Context, tenantID uint64, cfg *types.ChatHistoryConfig,
) error {
	return r.db.WithContext(ctx).Model(&types.Tenant{}).Where("id = ?", tenantID).
		Update("chat_history_config", cfg).Error
}

func (r *tenantRepository) UpdateTenantProfile(ctx context.Context, id uint64, name, description *string) error {
	fields := map[string]interface{}{}
	if name != nil {
		fields["name"] = *name
	}
	if description != nil {
		fields["description"] = *description
	}
	if id == 0 || len(fields) == 0 {
		return errors.New("workspace id and profile fields are required")
	}
	result := r.db.WithContext(ctx).Model(&types.Tenant{}).Where("id = ?", id).Updates(fields)
	return result.Error
}

// DeleteTenant soft-deletes the tenant and every active membership row
// for that tenant in one transaction. Without the membership purge,
// /auth/me still lists the defunct tenant (name lookup fails → UI shows
// "#<id>").
func (r *tenantRepository) DeleteTenant(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ?", id).Delete(&types.TenantMember{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&types.Tenant{}).Error
	})
}

func (r *tenantRepository) AdjustStorageUsed(ctx context.Context, tenantID uint64, delta int64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var tenant types.Tenant
		// 使用悲观锁确保并发安全
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&tenant, tenantID).Error; err != nil {
			return err
		}

		tenant.StorageUsed += delta
		// 保存更新并验证业务规则
		if tenant.StorageUsed < 0 {
			logger.Errorf(ctx, "tenant storage used is negative %d: %d", tenant.ID, tenant.StorageUsed)
			tenant.StorageUsed = 0
		}

		return tx.Save(&tenant).Error
	})
}

// BulkSetStorageQuota writes quotaBytes to storage_quota for every
// tenant in one statement. We don't WHERE-filter (the action is
// "apply globally"), so the affected count equals the row count of
// the tenants table.
//
// No transaction here: the operation is a single statement and we
// don't want to hold a long lock just to update a single column. If
// a concurrent CreateTenant lands in the middle, the new row gets
// the new default via the system-setting resolver in the handler —
// no risk of the new tenant being skipped.
func (r *tenantRepository) BulkSetStorageQuota(ctx context.Context, quotaBytes int64) (int64, error) {
	res := r.db.WithContext(ctx).
		Model(&types.Tenant{}).
		Where("1 = 1"). // GORM refuses unconditional UPDATEs without an explicit WHERE
		Update("storage_quota", quotaBytes)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
