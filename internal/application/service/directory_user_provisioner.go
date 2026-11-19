package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// DirectoryUserProvisioner 是通讯录同步的用户落库实现（任务6）：
//   - 已映射的 (source, external_user_id) 直接复用；
//   - 未映射的按 SSO-only 账号建档（tenantless，随机密码，登录走 SSO）。
//
// 建档邮箱为确定性合成地址，重复同步幂等（唯一冲突时按邮箱取回）。
type DirectoryUserProvisioner struct {
	users      interfaces.UserService
	identities interfaces.ExternalIdentityRepository
}

// NewDirectoryUserProvisioner constructs the provisioner.
func NewDirectoryUserProvisioner(
	users interfaces.UserService, identities interfaces.ExternalIdentityRepository,
) *DirectoryUserProvisioner {
	return &DirectoryUserProvisioner{users: users, identities: identities}
}

// ProvisionUser resolves or creates the internal user for one external identity.
func (p *DirectoryUserProvisioner) ProvisionUser(
	ctx context.Context, source, externalUserID, displayName string,
) (string, bool, error) {
	if ident, err := p.identities.FindByExternalUserID(ctx, source, externalUserID); err == nil && ident != nil {
		return ident.UserID, false, nil
	}
	username := directoryUsername(source, externalUserID)
	email := directoryEmail(source, externalUserID)
	user, err := p.users.Register(ctx, &types.RegisterRequest{
		Username: username,
		Email:    email,
		// SSO-only 账号：随机密码，外部渠道登录后由 SSO 换取 token。
		Password:           uuid.NewString(),
		TenantProvisioning: types.TenantProvisioningTenantless,
	})
	if err != nil {
		// 并发/重复同步：账号已存在时按邮箱取回
		if existing, getErr := p.users.GetUserByEmail(ctx, email); getErr == nil && existing != nil {
			return existing.ID, false, nil
		}
		return "", false, fmt.Errorf("provision user %s/%s: %w", source, externalUserID, err)
	}
	return user.ID, true, nil
}

// directoryUsername builds a stable, charset-safe username (max 50 chars).
func directoryUsername(source, externalUserID string) string {
	raw := source + "_" + externalUserID
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
		if b.Len() >= 50 {
			break
		}
	}
	return b.String()
}

// directoryEmail builds a deterministic synthetic address for the account.
func directoryEmail(source, externalUserID string) string {
	sum := sha256.Sum256([]byte(source + ":" + externalUserID))
	return fmt.Sprintf("%s-%s@directory.local", source, hex.EncodeToString(sum[:6]))
}
