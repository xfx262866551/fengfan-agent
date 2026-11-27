package common

import (
	"container/list"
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

// GetOrLoad returns a cached value or runs loader under singleflight per key.
// The bool return indicates whether the value came from cache (or a shared
// concurrent flight that succeeded).
func (c *TTLLRU[V]) GetOrLoad(key string, loader func() (V, error)) (V, bool, error) {
	if c == nil || c.capacity <= 0 || key == "" {
		val, err := loader()
		return val, false, err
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
		<-call.done
		return call.value, call.err == nil, call.err
	}
	call := &ttlInflight[V]{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	val, err := loader()

	c.mu.Lock()
	call.value = val
	call.err = err
	if err == nil {
		c.setLocked(key, val, c.now())
	}
	delete(c.inflight, key)
	close(call.done)
	c.mu.Unlock()

	return val, false, err
}
