// Package cache provides response caching with a clean CacheService interface.
//
// INTERFACE SEGREGATION + DEPENDENCY INVERSION:
// The CacheService interface is small and focused (Get, Set, HitRate).
// The handler depends on this interface, not on Redis directly.
// You can swap in different implementations:
//   - RedisCacheService (production)
//   - InMemoryCacheService (testing)
//   - NoOpCacheService (caching disabled)

package cache

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// ------------------------------------------------------------------
// CacheService — interface for response caching
// ------------------------------------------------------------------

type CacheService interface {
	// Get retrieves a cached response. Returns (response, true) on hit.
	Get(ctx context.Context, prompt, model string) (string, bool)

	// Set stores a response in the cache with TTL.
	Set(ctx context.Context, prompt, model, response string)

	// HitRate returns the cache hit ratio (0.0 to 1.0).
	HitRate() float64

	// Stats returns raw hit and miss counts.
	Stats() (hits, misses int64)
}

// ------------------------------------------------------------------
// RedisCacheService — concrete implementation using Redis
// ------------------------------------------------------------------

type RedisCacheService struct {
	rdb    *redis.Client
	ttl    time.Duration
	hits   int64 // atomic counter
	misses int64 // atomic counter
}

// NewRedisCacheService creates a cache backed by Redis.
func NewRedisCacheService(rdb *redis.Client, ttl time.Duration) *RedisCacheService {
	return &RedisCacheService{
		rdb: rdb,
		ttl: ttl,
	}
}

// hashKey creates a deterministic cache key from prompt + model.
// SHA-256 ensures fixed-length keys regardless of prompt length.
func hashKey(prompt, model string) string {
	h := sha256.Sum256([]byte(prompt + "|" + model))
	return fmt.Sprintf("cache:%x", h[:])
}

// Get attempts to retrieve a cached response from Redis.
func (c *RedisCacheService) Get(ctx context.Context, prompt, model string) (string, bool) {
	key := hashKey(prompt, model)

	val, err := c.rdb.Get(ctx, key).Result()
	if err != nil {
		atomic.AddInt64(&c.misses, 1)
		return "", false
	}

	atomic.AddInt64(&c.hits, 1)
	return val, true
}

// Set stores a response in Redis with the configured TTL.
func (c *RedisCacheService) Set(ctx context.Context, prompt, model, response string) {
	key := hashKey(prompt, model)
	c.rdb.Set(ctx, key, response, c.ttl)
}

// HitRate returns the cache hit ratio (0.0 to 1.0).
func (c *RedisCacheService) HitRate() float64 {
	hits := atomic.LoadInt64(&c.hits)
	misses := atomic.LoadInt64(&c.misses)
	total := hits + misses

	if total == 0 {
		return 0
	}
	return float64(hits) / float64(total)
}

// Stats returns raw hit and miss counts.
func (c *RedisCacheService) Stats() (hits, misses int64) {
	return atomic.LoadInt64(&c.hits), atomic.LoadInt64(&c.misses)
}
