package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UserStorageQuotaService owns the per-user ledger for personal-tier KBs
// (task 36 / A36②③④, PRD 7.2-36/7.2-38).
//
// It is deliberately a small, read/write-only service: quota checks happen
// before an upload row is created, usage is adjusted after indexing/delete,
// and the admin surface only changes quota_bytes. It never deletes content.
type UserStorageQuotaService interface {
	// CheckUpload rejects the upload when the personal KB owner has reached
	// (or exceeded) their quota. Non-personal KBs are always allowed.
	CheckUpload(ctx context.Context, kb *types.KnowledgeBase) error
	// AdjustUsedForKB adds delta to the owner's used_bytes for a personal KB.
	// Negative deltas (delete/replace) clamp at zero.
	AdjustUsedForKB(ctx context.Context, kb *types.KnowledgeBase, delta int64) error
	// AdjustUsedForKBID is the background-task form: the KB row may already be
	// soft-deleted, so it resolves owner/tenant from the tier metadata columns
	// (which are not soft-delete-filtered) instead of taking a KB object.
	AdjustUsedForKBID(ctx context.Context, kbID string, delta int64) error
	// Get returns the user's ledger, synthesizing the default for users who
	// never uploaded anything.
	Get(ctx context.Context, userID string) (*types.UserStorageQuota, error)
	// SetQuota changes quota_bytes only. used_bytes and all content rows are
	// untouched, so lowering the quota never deletes existing content.
	// tenantID is recorded when the ledger row is first created.
	SetQuota(ctx context.Context, userID string, tenantID uint64, quotaBytes int64) (int64, *types.UserStorageQuota, error)
}

type userStorageQuotaService struct {
	db       *gorm.DB
	tierMeta repository.EnterpriseTierMetaRepository
}

// NewUserStorageQuotaService constructs the quota ledger. tierMeta resolves
// whether a KB is personal; nil disables the checks (legacy/test wiring).
func NewUserStorageQuotaService(
	db *gorm.DB, tierMeta repository.EnterpriseTierMetaRepository,
) UserStorageQuotaService {
	return &userStorageQuotaService{db: db, tierMeta: tierMeta}
}

func (s *userStorageQuotaService) isPersonalKB(ctx context.Context, kbID string) (bool, error) {
	if s == nil || s.tierMeta == nil || kbID == "" {
		return false, nil
	}
	meta, ok, err := s.tierMeta.GetKBTierMeta(ctx, kbID)
	if err != nil {
		return false, err
	}
	return ok && types.KBHierarchy(meta.Hierarchy) == types.KBHierarchyPersonal, nil
}

// ownerOf returns the user whose personal ledger the KB belongs to. Personal
// KBs are writable only by their creator; the caller fallback keeps legacy
// rows (empty CreatorID) accountable instead of silently skipping.
func ownerOf(ctx context.Context, kb *types.KnowledgeBase) string {
	if kb != nil {
		if owner := strings.TrimSpace(kb.CreatorID); owner != "" {
			return owner
		}
	}
	return strings.TrimSpace(types.CallerFromContext(ctx).UserID)
}

func (s *userStorageQuotaService) CheckUpload(ctx context.Context, kb *types.KnowledgeBase) error {
	if s == nil || kb == nil || kb.ID == "" {
		return nil
	}
	personal, err := s.isPersonalKB(ctx, kb.ID)
	if err != nil {
		return fmt.Errorf("check personal storage quota: %w", err)
	}
	if !personal {
		return nil
	}
	owner := ownerOf(ctx, kb)
	if owner == "" {
		return nil
	}
	row, err := s.getOrCreate(ctx, owner, kb.TenantID)
	if err != nil {
		return err
	}
	if row.QuotaBytes <= 0 || row.UsedBytes >= row.QuotaBytes {
		return types.NewPersonalStorageQuotaExceededError(row.UsedBytes, row.QuotaBytes)
	}
	return nil
}

func (s *userStorageQuotaService) AdjustUsedForKB(
	ctx context.Context, kb *types.KnowledgeBase, delta int64,
) error {
	if s == nil || kb == nil || kb.ID == "" || delta == 0 {
		return nil
	}
	personal, err := s.isPersonalKB(ctx, kb.ID)
	if err != nil {
		return fmt.Errorf("adjust personal storage usage: %w", err)
	}
	if !personal {
		return nil
	}
	owner := ownerOf(ctx, kb)
	if owner == "" {
		return nil
	}
	return s.adjustUsed(ctx, owner, kb.TenantID, delta)
}

func (s *userStorageQuotaService) AdjustUsedForKBID(
	ctx context.Context, kbID string, delta int64,
) error {
	if s == nil || s.tierMeta == nil || kbID == "" || delta == 0 {
		return nil
	}
	meta, ok, err := s.tierMeta.GetKBTierMeta(ctx, kbID)
	if err != nil {
		return fmt.Errorf("adjust personal storage usage: %w", err)
	}
	if !ok || types.KBHierarchy(meta.Hierarchy) != types.KBHierarchyPersonal {
		return nil
	}
	owner := strings.TrimSpace(meta.CreatorID)
	if owner == "" {
		owner = strings.TrimSpace(types.CallerFromContext(ctx).UserID)
	}
	if owner == "" {
		return nil
	}
	return s.adjustUsed(ctx, owner, meta.TenantID, delta)
}

func (s *userStorageQuotaService) Get(
	ctx context.Context, userID string,
) (*types.UserStorageQuota, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, errors.New("user id is required")
	}
	var row types.UserStorageQuota
	err := s.db.WithContext(ctx).Where("user_id = ?", userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &types.UserStorageQuota{
			UserID:     userID,
			QuotaBytes: types.DefaultUserStorageQuotaBytes,
			UsedBytes:  0,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *userStorageQuotaService) SetQuota(
	ctx context.Context, userID string, tenantID uint64, quotaBytes int64,
) (int64, *types.UserStorageQuota, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return 0, nil, errors.New("user id is required")
	}
	if quotaBytes < 0 {
		return 0, nil, errors.New("quota_bytes must be >= 0")
	}

	var before int64
	var saved types.UserStorageQuota
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row types.UserStorageQuota
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ?", userID).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			before = types.DefaultUserStorageQuotaBytes
			row = types.UserStorageQuota{
				UserID:     userID,
				TenantID:   tenantID,
				QuotaBytes: quotaBytes,
				UsedBytes:  0,
				CreatedAt:  time.Now(),
				UpdatedAt:  time.Now(),
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			saved = row
			return nil
		}
		if err != nil {
			return err
		}
		before = row.QuotaBytes
		row.QuotaBytes = quotaBytes
		if row.TenantID == 0 && tenantID != 0 {
			row.TenantID = tenantID
		}
		row.UpdatedAt = time.Now()
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		saved = row
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	logger.Infof(ctx, "user storage quota set: user=%s before=%d after=%d used=%d",
		userID, before, quotaBytes, saved.UsedBytes)
	return before, &saved, nil
}

// getOrCreate returns the ledger row, creating the default 3 GiB row on first
// use. A concurrent insert loses the create race; the re-read then wins.
func (s *userStorageQuotaService) getOrCreate(
	ctx context.Context, userID string, tenantID uint64,
) (*types.UserStorageQuota, error) {
	var row types.UserStorageQuota
	err := s.db.WithContext(ctx).Where("user_id = ?", userID).First(&row).Error
	if err == nil {
		return &row, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	row = types.UserStorageQuota{
		UserID:     userID,
		TenantID:   tenantID,
		QuotaBytes: types.DefaultUserStorageQuotaBytes,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		if reread := s.db.WithContext(ctx).Where("user_id = ?", userID).First(&row).Error; reread == nil {
			return &row, nil
		}
		return nil, err
	}
	return &row, nil
}

func (s *userStorageQuotaService) adjustUsed(
	ctx context.Context, userID string, tenantID uint64, delta int64,
) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row types.UserStorageQuota
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ?", userID).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			row = types.UserStorageQuota{
				UserID:     userID,
				TenantID:   tenantID,
				QuotaBytes: types.DefaultUserStorageQuotaBytes,
				UsedBytes:  delta,
				CreatedAt:  time.Now(),
				UpdatedAt:  time.Now(),
			}
			if row.UsedBytes < 0 {
				row.UsedBytes = 0
			}
			return tx.Create(&row).Error
		}
		if err != nil {
			return err
		}
		row.UsedBytes += delta
		if row.UsedBytes < 0 {
			logger.Warnf(ctx, "user storage used would go negative; clamping to zero: user=%s delta=%d",
				userID, delta)
			row.UsedBytes = 0
		}
		if row.TenantID == 0 && tenantID != 0 {
			row.TenantID = tenantID
		}
		row.UpdatedAt = time.Now()
		return tx.Save(&row).Error
	})
}

// SetUserStorageQuotaService injects the ledger into the knowledge service
// (upload checks + index/delete accounting). Nil = no personal accounting.
func (s *knowledgeService) SetUserStorageQuotaService(svc UserStorageQuotaService) {
	s.userQuotaSvc = svc
}

// checkPersonalStorageQuota is the pre-upload gate; non-personal KBs no-op.
func (s *knowledgeService) checkPersonalStorageQuota(
	ctx context.Context, kb *types.KnowledgeBase,
) error {
	if s == nil || s.userQuotaSvc == nil {
		return nil
	}
	if err := s.userQuotaSvc.CheckUpload(ctx, kb); err != nil {
		logger.Warnf(ctx, "Personal storage quota check failed for kb %s: %v", kb.ID, err)
		return err
	}
	return nil
}

// addPersonalStorageUsed records indexed/removed bytes against the personal
// ledger. Best-effort like tenant accounting: a ledger failure must not undo
// a completed parse or delete.
func (s *knowledgeService) addPersonalStorageUsed(
	ctx context.Context, kb *types.KnowledgeBase, delta int64,
) {
	if s == nil || s.userQuotaSvc == nil || delta == 0 {
		return
	}
	if err := s.userQuotaSvc.AdjustUsedForKB(ctx, kb, delta); err != nil {
		logger.Warnf(ctx, "Personal storage accounting failed for kb %s delta=%d: %v", kb.ID, delta, err)
	}
}

// SetUserStorageQuotaService injects the ledger into the KB service (whole-KB
// delete accounting). Nil = no personal accounting.
func (s *knowledgeBaseService) SetUserStorageQuotaService(svc UserStorageQuotaService) {
	s.userQuotaSvc = svc
}

// WireUserStorageQuota is the container entry point for both services.
func WireUserStorageQuota(
	kbSvc interfaces.KnowledgeBaseService,
	knowledgeSvc interfaces.KnowledgeService,
	quota UserStorageQuotaService,
) {
	if s, ok := kbSvc.(*knowledgeBaseService); ok {
		s.SetUserStorageQuotaService(quota)
	}
	if s, ok := knowledgeSvc.(*knowledgeService); ok {
		s.SetUserStorageQuotaService(quota)
	}
}
