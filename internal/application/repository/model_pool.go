package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 任务148/A74：模型池持久层。
//
// 这里只做「存取 + 结构性校验」，选路与熔断在 internal/models/pool/ 里。
// 校验放在仓储层而不是 handler，是因为「写入一条不合法成员」无论从哪个入口
// 进来都必须被拒（管理 UI、未来 API、脚本补数）。

var (
	// ErrModelPoolInvalid 是入参缺字段（池或成员为 nil）。
	ErrModelPoolInvalid = errors.New("model pool: invalid input")
	// ErrModelPoolNotFound 表示目标模型池在本租户下不存在或已软删。
	ErrModelPoolNotFound = fmt.Errorf("model pool not found: %w", gorm.ErrRecordNotFound)
	// ErrModelPoolMemberNotFound 表示要入池的模型在本租户下不存在。
	ErrModelPoolMemberNotFound = errors.New("model pool: member model not found")
	// ErrModelPoolTypeMismatch 表示成员类型与池声明的类型不一致。
	ErrModelPoolTypeMismatch = errors.New("model pool: member type does not match pool type")
	// ErrModelPoolEmbeddingModelMismatch 表示 Embedding 池内混入了不同型号。
	ErrModelPoolEmbeddingModelMismatch = errors.New("model pool: embedding pool must use one upstream model")
	// ErrModelPoolEmbeddingDimensionMismatch 表示 Embedding 池内维度不一致。
	ErrModelPoolEmbeddingDimensionMismatch = errors.New("model pool: embedding pool must use one vector dimension")
)

// ModelPoolRepository 是模型池的读写接口。
type ModelPoolRepository interface {
	List(ctx context.Context, tenantID uint64, modelType types.ModelType) ([]*types.ModelPool, error)
	Get(ctx context.Context, tenantID uint64, id string) (*types.ModelPool, error)
	// GetDefault 返回该类型下的默认池，没有则 (nil, nil)。
	GetDefault(ctx context.Context, tenantID uint64, modelType types.ModelType) (*types.ModelPool, error)
	Create(ctx context.Context, pool *types.ModelPool) error
	Update(ctx context.Context, pool *types.ModelPool) error
	Delete(ctx context.Context, tenantID uint64, id string) error

	Members(ctx context.Context, poolID string) ([]*types.ModelPoolMember, error)
	GetMember(ctx context.Context, poolID string, memberID string) (*types.ModelPoolMember, error)
	// AddMember 在写入前校验类型一致性与 Embedding 同款同维。
	AddMember(ctx context.Context, pool *types.ModelPool, member *types.ModelPoolMember) error
	UpdateMember(ctx context.Context, poolID string, member *types.ModelPoolMember) error
	RemoveMember(ctx context.Context, poolID string, memberID string) error
}

type modelPoolRepository struct{ db *gorm.DB }

// NewModelPoolRepository builds the pool repository.
func NewModelPoolRepository(db *gorm.DB) ModelPoolRepository {
	return &modelPoolRepository{db: db}
}

func (r *modelPoolRepository) List(
	ctx context.Context, tenantID uint64, modelType types.ModelType,
) ([]*types.ModelPool, error) {
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND deleted_at IS NULL", tenantID)
	if modelType != "" {
		q = q.Where("model_type = ?", string(modelType))
	}
	var rows []*types.ModelPool
	if err := q.Order("model_type, is_default DESC, name").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *modelPoolRepository) Get(
	ctx context.Context, tenantID uint64, id string,
) (*types.ModelPool, error) {
	var row types.ModelPool
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND deleted_at IS NULL", tenantID, id).
		First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *modelPoolRepository) GetDefault(
	ctx context.Context, tenantID uint64, modelType types.ModelType,
) (*types.ModelPool, error) {
	var row types.ModelPool
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND model_type = ? AND is_default = ? AND enabled = ? AND deleted_at IS NULL",
			tenantID, string(modelType), true, true).
		Order("created_at").
		First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *modelPoolRepository) Create(ctx context.Context, pool *types.ModelPool) error {
	// 主键由这里生成：handler 只填业务字段。缺 ID 时 Postgres 会插入空串，
	// 第二个池就撞 pkey（真机实测 23505）。
	if pool.ID == "" {
		pool.ID = uuid.New().String()
	}
	// 历史脏行清理：早期版本未生成主键，Postgres 允许插入 id='' 的行，这些行
	// 会一直占着 (tenant_id, model_type, lower(name)) 唯一索引且无法按 id 删除。
	// 它们只可能来自本功能自身的缺陷，因此按「id 为空」这个不可能合法出现的
	// 条件物理删除是安全的。
	if err := r.db.WithContext(ctx).Unscoped().
		Where("id = '' AND tenant_id = ? AND model_type = ?", pool.TenantID, string(pool.ModelType)).
		Delete(&types.ModelPool{}).Error; err != nil {
		logger.Warnf(ctx, "model pool: purge legacy empty-id rows failed: %v", err)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if pool.IsDefault {
			if err := tx.Model(&types.ModelPool{}).
				Where("tenant_id = ? AND model_type = ? AND id <> ? AND deleted_at IS NULL",
					pool.TenantID, string(pool.ModelType), pool.ID).
				Update("is_default", false).Error; err != nil {
				return err
			}
		}
		return tx.Create(pool).Error
	})
}

func (r *modelPoolRepository) Update(ctx context.Context, pool *types.ModelPool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if pool.IsDefault {
			if err := tx.Model(&types.ModelPool{}).
				Where("tenant_id = ? AND model_type = ? AND id <> ? AND deleted_at IS NULL",
					pool.TenantID, string(pool.ModelType), pool.ID).
				Update("is_default", false).Error; err != nil {
				return err
			}
		}
		return tx.Save(pool).Error
	})
}

// Delete 先校验并软删属于当前租户的主表行，确认归属成立后再连带软删其成员，
// 防止跨租户传入他人 pool_id 清空对方池成员。
func (r *modelPoolRepository) Delete(ctx context.Context, tenantID uint64, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&types.ModelPool{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrModelPoolNotFound
		}
		return tx.Where("pool_id = ?", id).Delete(&types.ModelPoolMember{}).Error
	})
}

func (r *modelPoolRepository) Members(ctx context.Context, poolID string) ([]*types.ModelPoolMember, error) {
	var rows []*types.ModelPoolMember
	err := r.db.WithContext(ctx).
		Where("pool_id = ? AND deleted_at IS NULL", poolID).
		Order("priority DESC, weight DESC, created_at").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *modelPoolRepository) AddMember(
	ctx context.Context, pool *types.ModelPool, member *types.ModelPoolMember,
) error {
	if pool == nil || member == nil {
		return ErrModelPoolInvalid
	}
	model, err := r.loadModel(ctx, pool.TenantID, member.ModelID)
	if err != nil {
		return err
	}
	if err := validateMemberModelType(pool, model); err != nil {
		return err
	}
	if pool.ModelType == types.ModelTypeEmbedding {
		existing, err := r.embeddingPeers(ctx, pool.ID)
		if err != nil {
			return err
		}
		if err := validateEmbeddingHomogeneous(model, existing); err != nil {
			return err
		}
	}
	// 同 Create：成员主键也在这里生成，否则第二个成员撞 pkey。
	if member.ID == "" {
		member.ID = uuid.New().String()
	}
	if member.PoolID == "" {
		member.PoolID = pool.ID
	}
	return r.db.WithContext(ctx).Create(member).Error
}

func (r *modelPoolRepository) GetMember(
	ctx context.Context, poolID string, memberID string,
) (*types.ModelPoolMember, error) {
	var row types.ModelPoolMember
	err := r.db.WithContext(ctx).
		Where("pool_id = ? AND id = ? AND deleted_at IS NULL", poolID, memberID).
		First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *modelPoolRepository) UpdateMember(
	ctx context.Context, poolID string, member *types.ModelPoolMember,
) error {
	res := r.db.WithContext(ctx).
		Model(&types.ModelPoolMember{}).
		Where("id = ? AND pool_id = ? AND deleted_at IS NULL", member.ID, poolID).
		Updates(map[string]any{
			"priority": member.Priority,
			"weight":   member.Weight,
			"enabled":  member.Enabled,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *modelPoolRepository) RemoveMember(ctx context.Context, poolID string, memberID string) error {
	return r.db.WithContext(ctx).
		Where("id = ? AND pool_id = ?", memberID, poolID).
		Delete(&types.ModelPoolMember{}).Error
}

func (r *modelPoolRepository) loadModel(
	ctx context.Context, tenantID uint64, modelID string,
) (*types.Model, error) {
	var row types.Model
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND deleted_at IS NULL", tenantID, modelID).
		First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, ErrModelPoolMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// embeddingPeers 取池内已有的启用成员模型（用于同款同维校验）。
func (r *modelPoolRepository) embeddingPeers(
	ctx context.Context, poolID string,
) ([]*types.Model, error) {
	var ids []string
	err := r.db.WithContext(ctx).
		Model(&types.ModelPoolMember{}).
		Where("pool_id = ? AND deleted_at IS NULL", poolID).
		Pluck("model_id", &ids).Error
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	var rows []*types.Model
	if err := r.db.WithContext(ctx).Where("id IN ? AND deleted_at IS NULL", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// validateMemberModelType 保证池成员的类型与池声明的类型一致。
// 跨类型混池会让选路在运行时拿到错误的接口实现。
func validateMemberModelType(pool *types.ModelPool, model *types.Model) error {
	if model.Type != pool.ModelType {
		return ErrModelPoolTypeMismatch
	}
	return nil
}

// validateEmbeddingHomogeneous 强制 Embedding 池「同款同维」（设计 §4.2 风险 R5）。
//
// 为什么必须硬拦：向量维度或模型型号不一致时，写入的向量与查询向量不在同一
// 空间，召回率直接归零——而且不会报错，只会「检索不到东西」，是最难排查的故障。
func validateEmbeddingHomogeneous(candidate *types.Model, existing []*types.Model) error {
	candidateName := strings.TrimSpace(candidate.EffectiveUpstreamModel())
	candidateDim := candidate.Parameters.EmbeddingParameters.Dimension
	for _, peer := range existing {
		if peer.ID == candidate.ID {
			continue
		}
		if name := strings.TrimSpace(peer.EffectiveUpstreamModel()); name != candidateName {
			return ErrModelPoolEmbeddingModelMismatch
		}
		if dim := peer.Parameters.EmbeddingParameters.Dimension; dim != candidateDim {
			return ErrModelPoolEmbeddingDimensionMismatch
		}
	}
	return nil
}
