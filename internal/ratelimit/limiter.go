// Package ratelimit provides a Redis-backed sliding-window rate limiter with a
// local in-memory fallback when Redis is unavailable (Lite / single-instance).
package ratelimit

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	localCleanupInterval   = time.Minute
	defaultLocalMaxEntries = 50000
)

// rateLimitScript atomically prunes expired ZSET members, checks the count,
// and conditionally records a new hit. Returns {allowed (1|0), retryAfterMs}.
var rateLimitScript = redis.NewScript(`
local key     = KEYS[1]
local now     = tonumber(ARGV[1])
local window  = tonumber(ARGV[2])
local maxReq  = tonumber(ARGV[3])
local member  = ARGV[4]

redis.call('ZREMRANGEBYSCORE', key, 0, now - window)
local count = redis.call('ZCARD', key)
if count < maxReq then
    redis.call('ZADD', key, now, member)
    redis.call('PEXPIRE', key, window + 1000)
    return {1, 0}
end
local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
local retryMs = window
if oldest ~= nil and #oldest >= 2 then
    local oldestTs = tonumber(oldest[2])
    if oldestTs ~= nil then
        retryMs = window - (now - oldestTs)
    end
end
if retryMs < 1000 then
    retryMs = 1000
end
return {0, retryMs}
`)

// Limiter enforces per-key sliding-window limits. max is evaluated per Allow
// call so callers (e.g. embed channels) can vary budgets without rebuilding
// the limiter.
type Limiter struct {
	mu         sync.RWMutex
	redis      *redis.Client
	local      *localLimiter
	keyPrefix  string
	window     time.Duration
	instanceID string
	seq        atomic.Uint64
}

// New constructs a limiter. keyPrefix should include a trailing delimiter
// (e.g. "embed:ratelimit:"). When redis is nil, only the local fallback runs.
func New(redisClient *redis.Client, keyPrefix string, window time.Duration, instanceID string) *Limiter {
	if window <= 0 {
		window = time.Minute
	}
	if instanceID == "" {
		instanceID = uuid.New().String()
	}
	return &Limiter{
		redis:      redisClient,
		local:      newLocalLimiter(),
		keyPrefix:  keyPrefix,
		window:     window,
		instanceID: instanceID,
	}
}

// SetRedis swaps or clears the backing Redis client safely under concurrent load.
func (l *Limiter) SetRedis(redisClient *redis.Client) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.redis = redisClient
	l.mu.Unlock()
}

func (l *Limiter) getRedis() *redis.Client {
	l.mu.RLock()
	r := l.redis
	l.mu.RUnlock()
	return r
}

// Allow reports whether key is within budget for the current window.
func (l *Limiter) Allow(ctx context.Context, key string, max int) bool {
	allowed, _ := l.AllowWithRetry(ctx, key, max)
	return allowed
}

// AllowWithRetry reports whether key is within budget for the current window and,
// when rejected, returns a positive Retry-After duration rounded up cleanly.
func (l *Limiter) AllowWithRetry(ctx context.Context, key string, max int) (bool, time.Duration) {
	if max <= 0 {
		return true, 0
	}
	if rdb := l.getRedis(); rdb != nil {
		allowed, retryAfter, err := l.redisAllow(ctx, rdb, key, max)
		if err == nil {
			return allowed, retryAfter
		}
	}
	return l.local.allowWithRetry(key, l.window, max)
}

func (l *Limiter) redisAllow(ctx context.Context, rdb *redis.Client, key string, max int) (bool, time.Duration, error) {
	redisKey := l.keyPrefix + key
	nowMs := time.Now().UnixMilli()
	windowMs := l.window.Milliseconds()
	seq := l.seq.Add(1)
	member := fmt.Sprintf("%s:%d:%d", l.instanceID, nowMs, seq)

	vals, err := rateLimitScript.Run(ctx, rdb,
		[]string{redisKey},
		nowMs, windowMs, max, member,
	).Int64Slice()
	if err != nil {
		return false, 0, err
	}
	if len(vals) == 0 {
		return false, time.Second, nil
	}
	if vals[0] == 1 {
		return true, 0, nil
	}
	retryMs := int64(1000)
	if len(vals) >= 2 && vals[1] > retryMs {
		retryMs = vals[1]
	}
	return false, time.Duration(retryMs) * time.Millisecond, nil
}

// StartCleanup runs periodic eviction for the local fallback map. No-op when
// only Redis is in use, but cheap to call either way.
func (l *Limiter) StartCleanup(stopCh <-chan struct{}) {
	l.local.startCleanup(l.window, stopCh)
}

type localEntry struct {
	mu         sync.Mutex
	timestamps []time.Time
	lastAccess time.Time
	deleted    bool
}

type localLimiter struct {
	entries    sync.Map // key -> *localEntry
	entryCount atomic.Int64
	evicting   atomic.Bool
	maxEntries int64
}

func newLocalLimiter() *localLimiter {
	return &localLimiter{maxEntries: defaultLocalMaxEntries}
}

func (l *localLimiter) evictForCapacityLocked(window time.Duration) {
	if !l.evicting.CompareAndSwap(false, true) {
		return
	}
	defer l.evicting.Store(false)

	cutoff := time.Now().Add(-window)
	l.entries.Range(func(key, val any) bool {
		entry := val.(*localEntry)
		entry.mu.Lock()
		allExpired := len(entry.timestamps) == 0
		if !allExpired {
			allExpired = true
			for _, t := range entry.timestamps {
				if t.After(cutoff) {
					allExpired = false
					break
				}
			}
		}
		if allExpired && !entry.deleted {
			entry.deleted = true
			if l.entries.CompareAndDelete(key, entry) {
				l.entryCount.Add(-1)
			}
		}
		entry.mu.Unlock()
		return true
	})

	maxCap := l.maxEntries
	if maxCap <= 0 || l.entryCount.Load() < maxCap {
		return
	}
	// If still at/above capacity with active buckets, evict a 10% batch to avoid per-request thrash.
	dropBatch := maxCap / 10
	if dropBatch < 1 {
		dropBatch = 1
	}
	targetCap := maxCap - dropBatch
	if targetCap < 0 {
		targetCap = 0
	}
	l.entries.Range(func(key, val any) bool {
		if l.entryCount.Load() <= targetCap {
			return false
		}
		entry := val.(*localEntry)
		entry.mu.Lock()
		if !entry.deleted {
			entry.deleted = true
			if l.entries.CompareAndDelete(key, entry) {
				l.entryCount.Add(-1)
			}
		}
		entry.mu.Unlock()
		return true
	})
}

func (l *localLimiter) allow(key string, window time.Duration, max int) bool {
	allowed, _ := l.allowWithRetry(key, window, max)
	return allowed
}

func (l *localLimiter) allowWithRetry(key string, window time.Duration, max int) (bool, time.Duration) {
	now := time.Now()
	cutoff := now.Add(-window)

	for {
		val, loaded := l.entries.Load(key)
		if !loaded {
			if l.maxEntries > 0 && l.entryCount.Load() >= l.maxEntries {
				l.evictForCapacityLocked(window)
			}
			fresh := &localEntry{lastAccess: now}
			var stored bool
			val, stored = l.entries.LoadOrStore(key, fresh)
			if !stored {
				l.entryCount.Add(1)
			}
		}
		entry := val.(*localEntry)

		entry.mu.Lock()
		if entry.deleted {
			entry.mu.Unlock()
			if l.entries.CompareAndDelete(key, entry) {
				l.entryCount.Add(-1)
			}
			continue
		}

		valid := entry.timestamps[:0]
		for _, t := range entry.timestamps {
			if t.After(cutoff) {
				valid = append(valid, t)
			}
		}
		entry.timestamps = valid
		entry.lastAccess = now

		if len(entry.timestamps) >= max {
			oldest := entry.timestamps[0]
			retryAfter := window - now.Sub(oldest)
			if retryAfter < time.Second {
				retryAfter = time.Second
			}
			entry.mu.Unlock()
			return false, retryAfter
		}
		entry.timestamps = append(entry.timestamps, now)
		entry.mu.Unlock()
		return true, 0
	}
}

func (l *localLimiter) startCleanup(window time.Duration, stopCh <-chan struct{}) {
	if window <= 0 {
		window = time.Minute
	}
	ticker := time.NewTicker(localCleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			cutoff := time.Now().Add(-window)
			l.entries.Range(func(key, val any) bool {
				entry := val.(*localEntry)
				entry.mu.Lock()
				allExpired := true
				for _, t := range entry.timestamps {
					if t.After(cutoff) {
						allExpired = false
						break
					}
				}
				if allExpired && !entry.deleted {
					entry.deleted = true
					if l.entries.CompareAndDelete(key, entry) {
						l.entryCount.Add(-1)
					}
				}
				entry.mu.Unlock()
				return true
			})
		case <-stopCh:
			return
		}
	}
}
