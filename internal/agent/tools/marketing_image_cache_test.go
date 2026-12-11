package tools

// Regression lock for B-2 (docs/production-readiness-crosscheck.md).
//
// The "last generated image" cache is shared through Redis so that a multi-replica
// deployment can serve reference_image="last" across pods. Each entry may be up to
// 8 MiB and lives for two hours, and the store is configured with
// --maxmemory-policy noeviction. Before this fix nothing bounded the *number* of
// entries: roughly 50–130 image-generating sessions were enough to fill a 200 MB
// Helm Redis, after which every write failed — taking the Asynq queue, the SSE
// stream manager, distributed locks and rate limiters with it.
//
// The fix bounds admission with a shared counter. These tests pin the bound.

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestRedis(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return mr, client
}

// The cap is enforced on the shared counter, not per entry.
func TestRedisSetIfUnderCapStopsAtCap(t *testing.T) {
	_, rdb := newTestRedis(t)
	ctx := context.Background()
	payload := []byte("x")

	written := 0
	for i := 0; i < lastImageCacheMaxSessions+10; i++ {
		key := lastImageCacheRedisPrefix + "session-" + itoa(i)
		if redisSetIfUnderCap(ctx, rdb, key, payload, time.Hour) {
			written++
		}
	}

	if written != lastImageCacheMaxSessions {
		t.Fatalf("wrote %d entries, want exactly the cap %d", written, lastImageCacheMaxSessions)
	}
}

// A full cache must not grow the counter further; otherwise the counter silently
// drifts upward and the cache never admits again even after entries expire.
func TestRedisSetIfUnderCapDoesNotInflateCounterWhenFull(t *testing.T) {
	_, rdb := newTestRedis(t)
	ctx := context.Background()

	for i := 0; i < lastImageCacheMaxSessions; i++ {
		redisSetIfUnderCap(ctx, rdb, lastImageCacheRedisPrefix+itoa(i), []byte("x"), time.Hour)
	}
	before, err := rdb.Get(ctx, lastImageCacheRedisSeenKey).Int()
	if err != nil {
		t.Fatalf("counter missing after filling the cache: %v", err)
	}

	for i := 0; i < 20; i++ {
		redisSetIfUnderCap(ctx, rdb, lastImageCacheRedisPrefix+"overflow-"+itoa(i), []byte("x"), time.Hour)
	}
	after, err := rdb.Get(ctx, lastImageCacheRedisSeenKey).Int()
	if err != nil {
		t.Fatalf("counter missing: %v", err)
	}
	if after != before {
		t.Fatalf("rejected writes changed the counter: %d -> %d; a full cache would "+
			"never admit again", before, after)
	}
}

// The counter must expire, or a deployment that once peaked stays capped forever.
func TestRedisSeenCounterHasTTL(t *testing.T) {
	mr, rdb := newTestRedis(t)
	ctx := context.Background()

	redisSetIfUnderCap(ctx, rdb, lastImageCacheRedisPrefix+"s1", []byte("x"), time.Minute)
	ttl := mr.TTL(lastImageCacheRedisSeenKey)
	if ttl <= 0 {
		t.Fatalf("counter has no TTL (ttl=%v); the cap would never reset", ttl)
	}
	if ttl <= time.Minute {
		t.Fatalf("counter TTL %v is not longer than the entry TTL; entries would "+
			"expire while the counter still counts them", ttl)
	}
}

// A nil client must be a no-op rather than a panic: the Redis client is optional.
func TestRedisSetIfUnderCapNilClient(t *testing.T) {
	if redisSetIfUnderCap(context.Background(), nil, "k", []byte("x"), time.Minute) {
		t.Fatal("nil client reported a successful write")
	}
}

// itoa avoids pulling strconv into the test's import list for one call site each.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
