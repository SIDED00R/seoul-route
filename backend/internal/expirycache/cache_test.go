package expirycache_test

import (
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/expirycache"
)

func TestCache(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	t.Run("full_cache_evicts_entry_expiring_first", func(t *testing.T) {
		cache := expirycache.New[string](3, clock)
		cache.Put("late", "a", 2*time.Hour)
		cache.Put("first", "b", 30*time.Minute)
		cache.Put("middle", "c", time.Hour)
		cache.Put("new", "d", time.Hour)
		_, first := cache.Get("first")
		_, late := cache.Get("late")
		_, middle := cache.Get("middle")
		_, added := cache.Get("new")
		if first || !late || !middle || !added {
			t.Fatalf("first=%v late=%v middle=%v new=%v, want false true true true", first, late, middle, added)
		}
	})
	t.Run("full_cache_overwrites_existing_key_without_eviction", func(t *testing.T) {
		cache := expirycache.New[string](2, clock)
		cache.Put("first", "a", 30*time.Minute)
		cache.Put("other", "b", time.Hour)
		cache.Put("other", "c", time.Hour)
		value, other := cache.Get("other")
		_, first := cache.Get("first")
		if !first || !other || value != "c" {
			t.Fatalf("first=%v other=%v %q, want true true \"c\"", first, other, value)
		}
	})
}
