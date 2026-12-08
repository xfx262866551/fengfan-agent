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
	q := r.db.WithContext(ctx).Model(&types.DocumentWorkflow{}).
		Where("id = ? AND tenant_id = ?", w.ID, w.TenantID)
	// Enforce CAS guard on publish so a concurrent draft/rejection cannot publish an unapproved version.
	if w.Status == types.DocWorkflowPublished {
		q = q.Where("status = ? AND current_version = ?", types.DocWorkflowApproved, w.CurrentVersion)
	}
	res := q.Updates(map[string]any{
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
		expectedVersion := w.CurrentVersion
		now := time.Now().UTC()
		res := tx.Model(&types.DocumentWorkflow{}).
			Where("id = ? AND tenant_id = ? AND current_version = ? AND status <> ?",
				w.ID, w.TenantID, expectedVersion, types.DocWorkflowInReview).
			Updates(map[string]any{
				"current_version": v.Version,
				"status":          v.Status,
				"requirements":    w.Requirements,
				"model_id":        w.ModelID,
				"updated_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := tx.Create(v).Error; err != nil {
			return err
		}
		w.CurrentVersion = v.Version
		w.Status = v.Status
		w.UpdatedAt = now
		return nil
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
	var updated bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ver types.DocumentWorkflowVersion
		if err := tx.Where("id = ? AND tenant_id = ?", versionID, tenantID).First(&ver).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		res := tx.Model(&types.DocumentWorkflowVersion{}).
			Where("id = ? AND tenant_id = ? AND status = ?", versionID, tenantID, types.DocVersionDraft).
			Update("status", types.DocVersionInReview)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		wRes := tx.Model(&types.DocumentWorkflow{}).
			Where("id = ? AND tenant_id = ? AND current_version = ? AND status = ?",
				ver.WorkflowID, tenantID, ver.Version, types.DocWorkflowDraft).
			Updates(map[string]any{
				"status":     types.DocWorkflowInReview,
				"updated_at": time.Now().UTC(),
			})
		if wRes.Error != nil {
			return wRes.Error
		}
		if wRes.RowsAffected == 0 {
			return errors.New("workflow version changed during submit")
		}
		updated = true
		return nil
	})
	if err != nil && err.Error() == "workflow version changed during submit" {
		return false, nil
	}
	return updated, err
}

func (r *documentWorkflowRepository) ReviewVersion(
	ctx context.Context, tenantID uint64, versionID, status, reviewerID, comment string, at time.Time,
) (bool, error) {
	var updated bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ver types.DocumentWorkflowVersion
		if err := tx.Where("id = ? AND tenant_id = ?", versionID, tenantID).First(&ver).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		res := tx.Model(&types.DocumentWorkflowVersion{}).
			Where("id = ? AND tenant_id = ? AND status = ?", versionID, tenantID, types.DocVersionInReview).
			Updates(map[string]any{
				"status": status, "reviewer_user_id": reviewerID, "review_comment": comment,
				"reviewed_at": at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		wfStatus := types.DocWorkflowRejected
		if status == types.DocVersionApproved {
			wfStatus = types.DocWorkflowApproved
		}
		wRes := tx.Model(&types.DocumentWorkflow{}).
			Where("id = ? AND tenant_id = ? AND current_version = ? AND status = ?",
				ver.WorkflowID, tenantID, ver.Version, types.DocWorkflowInReview).
			Updates(map[string]any{
				"status":     wfStatus,
				"updated_at": time.Now().UTC(),
			})
		if wRes.Error != nil {
			return wRes.Error
		}
		if wRes.RowsAffected == 0 {
			return errors.New("workflow version changed during review")
		}
		updated = true
		return nil
	})
	if err != nil && err.Error() == "workflow version changed during review" {
		return false, nil
	}
	return updated, err
}
