package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// KB 层级/分级管理错误（A1/A5/A3 的可判定面）。ErrKBNotFound 复用 kbshare.go
// 的既有定义（同包唯一真源）。
var (
	ErrForbidden            = errors.New("kb_tier_admin: forbidden")
	ErrInvalidTier          = errors.New("kb_tier_admin: invalid hierarchy or data level")
	ErrInvalidStorageQuota  = errors.New("kb_tier_admin: invalid storage quota")
	ErrRequestAlreadyExists = errors.New("kb_tier_admin: pending request already exists")
)

// KBTierAdminService 管理后台的服务层：层级配置、协议开关、审批流转。
// 授权模型（D1 修订三）：层级/分级只能由【库主租户】的管理员设置；
// 审批只能由【库主租户】的管理员执行；申请人写 RequesterTenantID。
type KBTierAdminService struct {
	db           *gorm.DB
	requests     interfaces.KBAccessRequestRepository
	audit        interfaces.AuditLogService
	now          func() time.Time
}

// NewKBTierAdminService constructs the admin service.
func NewKBTierAdminService(db *gorm.DB, requests interfaces.KBAccessRequestRepository, audit interfaces.AuditLogService) *KBTierAdminService {
	return &KBTierAdminService{db: db, requests: requests, audit: audit, now: time.Now}
}

// WithClock overrides the clock (tests).
func (s *KBTierAdminService) WithClock(now func() time.Time) *KBTierAdminService {
	s.now = now
	return s
}

// AdminCaller is the authenticated principal for one admin operation
// (exported: handler 层从 gin context 映射后传入).
type AdminCaller struct {
	TenantID uint64
	UserID   string
	IsAdmin  bool
}

func (c AdminCaller) normalize() AdminCaller {
	if c.TenantID == 0 || c.UserID == "" {
		return AdminCaller{}
	}
	return c
}

// SetKBTier 更新知识库的层级、数据分级与库级存储上限（A1/A36⑤）。
// 仅库主租户管理员可操作；变更落审计。storageQuota 为 nil 且
// clearStorageQuota=false 时保持原值；库级上限本期只存不判。
func (s *KBTierAdminService) SetKBTier(
	ctx context.Context, who AdminCaller, kbID string, hierarchy types.KBHierarchy,
	dataLevel types.DataLevel, storageQuota *int64, clearStorageQuota bool,
) error {
	who = who.normalize()
	if !hierarchy.IsValid() || !dataLevel.IsValid() {
		return ErrInvalidTier
	}
	if storageQuota != nil && (*storageQuota < 0 || clearStorageQuota) {
		return ErrInvalidStorageQuota
	}
	var kb types.EnterpriseKBColumns
	if err := s.db.WithContext(ctx).Where("id = ?", kbID).First(&kb).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrKBNotFound
		}
		return err
	}
	if kb.TenantID != who.TenantID || !who.IsAdmin {
		return ErrForbidden
	}
	updates := map[string]interface{}{
		"hierarchy":  string(hierarchy),
		"data_level": string(dataLevel),
	}
	effectiveQuota := kb.StorageQuota
	switch {
	case clearStorageQuota:
		updates["storage_quota"] = nil
		effectiveQuota = nil
	case storageQuota != nil:
		updates["storage_quota"] = *storageQuota
		effectiveQuota = storageQuota
	}
	if err := s.db.WithContext(ctx).Model(&types.EnterpriseKBColumns{}).
		Where("id = ?", kbID).Updates(updates).Error; err != nil {
		return err
	}
	logger.Infof(ctx, "kb tier updated: kb=%s hierarchy=%s data_level=%s storage_quota=%s by=%s",
		kbID, hierarchy, dataLevel, describeQuota(effectiveQuota), who.UserID)
	details := map[string]string{
		"hierarchy":     string(hierarchy),
		"data_level":    string(dataLevel),
		"storage_quota": describeQuota(effectiveQuota),
	}
	return s.audit.Log(ctx, &types.AuditLog{
		TenantID: who.TenantID, ActorUserID: who.UserID, ActorRole: "admin",
		Action: types.AuditAction("kb_tier_updated"), ScopeType: "kb", ScopeID: kbID,
		TargetType: "kb", TargetID: kbID,
		Outcome: types.AuditOutcomeSuccess,
		Details: types.JSON(marshalDetails(details)),
	})
}

// describeQuota renders the audit/log form: "unlimited" or the byte count.
func describeQuota(quota *int64) string {
	if quota == nil {
		return "unlimited"
	}
	return strconv.FormatInt(*quota, 10)
}

// AgreementSigned 读取协议开关当前状态（A5 fail-safe 数据源）。
func (s *KBTierAdminService) AgreementSigned(ctx context.Context) (bool, error) {
	var settings types.EnterprisePlatformSettings
	err := s.db.WithContext(ctx).Where("id = ?", 1).First(&settings).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil // 无行 = 未签（fail-safe）
	}
	if err != nil {
		return false, err
	}
	return settings.EnterpriseAgreementSigned, nil
}

// SetAgreement 翻转协议开关（仅库主租户管理员）；变更落审计。
// 返回翻转后的状态。
func (s *KBTierAdminService) SetAgreement(ctx context.Context, who AdminCaller, signed bool) (bool, error) {
	who = who.normalize()
	if !who.IsAdmin {
		return false, ErrForbidden
	}
	if err := s.db.WithContext(ctx).Exec(
		`INSERT INTO enterprise_platform_settings (id, enterprise_agreement_signed, updated_by, updated_at)
		 VALUES (1, ?, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET enterprise_agreement_signed = EXCLUDED.enterprise_agreement_signed,
		 updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`,
		signed, who.UserID, s.now()).Error; err != nil {
		return false, err
	}
	action := "enterprise_agreement_disabled"
	if signed {
		action = "enterprise_agreement_signed"
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID: who.TenantID, ActorUserID: who.UserID, ActorRole: "admin",
		Action: types.AuditAction(action), ScopeType: "platform",
		TargetType: "settings", TargetID: "1",
		Outcome: types.AuditOutcomeSuccess,
	}); err != nil {
		return signed, err
	}
	logger.Infof(ctx, "enterprise agreement switch set to %v by %s", signed, who.UserID)
	return signed, nil
}

// CreateAccessRequest 发起跨部门/跨级别读取申请（A3 入口）。
// 同人同库同时只允许一条 pending（唯一索引兜底，冲突转业务错误）。
func (s *KBTierAdminService) CreateAccessRequest(
	ctx context.Context, who AdminCaller, kbID string, reason string,
) (*types.KBAccessRequest, error) {
	who = who.normalize()
	if who.TenantID == 0 {
		return nil, ErrForbidden
	}
	var kb types.EnterpriseKBColumns
	if err := s.db.WithContext(ctx).Where("id = ?", kbID).First(&kb).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrKBNotFound
		}
		return nil, err
	}
	req := &types.KBAccessRequest{
		KnowledgeBaseID: kbID, RequesterUserID: who.UserID,
		RequesterTenantID: who.TenantID, OwnerTenantID: kb.TenantID,
		Permission: "viewer", Reason: reason,
	}
	// 应用层查重（可移植，PG 的部分唯一索引在库层兜底）：同人同库只允许一条 pending
	existing, err := s.requests.ListByRequester(ctx, who.UserID)
	if err != nil {
		return nil, err
	}
	for _, e := range existing {
		if e.KnowledgeBaseID == kbID && e.Status == string(types.KBAccessRequestPending) {
			return nil, ErrRequestAlreadyExists
		}
	}
	if err := s.requests.Create(ctx, req); err != nil {
		return nil, err
	}
	logger.Infof(ctx, "kb access request created: kb=%s requester=%s tenant=%d", kbID, who.UserID, who.TenantID)
	return req, nil
}

// Approve 库主租户管理员批准（状态机守卫在仓储层；审批落审计）。
func (s *KBTierAdminService) Approve(
	ctx context.Context, who AdminCaller, requestID string, reviewMessage string, expiresAt *time.Time,
) (*types.KBAccessRequest, error) {
	who = who.normalize()
	if !who.IsAdmin || who.TenantID == 0 {
		return nil, ErrForbidden
	}
	req, err := s.requests.GetByID(ctx, requestID)
	if err != nil {
		return nil, err
	}
	if req.OwnerTenantID != who.TenantID {
		return nil, ErrForbidden
	}
	approved, err := s.requests.Approve(ctx, requestID, who.UserID, reviewMessage, expiresAt)
	if err != nil {
		return nil, err
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID: who.TenantID, ActorUserID: who.UserID, ActorRole: "admin",
		Action: types.AuditAction("kb_access_request_approved"), ScopeType: "kb", ScopeID: approved.KnowledgeBaseID,
		TargetType: "user", TargetID: approved.RequesterUserID, TargetUserID: approved.RequesterUserID,
		Outcome: types.AuditOutcomeSuccess,
	}); err != nil {
		return approved, err
	}
	return approved, nil
}

// Reject 库主租户管理员拒绝。
func (s *KBTierAdminService) Reject(
	ctx context.Context, who AdminCaller, requestID string, reviewMessage string,
) (*types.KBAccessRequest, error) {
	who = who.normalize()
	if !who.IsAdmin || who.TenantID == 0 {
		return nil, ErrForbidden
	}
	req, err := s.requests.GetByID(ctx, requestID)
	if err != nil {
		return nil, err
	}
	if req.OwnerTenantID != who.TenantID {
		return nil, ErrForbidden
	}
	rejected, err := s.requests.Reject(ctx, requestID, who.UserID, reviewMessage)
	if err != nil {
		return nil, err
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID: who.TenantID, ActorUserID: who.UserID, ActorRole: "admin",
		Action: types.AuditAction("kb_access_request_rejected"), ScopeType: "kb", ScopeID: rejected.KnowledgeBaseID,
		TargetType: "user", TargetID: rejected.RequesterUserID, TargetUserID: rejected.RequesterUserID,
		Outcome: types.AuditOutcomeSuccess,
	}); err != nil {
		return rejected, err
	}
	return rejected, nil
}

// ListPendingForOwnerTenant 待审队列（库主租户管理员视角）。
func (s *KBTierAdminService) ListPendingForOwnerTenant(
	ctx context.Context, who AdminCaller,
) ([]*types.KBAccessRequest, error) {
	who = who.normalize()
	if !who.IsAdmin || who.TenantID == 0 {
		return nil, ErrForbidden
	}
	return s.requests.ListPendingForOwnerTenant(ctx, who.TenantID)
}

// HasApprovedGrant 读取路径的授权判定之一（A3）。
func (s *KBTierAdminService) HasApprovedGrant(ctx context.Context, userID string, kbID string) (bool, error) {
	return s.requests.HasApprovedGrant(ctx, userID, kbID)
}

// marshalDetails marshals audit details or returns "{}" on failure (best-effort).
func marshalDetails(v interface{}) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return raw
}
