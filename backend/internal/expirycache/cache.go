// Package expirycache 는 항목마다 만료 시각이 있고 담는 개수에 상한이 있는 메모리 캐시다.
package expirycache

import (
	"sync"
	"time"
)

// Cache 는 여러 고루틴이 같이 써도 되는 만료 캐시다. 가득 찬 채 새 키를 넣으면 가장 먼저 만료될 항목을 버린다.
type Cache[V any] struct {
	limit   int
	now     func() time.Time
	mutex   sync.Mutex
	entries map[string]entry[V]
}

type entry[V any] struct {
	value   V
	expires time.Time
}

// New 는 항목을 limit 개까지 담는 캐시다. now 는 현재 시각을 주는 함수다(운영은 time.Now).
func New[V any](limit int, now func() time.Time) *Cache[V] {
	return &Cache[V]{limit: limit, now: now, entries: map[string]entry[V]{}}
}

// Get 은 key 에 담긴 값 중 아직 만료되지 않은 것이다.
func (c *Cache[V]) Get(key string) (V, bool) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	cached, ok := c.entries[key]
	if !ok || !c.now().Before(cached.expires) {
		var zero V
		return zero, false
	}
	return cached.value, true
}

// Put 은 key 에 value 를 ttl 동안 담는다. 만료된 항목을 먼저 지우고, 그래도 가득 찼으면 가장 먼저 만료될 항목을 버린다.
// 이미 있는 key 는 자리를 늘리지 않으므로 덮어쓰기만 한다.
func (c *Cache[V]) Put(key string, value V, ttl time.Duration) {
	now := c.now()
	c.mutex.Lock()
	defer c.mutex.Unlock()
	for cachedKey, cached := range c.entries {
		if !now.Before(cached.expires) {
			delete(c.entries, cachedKey)
		}
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.limit {
		var oldestKey string
		var oldestExpiry time.Time
		for cachedKey, cached := range c.entries {
			if oldestKey == "" || cached.expires.Before(oldestExpiry) {
				oldestKey = cachedKey
				oldestExpiry = cached.expires
			}
		}
		delete(c.entries, oldestKey)
	}
	c.entries[key] = entry[V]{value: value, expires: now.Add(ttl)}
}
