package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

var (
	// ErrInvalidIdentity 身份映射参数非法（source/user 缺失或 source 不受支持）。
	ErrInvalidIdentity = errors.New("external identity: source must be dingtalk/feishu/wecom and external_user_id/user_id are required")
	// ErrIdentityAlreadyBound 该外部账号（external_user_id 或 union_id）已绑定其他平台账号。
	ErrIdentityAlreadyBound = errors.New("该外部账号已绑定其他平台账号，请先解绑后再试")
	// ErrUserAlreadyBound 当前平台账号已绑定其他同渠道外部账号。
	ErrUserAlreadyBound = errors.New("当前平台账号已绑定其他同渠道外部账号，请先解除原绑定")
	// ErrCannotUnbindOnlyLogin 纯 SSO 无本地密码用户在仅剩最后一个外部账号时禁止解绑，防止账号锁死。
	ErrCannotUnbindOnlyLogin = errors.New("您当前尚未设置本地登录密码，无法解绑唯一的外部登录账号；请先设置密码后再解绑")
	// ErrIdentityNotFound 未找到对应的外部账号绑定记录。
	ErrIdentityNotFound = errors.New("未找到对应的外部账号绑定记录")
)

// ExternalIdentityService 管理渠道外部身份到内部用户的映射（任务10/16/132）：
// 严格 1 对 1 双向唯一绑定，支持自助绑定/解绑与管理员管理，并保护纯 SSO 用户不被锁死。
type ExternalIdentityService struct {
	repo  interfaces.ExternalIdentityRepository
	users interfaces.UserRepository
	audit interfaces.AuditLogService
}

// NewExternalIdentityService constructs the service.
func NewExternalIdentityService(repo interfaces.ExternalIdentityRepository) *ExternalIdentityService {
	return &ExternalIdentityService{repo: repo}
}

// WithUserRepository injects UserRepository for OidcOnlyLogin lockout protection and audit tenant lookup.
func (s *ExternalIdentityService) WithUserRepository(users interfaces.UserRepository) *ExternalIdentityService {
	s.users = users
	return s
}

// WithAuditService injects AuditLogService for identity.bound / identity.unbound auditing.
func (s *ExternalIdentityService) WithAuditService(audit interfaces.AuditLogService) *ExternalIdentityService {
	s.audit = audit
	return s
}

// 支持的渠道源（与 external_identities.source 一致）。
func supportedIdentitySource(source string) bool {
	switch source {
	case "dingtalk", "feishu", "wecom":
		return true
	default:
		return false
	}
}

// Upsert 建立或幂等刷新一条外部身份映射（仅管理员），严格执行双向 1 对 1。
func (s *ExternalIdentityService) Upsert(
	ctx context.Context, who AdminCaller,
	source, externalUserID, unionID, userID, orgNodeExternalID string,
) (*types.ExternalIdentity, error) {
	who = who.normalize()
	if !who.IsAdmin {
		return nil, ErrForbidden
	}
	return s.bindStrict(ctx, who.UserID, "admin", who.TenantID,
		userID, source, externalUserID, unionID, orgNodeExternalID, "admin")
}

// BindForUser 为指定平台用户自助绑定一条外部账号映射，严格执行双向 1 对 1。
func (s *ExternalIdentityService) BindForUser(
	ctx context.Context, userID, source, externalUserID, unionID, orgNodeExternalID string,
) (*types.ExternalIdentity, error) {
	caller := types.CallerFromContext(ctx)
	actorID := caller.UserID
	if strings.TrimSpace(actorID) == "" {
		actorID = strings.TrimSpace(userID)
	}
	actorRole := string(caller.Role)
	if actorRole == "" {
		actorRole = "self"
	}
	return s.bindStrict(ctx, actorID, actorRole, caller.TenantID,
		userID, source, externalUserID, unionID, orgNodeExternalID, "self")
}

func (s *ExternalIdentityService) bindStrict(
	ctx context.Context,
	actorUserID, actorRole string,
	tenantID uint64,
	userID, source, externalUserID, unionID, orgNodeExternalID, via string,
) (*types.ExternalIdentity, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	externalUserID = strings.TrimSpace(externalUserID)
	unionID = strings.TrimSpace(unionID)
	userID = strings.TrimSpace(userID)
	orgNodeExternalID = strings.TrimSpace(orgNodeExternalID)
	if !supportedIdentitySource(source) || externalUserID == "" || userID == "" {
		return nil, ErrInvalidIdentity
	}

	if err := s.checkExternalAccountConflict(ctx, userID, source, externalUserID, unionID); err != nil {
		return nil, err
	}

	existingByUser, err := s.repo.FindByUserAndSource(ctx, userID, source)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if existingByUser != nil {
		if existingByUser.ExternalUserID != externalUserID {
			return nil, ErrUserAlreadyBound
		}
		if unionID != "" && existingByUser.ExternalUnionID != "" && existingByUser.ExternalUnionID != unionID {
			return nil, ErrUserAlreadyBound
		}
		// 同一用户同一外部账号：幂等刷新非空字段。
		mergedUnionID := existingByUser.ExternalUnionID
		if unionID != "" {
			mergedUnionID = unionID
		}
		mergedOrgNode := existingByUser.OrgNodeExternalID
		if orgNodeExternalID != "" {
			mergedOrgNode = orgNodeExternalID
		}
		identity := &types.ExternalIdentity{
			ID:                existingByUser.ID,
			UserID:            userID,
			Source:            source,
			ExternalUserID:    externalUserID,
			ExternalUnionID:   mergedUnionID,
			OrgNodeExternalID: mergedOrgNode,
			SyncedAt:          timeNowPtr(),
		}
		if err := s.repo.Upsert(ctx, identity); err != nil {
			if mapped := s.mapWriteConflict(ctx, err, userID, source, externalUserID, unionID); mapped != nil {
				return nil, mapped
			}
			return nil, err
		}
		s.emitAudit(ctx, actorUserID, actorRole, tenantID, types.AuditActionIdentityBound, identity, via)
		return identity, nil
	}

	identity := &types.ExternalIdentity{
		UserID:            userID,
		Source:            source,
		ExternalUserID:    externalUserID,
		ExternalUnionID:   unionID,
		OrgNodeExternalID: orgNodeExternalID,
		SyncedAt:          timeNowPtr(),
	}
	if err := s.repo.Create(ctx, identity); err != nil {
		if mapped := s.mapWriteConflict(ctx, err, userID, source, externalUserID, unionID); mapped != nil {
			return nil, mapped
		}
		return nil, err
	}
	s.emitAudit(ctx, actorUserID, actorRole, tenantID, types.AuditActionIdentityBound, identity, via)
	return identity, nil
}

func (s *ExternalIdentityService) checkExternalAccountConflict(
	ctx context.Context, targetUserID, source, externalUserID, unionID string,
) error {
	byExt, err := s.repo.FindByExternalUserID(ctx, source, externalUserID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if byExt != nil && byExt.UserID != targetUserID {
		return ErrIdentityAlreadyBound
	}
	if unionID != "" {
		byUnion, err := s.repo.FindByUnionID(ctx, source, unionID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if byUnion != nil {
			if byUnion.UserID != targetUserID {
				return ErrIdentityAlreadyBound
			}
			if byUnion.ExternalUserID != externalUserID {
				return ErrUserAlreadyBound
			}
		}
	}
	return nil
}

func (s *ExternalIdentityService) mapWriteConflict(
	ctx context.Context, err error, targetUserID, source, externalUserID, unionID string,
) error {
	if errors.Is(err, repository.ErrExternalIdentityConflict) {
		if checkErr := s.checkExternalAccountConflict(ctx, targetUserID, source, externalUserID, unionID); checkErr != nil {
			return checkErr
		}
		return ErrUserAlreadyBound
	}
	if !isUniqueConstraintError(err) {
		return nil
	}
	if checkErr := s.checkExternalAccountConflict(ctx, targetUserID, source, externalUserID, unionID); checkErr != nil {
		return checkErr
	}
	byUser, findErr := s.repo.FindByUserAndSource(ctx, targetUserID, source)
	if findErr == nil && byUser != nil {
		if byUser.ExternalUserID != externalUserID || (unionID != "" && byUser.ExternalUnionID != "" && byUser.ExternalUnionID != unionID) {
			return ErrUserAlreadyBound
		}
	}
	return ErrIdentityAlreadyBound
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "sqlstate 23505") ||
		strings.Contains(msg, "1062")
}

// List 列出某渠道源的映射（仅管理员）。
func (s *ExternalIdentityService) List(
	ctx context.Context, who AdminCaller, source string, limit int,
) ([]*types.ExternalIdentity, error) {
	if !who.normalize().IsAdmin {
		return nil, ErrForbidden
	}
	source = strings.ToLower(strings.TrimSpace(source))
	if !supportedIdentitySource(source) {
		return nil, ErrInvalidIdentity
	}
	return s.repo.ListBySource(ctx, source, limit)
}

// ListMine 列出当前用户自己名下已绑定的所有外部身份映射。
func (s *ExternalIdentityService) ListMine(ctx context.Context, userID string) ([]*types.ExternalIdentity, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, ErrInvalidIdentity
	}
	return s.repo.ListByUser(ctx, userID)
}

// UnbindMine 用户自助解绑指定渠道的外部账号；若用户尚未设置本地密码且仅剩此唯一外部登录方式则拒绝。
func (s *ExternalIdentityService) UnbindMine(ctx context.Context, userID, source string) error {
	userID = strings.TrimSpace(userID)
	source = strings.ToLower(strings.TrimSpace(source))
	if userID == "" || !supportedIdentitySource(source) {
		return ErrInvalidIdentity
	}
	target, err := s.repo.FindByUserAndSource(ctx, userID, source)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrIdentityNotFound
		}
		return err
	}
	if err := s.ensureCanUnbind(ctx, userID, target.ID); err != nil {
		return err
	}
	affected, err := s.repo.DeleteByUserAndSource(ctx, userID, source)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrIdentityNotFound
	}
	caller := types.CallerFromContext(ctx)
	actorRole := string(caller.Role)
	if actorRole == "" {
		actorRole = "self"
	}
	s.emitAudit(ctx, userID, actorRole, caller.TenantID, types.AuditActionIdentityUnbound, target, "self")
	return nil
}

// UnbindByAdmin 管理员按绑定记录 ID 解绑外部身份映射，同样遵守防锁死保护。
func (s *ExternalIdentityService) UnbindByAdmin(ctx context.Context, who AdminCaller, identityID string) error {
	who = who.normalize()
	if !who.IsAdmin {
		return ErrForbidden
	}
	identityID = strings.TrimSpace(identityID)
	if identityID == "" {
		return ErrInvalidIdentity
	}
	target, err := s.repo.FindByID(ctx, identityID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrIdentityNotFound
		}
		return err
	}
	if err := s.ensureCanUnbind(ctx, target.UserID, target.ID); err != nil {
		return err
	}
	if err := s.repo.DeleteByID(ctx, target.ID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrIdentityNotFound
		}
		return err
	}
	s.emitAudit(ctx, who.UserID, "admin", who.TenantID, types.AuditActionIdentityUnbound, target, "admin")
	return nil
}

func (s *ExternalIdentityService) ensureCanUnbind(ctx context.Context, userID, targetIdentityID string) error {
	bindings, err := s.repo.ListByUser(ctx, userID)
	if err != nil {
		return err
	}
	remaining := 0
	for _, b := range bindings {
		if b != nil && b.ID != targetIdentityID {
			remaining++
		}
	}
	if remaining > 0 || s.users == nil {
		return nil
	}
	user, err := s.users.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if user != nil && user.Preferences.OidcOnlyLogin != nil && *user.Preferences.OidcOnlyLogin {
		return ErrCannotUnbindOnlyLogin
	}
	return nil
}

func (s *ExternalIdentityService) emitAudit(
	ctx context.Context,
	actorUserID, actorRole string,
	tenantID uint64,
	action types.AuditAction,
	identity *types.ExternalIdentity,
	via string,
) {
	if s.audit == nil || identity == nil {
		return
	}
	if tenantID == 0 {
		if ctxTenantID, ok := types.TenantIDFromContext(ctx); ok && ctxTenantID > 0 {
			tenantID = ctxTenantID
		} else if s.users != nil && identity.UserID != "" {
			if user, err := s.users.GetUserByID(ctx, identity.UserID); err == nil && user != nil {
				tenantID = user.TenantID
			}
		}
	}
	details, _ := json.Marshal(map[string]string{
		"source":            identity.Source,
		"external_user_id":  identity.ExternalUserID,
		"external_union_id": identity.ExternalUnionID,
		"via":               via,
	})
	entry := &types.AuditLog{
		TenantID:     tenantID,
		ActorUserID:  actorUserID,
		ActorRole:    actorRole,
		Action:       action,
		ScopeType:    "identity",
		ScopeID:      identity.ID,
		TargetType:   "external_identity",
		TargetID:     identity.ID,
		TargetUserID: identity.UserID,
		Outcome:      types.AuditOutcomeSuccess,
		Details:      types.JSON(details),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "external identity audit %s failed: %v", action, err)
	}
}
