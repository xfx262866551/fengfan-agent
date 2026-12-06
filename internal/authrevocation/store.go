package authrevocation

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	defaultKeyPrefix   = "weknora:user_tokens_revoked_after:"
	defaultNegativeTTL = 250 * time.Millisecond
	defaultPositiveTTL = 7 * 24 * time.Hour
	redisOpTimeout     = 300 * time.Millisecond
	cleanupThreshold   = 4096
)

type cacheEntry struct {
	revokedUnix int64
	expiresAt   time.Time
	checkedAt   time.Time
	isPositive  bool
}

// Store 提供基于 Redis + 进程内短效本地表的用户令牌吊销水位检查（任务157/A83）。
//
// 多副本下 Redis 存 `tokens_revoked_after` Unix 秒级时间戳；负缓存仅保留 250ms，
// 确保员工被离职冻结后 1 秒内全实例拒绝旧 JWT。无 Redis（Lite/单测）时完全由
// 本地内存表与数据库 `users.tokens_revoked_after` 协同兜底。
type Store struct {
	redis       *redis.Client
	keyPrefix   string
	negativeTTL time.Duration
	positiveTTL time.Duration

	mu      sync.RWMutex
	entries map[string]cacheEntry
}

// NewStore 构造令牌吊销水位存储。redisClient 可为 nil。
func NewStore(redisClient *redis.Client) *Store {
	prefix := defaultKeyPrefix
	if ns := strings.TrimSpace(os.Getenv("WEKNORA_REDIS_NAMESPACE")); ns != "" {
		prefix = "weknora:" + ns + ":user_tokens_revoked_after:"
	}
	return &Store{
		redis:       redisClient,
		keyPrefix:   prefix,
		negativeTTL: defaultNegativeTTL,
		positiveTTL: defaultPositiveTTL,
		entries:     make(map[string]cacheEntry),
	}
}

// IsIssuedBeforeRevocation 判断签发时间为 iatUnix 的令牌是否在吊销水位之前（含同秒）。
//
// 采用 `<=` 是因为 JWT `iat` 精度为整秒：若登录与离职冻结发生在同一秒内，
// 必须立刻拒收已签发的旧令牌。
func IsIssuedBeforeRevocation(iatUnix int64, revokedAt time.Time) bool {
	if revokedAt.IsZero() {
		return false
	}
	if iatUnix <= 0 {
		return true
	}
	return iatUnix <= revokedAt.Unix()
}

// MarkRevoked 记录用户令牌吊销水位（本地立即生效，并尽力同步到 Redis）。
func (s *Store) MarkRevoked(ctx context.Context, userID string, revokedAt time.Time) error {
	if s == nil || strings.TrimSpace(userID) == "" || revokedAt.IsZero() {
		return nil
	}
	s.MarkLocal(userID, revokedAt)
	if s.redis == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
	defer cancel()
	return s.redis.Set(rctx, s.keyPrefix+userID, strconv.FormatInt(revokedAt.Unix(), 10), s.positiveTTL).Err()
}

// MarkLocal 仅写入进程内本地吊销水位表（常用于从 DB 回填后加速后续请求）。
func (s *Store) MarkLocal(userID string, revokedAt time.Time) {
	if s == nil || strings.TrimSpace(userID) == "" || revokedAt.IsZero() {
		return
	}
	revUnix := revokedAt.Unix()
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.entries[userID]; ok && cur.isPositive && cur.revokedUnix > revUnix {
		revUnix = cur.revokedUnix
	}
	if len(s.entries) >= cleanupThreshold {
		s.evictExpiredLocked(now)
	}
	s.entries[userID] = cacheEntry{
		revokedUnix: revUnix,
		expiresAt:   now.Add(s.positiveTTL),
		checkedAt:   now,
		isPositive:  true,
	}
}

// ClearLocal 清除用户本地缓存条目（主要用于测试或账号重新启用后）。
func (s *Store) ClearLocal(userID string) {
	if s == nil || strings.TrimSpace(userID) == "" {
		return
	}
	s.mu.Lock()
	delete(s.entries, userID)
	s.mu.Unlock()
}

// Clear 清除本地与 Redis 中的吊销缓存条目（用于账号重新启用或主动登出后同秒重登时刷新缓存）。
func (s *Store) Clear(ctx context.Context, userID string) error {
	if s == nil || strings.TrimSpace(userID) == "" {
		return nil
	}
	s.ClearLocal(userID)
	if s.redis == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
	defer cancel()
	return s.redis.Del(rctx, s.keyPrefix+userID).Err()
}

// IsRevoked 检查给定用户与 iatUnix 的令牌是否已被吊销。
func (s *Store) IsRevoked(ctx context.Context, userID string, iatUnix int64) bool {
	if s == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	now := time.Now()
	s.mu.RLock()
	entry, ok := s.entries[userID]
	s.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		if entry.isPositive {
			if iatUnix <= 0 || iatUnix <= entry.revokedUnix {
				return true
			}
			// 账号重启用后再登录产生的新 JWT（iatUnix > revokedUnix）：若超过短效回查窗口则回查 Redis。
			if s.redis == nil || now.Sub(entry.checkedAt) < s.negativeTTL {
				return false
			}
		} else {
			return false
		}
	}

	if s.redis == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
	defer cancel()

	raw, err := s.redis.Get(rctx, s.keyPrefix+userID).Result()
	if err == nil {
		revUnix, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if parseErr == nil && revUnix > 0 {
			s.MarkLocal(userID, time.Unix(revUnix, 0).UTC())
			return iatUnix <= 0 || iatUnix <= revUnix
		}
		return false
	}
	if err == redis.Nil {
		s.mu.Lock()
		if len(s.entries) >= cleanupThreshold {
			s.evictExpiredLocked(now)
		}
		s.entries[userID] = cacheEntry{
			expiresAt:  now.Add(s.negativeTTL),
			checkedAt:  now,
			isPositive: false,
		}
		s.mu.Unlock()
		return false
	}
	return false
}

func (s *Store) evictExpiredLocked(now time.Time) {
	for k, v := range s.entries {
		if !now.Before(v.expiresAt) {
			delete(s.entries, k)
		}
	}
}
