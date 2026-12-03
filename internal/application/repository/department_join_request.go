package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"

	"github.com/google/uuid"
)

var ErrDepartmentJoinRequestNotFound = errors.New("department join request not found")

// DepartmentJoinRequestRepository 读写 department_join_requests（迁移 000154）。
// 唯一部分索引 uq_department_join_requests_pending 保证同一用户对同一部门
// 同时只有一条待审批申请（A51⑤：拒绝后可重新申请）。
type DepartmentJoinRequestRepository struct {
	db *gorm.DB
}

// NewDepartmentJoinRequestRepository creates a new repository.
func NewDepartmentJoinRequestRepository(db *gorm.DB) *DepartmentJoinRequestRepository {
	return &DepartmentJoinRequestRepository{db: db}
}

// Create inserts a pending join request.
func (r *DepartmentJoinRequestRepository) Create(ctx context.Context, req *types.DepartmentJoinRequest) error {
	if req.ID == "" {
		req.ID = uuid.NewString()
	}
	req.Status = types.DepartmentJoinStatusPending
	return r.db.WithContext(ctx).Create(req).Error
}

// GetByID returns the request or ErrDepartmentJoinRequestNotFound.
func (r *DepartmentJoinRequestRepository) GetByID(ctx context.Context, id string) (*types.DepartmentJoinRequest, error) {
	var req types.DepartmentJoinRequest
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&req).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrDepartmentJoinRequestNotFound
		}
		return nil, err
	}
	return &req, nil
}

// ListByUser returns the user's join requests, newest first.
func (r *DepartmentJoinRequestRepository) ListByUser(ctx context.Context, userID string) ([]*types.DepartmentJoinRequest, error) {
	var rows []*types.DepartmentJoinRequest
	if err := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListPendingByDepartments returns pending requests of the given departments,
// oldest first (审批队列按提交顺序处理).
type departmentJoinRequestWithUserRow struct {
	types.DepartmentJoinRequest
	ApplicantUsername string `gorm:"column:applicant_username"`
	ApplicantEmail    string `gorm:"column:applicant_email"`
}

func (r *DepartmentJoinRequestRepository) ListPendingByDepartments(ctx context.Context, departmentIDs []uint64) ([]*types.DepartmentJoinRequest, error) {
	if len(departmentIDs) == 0 {
		return nil, nil
	}
	var rows []departmentJoinRequestWithUserRow
	if err := r.db.WithContext(ctx).
		Table("department_join_requests").
		Select("department_join_requests.*, COALESCE(users.username, '') AS applicant_username, COALESCE(users.email, '') AS applicant_email").
		Joins("LEFT JOIN users ON users.id = department_join_requests.user_id").
		Where("department_join_requests.dept_tenant_id IN ? AND department_join_requests.status = ?",
			departmentIDs, types.DepartmentJoinStatusPending).
		Order("department_join_requests.created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*types.DepartmentJoinRequest, 0, len(rows))
	for i := range rows {
		item := rows[i].DepartmentJoinRequest
		item.Username = rows[i].ApplicantUsername
		item.Email = rows[i].ApplicantEmail
		out = append(out, &item)
	}
	return out, nil
}

// SetReviewed marks the request approved or rejected. Returns
// ErrDepartmentJoinRequestNotFound when the row is gone.
func (r *DepartmentJoinRequestRepository) SetReviewed(ctx context.Context, id, status, reviewedBy string) error {
	now := time.Now().UTC()
	result := r.db.WithContext(ctx).Model(&types.DepartmentJoinRequest{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"status":      status,
			"reviewed_by": reviewedBy,
			"reviewed_at": &now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		logger.Warnf(ctx, "SetReviewed affected no rows: id=%s", id)
		return ErrDepartmentJoinRequestNotFound
	}
	return nil
}
