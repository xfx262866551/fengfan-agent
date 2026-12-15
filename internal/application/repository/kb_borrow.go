package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/outbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrKBBorrowGrantNotFound = errors.New("kb borrow grant not found")

// KBAccessGrantRepository 读写 kb_access_grants（迁移 000154，design D5）。
// 借调/分享/再分配三种授权统一存储；读取门（ShareReadable / buildSearchTargets）
// 只查 status='active' 且未过期的行。
type KBAccessGrantRepository struct {
	db *gorm.DB
}

// NewKBAccessGrantRepository creates a new repository.
func NewKBAccessGrantRepository(db *gorm.DB) *KBAccessGrantRepository {
	return &KBAccessGrantRepository{db: db}
}

// Create inserts one grant row.
func (r *KBAccessGrantRepository) Create(ctx context.Context, grant *types.KBBorrowGrant) error {
	if grant.ID == "" {
		grant.ID = uuid.NewString()
	}
	grant.Status = types.KBGrantStatusActive
	grant.CreatedAt = time.Now().UTC()
	if grant.ExpiresAt != nil {
		utc := grant.ExpiresAt.UTC()
		grant.ExpiresAt = &utc
	}
	return r.db.WithContext(ctx).Create(grant).Error
}

// GetByID returns the grant or ErrKBBorrowGrantNotFound.
func (r *KBAccessGrantRepository) GetByID(ctx context.Context, id string) (*types.KBBorrowGrant, error) {
	var grant types.KBBorrowGrant
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&grant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrKBBorrowGrantNotFound
		}
		return nil, err
	}
	return &grant, nil
}

// activeFilter is the shared liveness predicate: active and not expired.
// 逾期行在查询时视为失效（A56⑦⑨/A58⑦：到期后从可见列表消失、检索 403）。
const activeGrantFilter = "status = ? AND (expires_at IS NULL OR expires_at > ?)"

func activeGrantArgs(now time.Time) []interface{} {
	return []interface{}{types.KBGrantStatusActive, now}
}

// HasActiveGrantForUser reports an active user-scoped grant for the KB
// （borrow-self / share / assign 都落在这里）。
func (r *KBAccessGrantRepository) HasActiveGrantForUser(ctx context.Context, userID, kbID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&types.KBBorrowGrant{}).
		Where("grantee_user_id = ? AND kb_id = ? AND "+activeGrantFilter,
			append([]interface{}{userID, kbID}, activeGrantArgs(time.Now().UTC())...)...).
		Count(&n).Error
	return n > 0, err
}

// HasActiveGrantForTenant reports an active tenant-scoped grant for the KB
// （borrow-department：借到本部门）。
func (r *KBAccessGrantRepository) HasActiveGrantForTenant(ctx context.Context, tenantID uint64, kbID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&types.KBBorrowGrant{}).
		Where("grantee_tenant_id = ? AND kb_id = ? AND "+activeGrantFilter,
			append([]interface{}{tenantID, kbID}, activeGrantArgs(time.Now().UTC())...)...).
		Count(&n).Error
	return n > 0, err
}

// ListActiveForUser returns the caller's active grants, newest first
// （"我的授权"列表：借调剩 X 天 / 分享自 XX 的角标来源）。
func (r *KBAccessGrantRepository) ListActiveForUser(ctx context.Context, userID string) ([]*types.KBBorrowGrant, error) {
	var rows []*types.KBBorrowGrant
	err := r.db.WithContext(ctx).
		Where("grantee_user_id = ? AND "+activeGrantFilter,
			append([]interface{}{userID}, activeGrantArgs(time.Now().UTC())...)...).
		Order("created_at DESC").
		Find(&rows).Error
	return rows, err
}

// ListActiveForTenant returns active grants addressed to a department
// (借到本部门；A57：再分配前由部门管理者管理).
func (r *KBAccessGrantRepository) ListActiveForTenant(
	ctx context.Context, tenantID uint64,
) ([]*types.KBBorrowGrant, error) {
	var rows []*types.KBBorrowGrant
	err := r.db.WithContext(ctx).
		Where("grantee_tenant_id = ? AND "+activeGrantFilter,
			append([]interface{}{tenantID}, activeGrantArgs(time.Now().UTC())...)...).
		Order("created_at DESC").
		Find(&rows).Error
	return rows, err
}

// ListByKBFinds grants of one KB (授权方取消 / 管理者视图用)。
func (r *KBAccessGrantRepository) ListByKB(ctx context.Context, kbID string) ([]*types.KBBorrowGrant, error) {
	var rows []*types.KBBorrowGrant
	err := r.db.WithContext(ctx).
		Where("kb_id = ?", kbID).
		Order("created_at DESC").
		Find(&rows).Error
	return rows, err
}

// Revoke marks the grant (and every child grant derived from it) revoked.
// 取消立即生效（A56⑧/A58④）；借到本部门的授权被撤时，其下的 assign 授权
// 一并撤销（A57②：来源没了，再分配自然失效）。
func (r *KBAccessGrantRepository) Revoke(ctx context.Context, id string) error {
	now := time.Now().UTC()
	result := r.db.WithContext(ctx).Model(&types.KBBorrowGrant{}).
		Where("id = ? OR parent_grant_id = ?", id, id).
		Where("status = ?", types.KBGrantStatusActive).
		Updates(map[string]interface{}{
			"status":     types.KBGrantStatusRevoked,
			"revoked_at": &now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrKBBorrowGrantNotFound
	}
	return nil
}

// BorrowManagers resolves active, non-deleted approvers in the owning department.
func (r *KBBorrowRequestRepository) BorrowManagers(ctx context.Context, tenantID uint64) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Model(&types.TenantMember{}).
		Joins("JOIN users u ON u.id = tenant_members.user_id AND u.deleted_at IS NULL AND u.is_active = ?", true).
		Where("tenant_members.tenant_id = ? AND tenant_members.status = ?", tenantID, types.TenantMemberStatusActive).
		Where("tenant_members.role IN ?", []types.TenantRole{types.TenantRoleOwner, types.TenantRoleAdmin}).
		Distinct("tenant_members.user_id").Pluck("tenant_members.user_id", &ids).Error
	return ids, err
}

// ExpireDue marks expired active grants and returns only the rows transitioned
// by this call (A56⑦/A58⑦：到期通知). Each candidate is flipped with a
// conditional WHERE status = 'active' update so concurrent callers never
// double-notify for the same grant.
func (r *KBAccessGrantRepository) ExpireDue(
	ctx context.Context, notices ExpiryNotices,
) ([]*types.KBBorrowGrant, error) {
	return r.expireDueFiltered(ctx, "", notices)
}

// ExpireDueForUser marks only the given user's expired active grants without
// triggering a global cross-tenant/cross-user table write.
func (r *KBAccessGrantRepository) ExpireDueForUser(
	ctx context.Context, userID string, notices ExpiryNotices,
) ([]*types.KBBorrowGrant, error) {
	if userID == "" {
		return nil, nil
	}
	return r.expireDueFiltered(ctx, userID, notices)
}

// ExpiryNotices prepares delivery before the conditional write. Only the winning transaction sends it.
type ExpiryNotices func(*types.KBBorrowGrant) ([]types.Notification, error)

func (r *KBAccessGrantRepository) expireDueFiltered(
	ctx context.Context, userID string, notices ExpiryNotices,
) ([]*types.KBBorrowGrant, error) {
	now := time.Now().UTC()
	var due []*types.KBBorrowGrant
	q := r.db.WithContext(ctx).
		Where("status = ? AND expires_at IS NOT NULL AND expires_at <= ?", types.KBGrantStatusActive, now)
	if userID != "" {
		q = q.Where("grantee_user_id = ?", userID)
	}
	if err := q.Find(&due).Error; err != nil {
		return nil, err
	}
	if len(due) == 0 {
		return nil, nil
	}
	transitioned := make([]*types.KBBorrowGrant, 0, len(due))
	for _, g := range due {
		var rows []types.Notification
		var err error
		if notices != nil {
			rows, err = notices(g)
		}
		if err != nil {
			return transitioned, err
		}
		var changed bool
		err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&types.KBBorrowGrant{}).
				Where("id = ? AND status = ? AND expires_at <= ?", g.ID, types.KBGrantStatusActive, now).
				Update("status", types.KBGrantStatusExpired)
			changed = res.RowsAffected > 0
			if res.Error != nil || !changed || len(rows) == 0 {
				return res.Error
			}
			return tx.CreateInBatches(rows, 100).Error
		})
		if err != nil {
			return transitioned, err
		}
		if changed {
			g.Status = types.KBGrantStatusExpired
			transitioned = append(transitioned, g)
		}
	}
	return transitioned, nil
}

// KBBorrowRequestRepository 读写 kb_borrow_requests（迁移 000155）。
type KBBorrowRequestRepository struct {
	db *gorm.DB
}

// NewKBBorrowRequestRepository creates a new repository.
func NewKBBorrowRequestRepository(db *gorm.DB) *KBBorrowRequestRepository {
	return &KBBorrowRequestRepository{db: db}
}

// CreateBatch inserts one row per KB sharing a batch id（A56② 批量申请）。
func (r *KBBorrowRequestRepository) CreateBatch(ctx context.Context, requests []*types.KBBorrowRequest) error {
	batchID := uuid.NewString()
	for _, req := range requests {
		req.ID = uuid.NewString()
		req.BatchID = batchID
		req.Status = types.KBBorrowStatusPending
	}
	return r.db.WithContext(ctx).CreateInBatches(requests, 100).Error
}

// GetByID returns one request row or ErrDepartmentJoinRequestNotFound semantics.
func (r *KBBorrowRequestRepository) GetByID(ctx context.Context, id string) (*types.KBBorrowRequest, error) {
	var req types.KBBorrowRequest
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&req).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrKBBorrowGrantNotFound
		}
		return nil, err
	}
	return &req, nil
}

// ListPendingByOwner returns the owner department's pending queue, oldest first.
func (r *KBBorrowRequestRepository) ListPendingByOwner(ctx context.Context, ownerTenantID uint64) ([]*types.KBBorrowRequest, error) {
	var rows []*types.KBBorrowRequest
	err := r.db.WithContext(ctx).
		Where("owner_tenant_id = ? AND status = ?", ownerTenantID, types.KBBorrowStatusPending).
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}

// ListByRequester returns the requester's own borrow requests, newest first.
func (r *KBBorrowRequestRepository) ListByRequester(ctx context.Context, userID string) ([]*types.KBBorrowRequest, error) {
	var rows []*types.KBBorrowRequest
	err := r.db.WithContext(ctx).
		Where("requester_user_id = ?", userID).
		Order("created_at DESC").
		Find(&rows).Error
	return rows, err
}

// HasPending reports an existing pending request for the (kb, requester) pair —
// 与唯一部分索引 uq_kb_borrow_requests_pending 同语义的友好预检。
func (r *KBBorrowRequestRepository) HasPending(ctx context.Context, kbID, userID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&types.KBBorrowRequest{}).
		Where("kb_id = ? AND requester_user_id = ? AND status = ?", kbID, userID, types.KBBorrowStatusPending).
		Count(&n).Error
	return n > 0, err
}

// SetReviewed marks the request approved/rejected and stores the generated grant id.
// target 为空时写 NULL（迁移 000155 的 CHECK 不接受空串）。
// comment 为审批意见（任务39/A34）：空串写 NULL，不占用「已填写」语义。
func (r *KBBorrowRequestRepository) SetReviewed(
	ctx context.Context, id, status, target, reviewer, grantID, comment string,
) error {
	now := time.Now().UTC()
	var targetValue interface{}
	if target != "" {
		targetValue = target
	}
	var commentValue interface{}
	if comment != "" {
		commentValue = comment
	}
	result := r.db.WithContext(ctx).Model(&types.KBBorrowRequest{}).
		Where("id = ? AND status = ?", id, types.KBBorrowStatusPending).
		Updates(map[string]interface{}{
			"status":         status,
			"target":         targetValue,
			"reviewed_by":    reviewer,
			"reviewed_at":    &now,
			"grant_id":       grantID,
			"review_comment": commentValue,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		logger.Warnf(ctx, "borrow review affected no rows (already reviewed?): id=%s", id)
		return ErrKBBorrowGrantNotFound
	}
	return nil
}

// ApproveWithGrant atomically inserts the approved grant row and marks the
// pending borrow request approved inside a single database transaction so
// concurrent reviews or mid-flight failures can never leave orphan active grants.
func (r *KBBorrowRequestRepository) ApproveWithGrant(
	ctx context.Context,
	requestID, target, reviewer, comment string,
	grant *types.KBBorrowGrant,
) error {
	return r.ApproveWithGrantAndEvents(ctx, requestID, target, reviewer, comment, grant, nil)
}

// ApproveWithGrantAndEvents is ApproveWithGrant plus transactional outbox
// events (P3-03): the events commit or roll back together with the approval.
func (r *KBBorrowRequestRepository) ApproveWithGrantAndEvents(
	ctx context.Context,
	requestID, target, reviewer, comment string,
	grant *types.KBBorrowGrant,
	events []*outbox.Event,
) error {
	if grant == nil {
		return errors.New("kb borrow grant is required")
	}
	now := time.Now().UTC()
	if grant.ID == "" {
		grant.ID = uuid.NewString()
	}
	grant.Status = types.KBGrantStatusActive
	grant.CreatedAt = now
	if grant.ExpiresAt != nil {
		utc := grant.ExpiresAt.UTC()
		grant.ExpiresAt = &utc
	}
	var targetValue interface{}
	if target != "" {
		targetValue = target
	}
	var commentValue interface{}
	if comment != "" {
		commentValue = comment
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Claim the pending borrow request first so losing concurrent approvals fail fast
		// without inserting and rolling back an unnecessary grant row.
		res := tx.Model(&types.KBBorrowRequest{}).
			Where("id = ? AND status = ?", requestID, types.KBBorrowStatusPending).
			Updates(map[string]interface{}{
				"status":         types.KBBorrowStatusApproved,
				"target":         targetValue,
				"reviewed_by":    reviewer,
				"reviewed_at":    &now,
				"grant_id":       grant.ID,
				"review_comment": commentValue,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			logger.Warnf(ctx, "borrow approve tx affected no rows (already reviewed?): id=%s", requestID)
			return ErrKBBorrowGrantNotFound
		}
		if err := tx.Create(grant).Error; err != nil {
			return err
		}
		for _, evt := range events {
			if err := outbox.Enqueue(ctx, tx, evt); err != nil {
				return err
			}
		}
		return nil
	})
}
