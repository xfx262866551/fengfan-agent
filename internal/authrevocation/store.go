package authrevocation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	defaultKeyPrefix        = "weknora:user_tokens_revoked_after:"
	defaultIssuedMaxPrefix  = "weknora:user_tokens_issued_max:"
	defaultRevokedTokPrefix = "weknora:revoked_token:"
	defaultUserEpochPrefix  = "weknora:user_cache_epoch:"
	defaultNegativeTTL      = 250 * time.Millisecond
	defaultPositiveTTL      = 7 * 24 * time.Hour
	redisOpTimeout          = 300 * time.Millisecond
	cleanupThreshold        = 4096
)

type cacheEntry struct {
	revokedNano int64
	expiresAt   time.Time
	checkedAt   time.Time
	isPositive  bool
}

type epochEntry struct {
	epoch     int64
	checkedAt time.Time
}

type tokenRevokeEntry struct {
	revoked   bool
	expiresAt time.Time
}

var markRevokedMonotonicScript = redis.NewScript(`
local cur = redis.call('GET', KEYS[1])
local nxt = ARGV[1]
if (not cur) or (#nxt > #cur) or (#nxt == #cur and nxt > cur) then
  redis.call('SET', KEYS[1], nxt, 'PX', ARGV[2])
  return nxt
end
return cur
`)

// Store 提供基于 Redis + 进程内短效本地表的用户令牌吊销水位检查（任务157/A83）。
//
// 多副本下 Redis 存 `tokens_revoked_after` Unix 秒级时间戳；负缓存仅保留 250ms，
// 确保员工被离职冻结后 1 秒内全实例拒绝旧 JWT。无 Redis（Lite/单测）时完全由
// 本地内存表与数据库 `users.tokens_revoked_after` 协同兜底。
type Store struct {
	redis        *redis.Client
	keyPrefix    string
	issuedPrefix string
	tokKeyPrefix string
	epochPrefix  string
	negativeTTL  time.Duration
	positiveTTL  time.Duration

	mu            sync.RWMutex
	entries       map[string]cacheEntry
	revokedTokens map[string]tokenRevokeEntry
	userEpochs    map[string]epochEntry
}

// NewStore 构造令牌吊销水位存储。redisClient 可为 nil。
func NewStore(redisClient *redis.Client) *Store {
	prefix := defaultKeyPrefix
	issPrefix := defaultIssuedMaxPrefix
	tokPrefix := defaultRevokedTokPrefix
	epPrefix := defaultUserEpochPrefix
	if ns := strings.TrimSpace(os.Getenv("WEKNORA_REDIS_NAMESPACE")); ns != "" {
		prefix = "weknora:" + ns + ":user_tokens_revoked_after:"
		issPrefix = "weknora:" + ns + ":user_tokens_issued_max:"
		tokPrefix = "weknora:" + ns + ":revoked_token:"
		epPrefix = "weknora:" + ns + ":user_cache_epoch:"
	}
	return &Store{
		redis:         redisClient,
		keyPrefix:     prefix,
		issuedPrefix:  issPrefix,
		tokKeyPrefix:  tokPrefix,
		epochPrefix:   epPrefix,
		negativeTTL:   defaultNegativeTTL,
		positiveTTL:   defaultPositiveTTL,
		entries:       make(map[string]cacheEntry),
		revokedTokens: make(map[string]tokenRevokeEntry),
		userEpochs:    make(map[string]epochEntry),
	}
}

var monotonicAuthNano atomic.Int64

// NextMonotonicNano returns a strictly increasing UTC UnixNano timestamp so consecutive
// token minting and revocation operations within the same OS clock tick never collide.
func NextMonotonicNano() int64 {
	now := time.Now().UTC().UnixNano()
	for {
		prev := monotonicAuthNano.Load()
		next := now
		if next <= prev {
			next = prev + 1
		}
		if monotonicAuthNano.CompareAndSwap(prev, next) {
			return next
		}
	}
}

func normalizeTimestampToNano(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	// Values <= 1e12 are Unix seconds; convert to end-of-second nanoseconds for conservative comparison.
	if ts <= 1_000_000_000_000 {
		return ts*1_000_000_000 + 999_999_999
	}
	return ts
}

func normalizeIssuedToNano(iat int64) int64 {
	if iat <= 0 {
		return 0
	}
	if iat <= 1_000_000_000_000 {
		return iat * 1_000_000_000
	}
	return iat
}

// IsIssuedBeforeRevocation 判断签发时间为 iat（秒或纳秒）的令牌是否在吊销水位之前（含同秒/同纳秒）。
func IsIssuedBeforeRevocation(iat int64, revokedAt time.Time) bool {
	if revokedAt.IsZero() {
		return false
	}
	if iat <= 0 {
		return true
	}
	// If iat is coarse Unix seconds, compare at second granularity (`<=`); if iat is UnixNano, compare exact nanos!
	if iat <= 1_000_000_000_000 {
		return iat <= revokedAt.Unix()
	}
	return iat <= revokedAt.UnixNano()
}

func compareIssuedAgainstWatermarkNano(iat int64, revokedNano int64) bool {
	if revokedNano <= 0 {
		return false
	}
	if iat <= 0 {
		return true
	}
	if iat <= 1_000_000_000_000 {
		return iat <= (revokedNano / 1_000_000_000)
	}
	return iat <= revokedNano
}

func advanceMonotonicFloor(minNano int64) int64 {
	for {
		prev := monotonicAuthNano.Load()
		next := minNano
		if prev >= next {
			next = prev + 1
		}
		if monotonicAuthNano.CompareAndSwap(prev, next) {
			return next
		}
	}
}

func (s *Store) maxClusterTimestampForUser(ctx context.Context, userID string) int64 {
	var maxVal int64
	s.mu.RLock()
	if cur, ok := s.entries[userID]; ok && cur.isPositive && cur.revokedNano > maxVal {
		maxVal = cur.revokedNano
	}
	s.mu.RUnlock()
	if s.redis != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
		if vals, err := s.redis.MGet(rctx, s.keyPrefix+userID, s.issuedPrefix+userID).Result(); err == nil {
			for _, item := range vals {
				raw, ok := item.(string)
				if !ok {
					continue
				}
				if parsed, pErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); pErr == nil && parsed > 0 {
					if w := normalizeTimestampToNano(parsed); w > maxVal {
						maxVal = w
					}
				}
			}
		}
		cancel()
	}
	return maxVal
}

// NextIssuedNanoForUser returns a strictly monotonic UTC UnixNano timestamp guaranteed to exceed
// any active local or Redis revocation/issued watermark for userID, and records `issued_max` in Redis
// so a subsequent revocation on a clock-lagging pod still revokes this token cleanly.
func (s *Store) NextIssuedNanoForUser(ctx context.Context, userID string) int64 {
	n := NextMonotonicNano()
	if s == nil || strings.TrimSpace(userID) == "" {
		return n
	}
	watermark := s.maxClusterTimestampForUser(ctx, userID)
	if watermark >= n {
		n = advanceMonotonicFloor(watermark + 1)
	}
	if s.redis != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
		_ = markRevokedMonotonicScript.Run(
			rctx,
			s.redis,
			[]string{s.issuedPrefix + userID},
			strconv.FormatInt(n, 10),
			s.positiveTTL.Milliseconds(),
		).Err()
		cancel()
	}
	return n
}

// NextRevocationTimeForUser returns a UTC timestamp >= max(wallClock, lastRevoked, lastIssued)
// so revocations on NTP-lagging pods still invalidate tokens minted after an ahead-pod event.
func (s *Store) NextRevocationTimeForUser(ctx context.Context, userID string) time.Time {
	n := NextMonotonicNano()
	if s != nil && strings.TrimSpace(userID) != "" {
		if clusterMax := s.maxClusterTimestampForUser(ctx, userID); clusterMax >= n {
			n = advanceMonotonicFloor(clusterMax + 1)
		}
	}
	return time.Unix(0, n).UTC()
}

// MarkRevoked 记录用户令牌吊销水位（单调纳秒级，本地立即生效并通过原子脚本无损十进制比较同步到 Redis）。
func (s *Store) MarkRevoked(ctx context.Context, userID string, revokedAt time.Time) error {
	if s == nil || strings.TrimSpace(userID) == "" || revokedAt.IsZero() {
		return nil
	}
	revNano := revokedAt.UnixNano()
	s.MarkLocal(userID, revokedAt)
	if s.redis == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
	defer cancel()
	return markRevokedMonotonicScript.Run(
		rctx,
		s.redis,
		[]string{s.keyPrefix + userID},
		strconv.FormatInt(revNano, 10),
		s.positiveTTL.Milliseconds(),
	).Err()
}

// MarkLocal 仅写入进程内本地吊销水位表（常用于从 DB 回填后加速后续请求）。
func (s *Store) MarkLocal(userID string, revokedAt time.Time) {
	if s == nil || strings.TrimSpace(userID) == "" || revokedAt.IsZero() {
		return
	}
	revNano := revokedAt.UnixNano()
	if revNano <= 0 {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.entries[userID]; ok && cur.isPositive && cur.revokedUnixNano() > revNano {
		revNano = cur.revokedUnixNano()
	}
	if len(s.entries) >= cleanupThreshold {
		s.evictExpiredLocked(now)
	}
	s.entries[userID] = cacheEntry{
		revokedNano: revNano,
		expiresAt:   now.Add(s.positiveTTL),
		checkedAt:   now,
		isPositive:  true,
	}
}

func (e cacheEntry) revokedUnixNano() int64 {
	return e.revokedNano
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

// IsRevoked 检查给定用户与 iat（Unix 秒或 UnixNano 纳秒）的令牌是否已被吊销。
func (s *Store) IsRevoked(ctx context.Context, userID string, iat int64) bool {
	if s == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	now := time.Now()
	s.mu.RLock()
	entry, ok := s.entries[userID]
	s.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		if entry.isPositive {
			if s.redis == nil || now.Sub(entry.checkedAt) < s.negativeTTL {
				return compareIssuedAgainstWatermarkNano(iat, entry.revokedNano)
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
		parsed, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if parseErr == nil && parsed > 0 {
			revNano := normalizeTimestampToNano(parsed)
			s.MarkLocal(userID, time.Unix(0, revNano).UTC())
			return compareIssuedAgainstWatermarkNano(iat, revNano)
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
	if ok && now.Before(entry.expiresAt) && entry.isPositive {
		return compareIssuedAgainstWatermarkNano(iat, entry.revokedNano)
	}
	return false
}

func tokenHashHex(tokenString string) string {
	sum := sha256.Sum256([]byte(tokenString))
	return hex.EncodeToString(sum[:])
}

// MarkTokenRevoked records a single revoked token hash locally and in Redis so peer replicas
// immediately bypass any short-TTL validatedTokenCache entry on RevokeToken / RefreshToken.
func (s *Store) MarkTokenRevoked(ctx context.Context, tokenString string, ttl time.Duration) {
	if s == nil || strings.TrimSpace(tokenString) == "" {
		return
	}
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	h := tokenHashHex(tokenString)
	now := time.Now()
	s.mu.Lock()
	if len(s.revokedTokens) >= cleanupThreshold {
		for k, entry := range s.revokedTokens {
			if !now.Before(entry.expiresAt) {
				delete(s.revokedTokens, k)
			}
		}
	}
	s.revokedTokens[h] = tokenRevokeEntry{revoked: true, expiresAt: now.Add(ttl)}
	s.mu.Unlock()
	if s.redis != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
		defer cancel()
		_ = s.redis.Set(rctx, s.tokKeyPrefix+h, "1", ttl).Err()
	}
}

// IsTokenRevoked checks whether an individual token was revoked locally or across replicas
// (with a 250ms negative cache so normal unrevoked traffic incurs zero per-request Redis RTT).
func (s *Store) IsTokenRevoked(ctx context.Context, tokenString string) bool {
	if s == nil || strings.TrimSpace(tokenString) == "" {
		return false
	}
	h := tokenHashHex(tokenString)
	now := time.Now()
	s.mu.RLock()
	entry, ok := s.revokedTokens[h]
	s.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.revoked
	}
	if s.redis == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
	defer cancel()
	n, err := s.redis.Exists(rctx, s.tokKeyPrefix+h).Result()
	if err == nil {
		revoked := n > 0
		ttl := s.negativeTTL
		if revoked {
			ttl = 30 * time.Second
		}
		s.mu.Lock()
		if len(s.revokedTokens) >= cleanupThreshold {
			for k, e := range s.revokedTokens {
				if !now.Before(e.expiresAt) {
					delete(s.revokedTokens, k)
				}
			}
		}
		s.revokedTokens[h] = tokenRevokeEntry{revoked: revoked, expiresAt: now.Add(ttl)}
		s.mu.Unlock()
		return revoked
	}
	if ok && entry.revoked {
		return true
	}
	return false
}

// BumpUserCacheEpoch increments a per-user cache epoch in local memory and Redis so privilege/profile
// mutations (such as RevokeSystemAdmin or UpdateUser) invalidate peer-replica user caches within <250ms.
func (s *Store) BumpUserCacheEpoch(ctx context.Context, userID string) {
	if s == nil || strings.TrimSpace(userID) == "" {
		return
	}
	now := time.Now()
	var next int64
	if s.redis != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
		val, err := s.redis.Incr(rctx, s.epochPrefix+userID).Result()
		if err == nil {
			_ = s.redis.Expire(rctx, s.epochPrefix+userID, 24*time.Hour).Err()
			next = val
		}
		cancel()
	}
	s.mu.Lock()
	cur := s.userEpochs[userID].epoch
	if next <= cur {
		next = cur + 1
	}
	s.userEpochs[userID] = epochEntry{epoch: next, checkedAt: now}
	s.mu.Unlock()
}

// UserCacheEpoch returns the current user cache epoch (refreshing from Redis every negativeTTL).
func (s *Store) UserCacheEpoch(ctx context.Context, userID string) int64 {
	if s == nil || strings.TrimSpace(userID) == "" {
		return 0
	}
	now := time.Now()
	s.mu.RLock()
	cur, ok := s.userEpochs[userID]
	s.mu.RUnlock()
	if ok && (s.redis == nil || now.Sub(cur.checkedAt) < s.negativeTTL) {
		return cur.epoch
	}
	if s.redis == nil {
		return cur.epoch
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(ctx, redisOpTimeout)
	defer cancel()
	raw, err := s.redis.Get(rctx, s.epochPrefix+userID).Result()
	var ep int64
	if err == nil {
		ep, _ = strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	} else if err != redis.Nil {
		ep = cur.epoch
	}
	s.mu.Lock()
	if len(s.userEpochs) >= cleanupThreshold {
		for k, v := range s.userEpochs {
			if now.Sub(v.checkedAt) > time.Hour {
				delete(s.userEpochs, k)
			}
		}
	}
	s.userEpochs[userID] = epochEntry{epoch: ep, checkedAt: now}
	s.mu.Unlock()
	return ep
}

func (s *Store) evictExpiredLocked(now time.Time) {
	for k, v := range s.entries {
		if !now.Before(v.expiresAt) {
			delete(s.entries, k)
		}
	}
}
