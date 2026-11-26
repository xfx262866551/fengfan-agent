package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

var (
	ErrIMApprovalCardNotFound = errors.New("im approval card: not found")
)

const DefaultApprovalClaimLeaseTTL = 60 * time.Second

// IMApprovalCardRepository persists and atomically consumes interactive IM approval cards (任务159/A85).
type IMApprovalCardRepository interface {
	Create(ctx context.Context, card *types.IMApprovalCard) error
	GetByNonce(ctx context.Context, nonce string) (*types.IMApprovalCard, error)
	ClaimPending(ctx context.Context, nonce, channel string, now time.Time) (bool, error)
	MarkConsumed(ctx context.Context, nonce, decision, consumedBy string, now time.Time) error
	ReleaseClaim(ctx context.Context, nonce string, now time.Time) error
	MarkExpired(ctx context.Context, nonce string, now time.Time) error
}

type imApprovalCardRepository struct {
	db *gorm.DB
}

// NewIMApprovalCardRepository constructs a GORM-backed IMApprovalCardRepository.
func NewIMApprovalCardRepository(db *gorm.DB) IMApprovalCardRepository {
	return &imApprovalCardRepository{db: db}
}

func (r *imApprovalCardRepository) Create(ctx context.Context, card *types.IMApprovalCard) error {
	if r == nil || r.db == nil || card == nil {
		return errors.New("im approval card repository: invalid argument")
	}
	return r.db.WithContext(ctx).Create(card).Error
}

func (r *imApprovalCardRepository) GetByNonce(ctx context.Context, nonce string) (*types.IMApprovalCard, error) {
	if r == nil || r.db == nil || nonce == "" {
		return nil, ErrIMApprovalCardNotFound
	}
	var card types.IMApprovalCard
	err := r.db.WithContext(ctx).Where("action_nonce = ?", nonce).First(&card).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrIMApprovalCardNotFound
	}
	if err != nil {
		return nil, err
	}
	return &card, nil
}

// ClaimPending atomically transitions a pending, non-expired card (or an expired
// processing lease older than DefaultApprovalClaimLeaseTTL) to processing so
// concurrent replays cannot double-execute business state transitions.
func (r *imApprovalCardRepository) ClaimPending(ctx context.Context, nonce, channel string, now time.Time) (bool, error) {
	if r == nil || r.db == nil || nonce == "" || channel == "" {
		return false, nil
	}
	leaseCutoff := now.Add(-DefaultApprovalClaimLeaseTTL)
	res := r.db.WithContext(ctx).Model(&types.IMApprovalCard{}).
		Where(
			"action_nonce = ? AND channel = ? AND expires_at > ? AND (status = ? OR (status = ? AND updated_at <= ?))",
			nonce, channel, now,
			types.IMApprovalStatusPending,
			types.IMApprovalStatusProcessing, leaseCutoff,
		).
		Updates(map[string]any{
			"status":     types.IMApprovalStatusProcessing,
			"updated_at": now,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *imApprovalCardRepository) MarkConsumed(
	ctx context.Context, nonce, decision, consumedBy string, now time.Time,
) error {
	if r == nil || r.db == nil || nonce == "" {
		return ErrIMApprovalCardNotFound
	}
	res := r.db.WithContext(ctx).Model(&types.IMApprovalCard{}).
		Where("action_nonce = ? AND status = ?", nonce, types.IMApprovalStatusProcessing).
		Updates(map[string]any{
			"status":      types.IMApprovalStatusConsumed,
			"decision":    decision,
			"consumed_by": consumedBy,
			"consumed_at": now,
			"updated_at":  now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrIMApprovalCardNotFound
	}
	return nil
}

// ReleaseClaim reverts an in-flight claim back to pending so an unauthorized or
// transiently-failing callback click never consumes a valid approver's nonce.
func (r *imApprovalCardRepository) ReleaseClaim(ctx context.Context, nonce string, now time.Time) error {
	if r == nil || r.db == nil || nonce == "" {
		return nil
	}
	return r.db.WithContext(ctx).Model(&types.IMApprovalCard{}).
		Where("action_nonce = ? AND status = ?", nonce, types.IMApprovalStatusProcessing).
		Updates(map[string]any{
			"status":     types.IMApprovalStatusPending,
			"updated_at": now,
		}).Error
}

func (r *imApprovalCardRepository) MarkExpired(ctx context.Context, nonce string, now time.Time) error {
	if r == nil || r.db == nil || nonce == "" {
		return nil
	}
	return r.db.WithContext(ctx).Model(&types.IMApprovalCard{}).
		Where("action_nonce = ? AND status = ?", nonce, types.IMApprovalStatusPending).
		Updates(map[string]any{
			"status":     types.IMApprovalStatusExpired,
			"updated_at": now,
		}).Error
}
