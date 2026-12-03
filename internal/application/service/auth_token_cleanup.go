package service

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// AuthTokenRetentionGracePeriod 已吊销或已过期的认证令牌保留宽限期（#29：7 天后清理）。
const AuthTokenRetentionGracePeriod = 7 * 24 * time.Hour

// AuthTokenCleaner 定期清理已吊销且超过宽限期或已过期超期的 auth_tokens 行（#29）。
type AuthTokenCleaner struct {
	db  *gorm.DB
	now func() time.Time
}

// NewAuthTokenCleaner 构造认证令牌清理器。
func NewAuthTokenCleaner(db *gorm.DB) *AuthTokenCleaner {
	return &AuthTokenCleaner{
		db:  db,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// CleanupExpiredAuthTokens 删除已吊销且 updated_at 早于 7 天前、或 expires_at 早于 7 天前的令牌。
func (c *AuthTokenCleaner) CleanupExpiredAuthTokens(ctx context.Context) (int64, error) {
	if c == nil || c.db == nil {
		return 0, nil
	}
	cutoff := c.now().UTC().Add(-AuthTokenRetentionGracePeriod)
	res := c.db.WithContext(ctx).
		Where("(is_revoked = ? AND updated_at < ?) OR expires_at < ?", true, cutoff, cutoff).
		Delete(&types.AuthToken{})
	return res.RowsAffected, res.Error
}
