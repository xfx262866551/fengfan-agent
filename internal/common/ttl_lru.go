package common

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"time"
)

type ttlLRUEntry[V any] struct {
	key       string
	value     V
	expiresAt time.Time
}

type ttlInflight[V any] struct {
	done  chan struct{}
	value V
	err   error
}

// TTLLRU is a bounded, concurrency-safe LRU cache with per-entry TTL and
// singleflight deduplication so concurrent misses for the same key only run
// the loader once and failed loads are never cached.
type TTLLRU[V any] struct {
	mu       sync.Mutex
	capacity int
	ttl      time.Duration
	ll       *list.List
	items    map[string]*list.Element
	inflight map[string]*ttlInflight[V]
	now      func() time.Time
}

// NewTTLLRU creates a bounded TTL LRU cache. Non-positive capacity disables caching.
func NewTTLLRU[V any](capacity int, ttl time.Duration) *TTLLRU[V] {
	return &TTLLRU[V]{
		capacity: capacity,
		ttl:      ttl,
		ll:       list.New(),
		items:    make(map[string]*list.Element),
		inflight: make(map[string]*ttlInflight[V]),
		now:      time.Now,
	}
}

// Get returns a cached value if present and unexpired.
func (c *TTLLRU[V]) Get(key string) (V, bool) {
	var zero V
	if c == nil || c.capacity <= 0 || key == "" {
		return zero, false
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.items[key]; ok {
		ent := elem.Value.(*ttlLRUEntry[V])
		if c.ttl > 0 && now.After(ent.expiresAt) {
			c.ll.Remove(elem)
			delete(c.items, key)
			return zero, false
		}
		c.ll.MoveToFront(elem)
		return ent.value, true
	}
	return zero, false
}

// Set stores a value in the cache, evicting the oldest entry if at capacity.
func (c *TTLLRU[V]) Set(key string, value V) {
	if c == nil || c.capacity <= 0 || key == "" {
		return
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(key, value, now)
}

func (c *TTLLRU[V]) setLocked(key string, value V, now time.Time) {
	var exp time.Time
	if c.ttl > 0 {
		exp = now.Add(c.ttl)
	}
	if elem, ok := c.items[key]; ok {
		ent := elem.Value.(*ttlLRUEntry[V])
		ent.value = value
		ent.expiresAt = exp
		c.ll.MoveToFront(elem)
		return
	}
	for c.ll.Len() >= c.capacity {
		back := c.ll.Back()
		if back == nil {
			break
		}
		old := back.Value.(*ttlLRUEntry[V])
		c.ll.Remove(back)
		delete(c.items, old.key)
	}
	elem := c.ll.PushFront(&ttlLRUEntry[V]{
		key:       key,
		value:     value,
		expiresAt: exp,
	})
	c.items[key] = elem
}

// Len returns the number of entries currently held in the cache.
func (c *TTLLRU[V]) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

// inflightLoadTimeout bounds one leader's loader run. It is detached from the
// caller's context (context.WithoutCancel) so a leader whose request is
// abandoned cannot poison the waiters it represents: the shared load still
// completes and lands in the cache for them. 30s covers every in-repo loader
// (LLM calls, embedding calls) with headroom.
const inflightLoadTimeout = 30 * time.Second

// GetOrLoad returns a cached value or runs loader under singleflight per key.
// The bool return indicates whether the value came from cache (or a shared
// concurrent flight that succeeded).
//
// 并发契约：
//   - 领跑者在与调用方取消解耦、带 30s 兜底超时的 context 上执行 loader，
//     领跑者的取消/超时不波及共享同一 key 的等待方；
//   - 等待方凭自身 ctx 独立退出（返回 ctx.Err()），也不影响领跑者继续装载；
//   - loader panic 被回收为错误：defer 保证 inflight 表项被删除、done 被
//     关闭，等待方拿到错误而不是永久死锁；失败的装载绝不落缓存。
func (c *TTLLRU[V]) GetOrLoad(
	ctx context.Context, key string, loader func(context.Context) (V, error),
) (value V, shared bool, err error) {
	if c == nil || c.capacity <= 0 || key == "" {
		value, err = loader(ctx)
		return value, false, err
	}

	now := c.now()
	c.mu.Lock()
	if elem, ok := c.items[key]; ok {
		ent := elem.Value.(*ttlLRUEntry[V])
		if c.ttl <= 0 || !now.After(ent.expiresAt) {
			c.ll.MoveToFront(elem)
			val := ent.value
			c.mu.Unlock()
			return val, true, nil
		}
		c.ll.Remove(elem)
		delete(c.items, key)
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.value, call.err == nil, call.err
		case <-ctx.Done():
			var zero V
			return zero, false, ctx.Err()
		}
	}
	// If no cached or in-flight entry exists and caller's ctx is already canceled,
	// fail fast rather than starting an unrequested background load under WithoutCancel.
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		var zero V
		return zero, false, err
	}
	call := &ttlInflight[V]{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	leaderCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inflightLoadTimeout)
	defer cancel()
	// defer 顺序：清理先于 cancel 执行。recover 把 loader 的 panic 降级为
	// 错误，使 call.done 必然被关闭、inflight 必然被清理——panic 不再能
	// 把同 key 的等待方钉死在这里。
	defer func() {
		if r := recover(); r != nil {
			var zero V
			value, shared, err = zero, false, fmt.Errorf("ttl_lru: loader panicked: %v", r)
		}
		c.mu.Lock()
		call.value, call.err = value, err
		if err == nil {
			c.setLocked(key, value, c.now())
		}
		delete(c.inflight, key)
		close(call.done)
		c.mu.Unlock()
	}()
	value, err = loader(leaderCtx)
	return value, false, err
}
