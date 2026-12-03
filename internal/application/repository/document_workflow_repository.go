package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// DocumentWorkflowRepository persists document workflows and versions.
//
// 所有查询都带 tenant_id：跨租户访问在仓储层就断掉，而不是靠 handler 记得过滤。
type DocumentWorkflowRepository interface {
	Create(ctx context.Context, w *types.DocumentWorkflow, v *types.DocumentWorkflowVersion) error
	Get(ctx context.Context, tenantID uint64, id string) (*types.DocumentWorkflow, error)
	List(ctx context.Context, tenantID uint64, ownerUserID string, limit int) ([]*types.DocumentWorkflow, error)
	Update(ctx context.Context, w *types.DocumentWorkflow) error
	// WriteVersion appends v and moves the workflow to it atomically.
	WriteVersion(ctx context.Context, w *types.DocumentWorkflow, v *types.DocumentWorkflowVersion) error
	ListVersions(ctx context.Context, tenantID uint64, workflowID string) ([]*types.DocumentWorkflowVersion, error)
	// SubmitVersion moves one draft version into review (conditional on draft).
	SubmitVersion(ctx context.Context, tenantID uint64, versionID string) (bool, error)
	// ReviewVersion records a decision only while the version is in review.
	ReviewVersion(
		ctx context.Context, tenantID uint64, versionID, status, reviewerID, comment string, at time.Time,
	) (bool, error)
}

// NewDocumentWorkflowRepository constructs the repository.
func NewDocumentWorkflowRepository(db *gorm.DB) DocumentWorkflowRepository {
	return &documentWorkflowRepository{db: db}
}

type documentWorkflowRepository struct{ db *gorm.DB }

func (r *documentWorkflowRepository) Create(
	ctx context.Context, w *types.DocumentWorkflow, v *types.DocumentWorkflowVersion,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(w).Error; err != nil {
			return err
		}
		return tx.Create(v).Error
	})
}

func (r *documentWorkflowRepository) Get(
	ctx context.Context, tenantID uint64, id string,
) (*types.DocumentWorkflow, error) {
	var w types.DocumentWorkflow
	err := r.db.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &w, err
}

func (r *documentWorkflowRepository) List(
	ctx context.Context, tenantID uint64, ownerUserID string, limit int,
) ([]*types.DocumentWorkflow, error) {
	query := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if ownerUserID != "" {
		query = query.Where("owner_user_id = ?", ownerUserID)
	}
	if limit <= 0 {
		limit = 100
	}
	var rows []*types.DocumentWorkflow
	err := query.Order("updated_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *documentWorkflowRepository) Update(ctx context.Context, w *types.DocumentWorkflow) error {
	w.UpdatedAt = time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&types.DocumentWorkflow{}).
		Where("id = ? AND tenant_id = ?", w.ID, w.TenantID).
		Updates(map[string]any{
			"title": w.Title, "doc_type": w.DocType, "requirements": w.Requirements,
			"model_id": w.ModelID, "status": w.Status, "current_version": w.CurrentVersion,
			"updated_at": w.UpdatedAt,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *documentWorkflowRepository) WriteVersion(
	ctx context.Context, w *types.DocumentWorkflow, v *types.DocumentWorkflowVersion,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(v).Error; err != nil {
			return err
		}
		w.CurrentVersion = v.Version
		w.Status = v.Status
		w.UpdatedAt = time.Now().UTC()
		return tx.Model(&types.DocumentWorkflow{}).
			Where("id = ? AND tenant_id = ?", w.ID, w.TenantID).
			Updates(map[string]any{
				"current_version": w.CurrentVersion, "status": w.Status, "updated_at": w.UpdatedAt,
			}).Error
	})
}

func (r *documentWorkflowRepository) ListVersions(
	ctx context.Context, tenantID uint64, workflowID string,
) ([]*types.DocumentWorkflowVersion, error) {
	var rows []*types.DocumentWorkflowVersion
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND workflow_id = ?", tenantID, workflowID).
		Order("version DESC").Find(&rows).Error
	return rows, err
}

func (r *documentWorkflowRepository) SubmitVersion(
	ctx context.Context, tenantID uint64, versionID string,
) (bool, error) {
	res := r.db.WithContext(ctx).Model(&types.DocumentWorkflowVersion{}).
		Where("id = ? AND tenant_id = ? AND status = ?", versionID, tenantID, types.DocVersionDraft).
		Update("status", types.DocVersionInReview)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *documentWorkflowRepository) ReviewVersion(
	ctx context.Context, tenantID uint64, versionID, status, reviewerID, comment string, at time.Time,
) (bool, error) {
	res := r.db.WithContext(ctx).Model(&types.DocumentWorkflowVersion{}).
		Where("id = ? AND tenant_id = ? AND status = ?", versionID, tenantID, types.DocVersionInReview).
		Updates(map[string]any{
			"status": status, "reviewer_user_id": reviewerID, "review_comment": comment,
			"reviewed_at": at,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}
