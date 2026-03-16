// Package ratelimit provides Redis-backed rate limiting as Gin middleware.
//
// INTERFACE SEGREGATION PRINCIPLE:
// We define a small, focused RateLimiterService interface with just
// one method: Allow(). The middleware depends on this interface,
// not on the concrete struct. This means you can swap in:
//   - RedisRateLimiter (production)
//   - InMemoryRateLimiter (testing)
//   - NoOpRateLimiter (disabled)
// ...without changing the middleware code.

package ratelimit

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/praiseson/llm-gateway/internal/auth"
	"github.com/redis/go-redis/v9"
)

// ------------------------------------------------------------------
// RateLimiterService — interface for rate limiting
// ------------------------------------------------------------------
// DEPENDENCY INVERSION: Middleware depends on this interface (abstraction),
// not on the concrete RedisRateLimiter (detail).

type RateLimiterService interface {
	// Allow checks if a request from this API key is within the rate limit.
	// Returns true if allowed, false if the key has exceeded its limit.
	Allow(ctx context.Context, apiKey string, limit int) bool
}

// ------------------------------------------------------------------
// RedisRateLimiter — concrete implementation using Redis
// ------------------------------------------------------------------
// Implements the sliding window counter algorithm:
//   INCR key → if first (1), set EXPIRE 60s → compare to limit

type RedisRateLimiter struct {
	rdb *redis.Client
}

// NewRedisRateLimiter creates a rate limiter backed by Redis.
func NewRedisRateLimiter(rdb *redis.Client) *RedisRateLimiter {
	return &RedisRateLimiter{rdb: rdb}
}

// Allow implements RateLimiterService using Redis INCR + EXPIRE.
func (rl *RedisRateLimiter) Allow(ctx context.Context, apiKey string, limit int) bool {
	key := fmt.Sprintf("rate:%s", apiKey)

	count, err := rl.rdb.Incr(ctx, key).Result()
	if err != nil {
		// Fail-open: if Redis is down, allow the request
		return true
	}

	if count == 1 {
		rl.rdb.Expire(ctx, key, 60*time.Second)
	}

	return count <= int64(limit)
}

// ------------------------------------------------------------------
// Middleware creates a Gin middleware for rate limiting
// ------------------------------------------------------------------
// This middleware reads auth info from the Gin context (set by auth
// middleware) and checks the rate limit via the RateLimiterService.
//
// Note: We accept the INTERFACE, not the concrete type. This is
// Dependency Inversion in action — the middleware doesn't care
// whether it's Redis, in-memory, or a no-op implementation.

func Middleware(limiter RateLimiterService) gin.HandlerFunc {
	return func(c *gin.Context) {
		apiKey := auth.GetAPIKey(c)
		limit := auth.GetRateLimit(c)

		if !limiter.Allow(c.Request.Context(), apiKey, limit) {
			c.Header("Retry-After", "60")
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "rate limit exceeded, try again later",
			})
			return
		}

		c.Next()
	}
}
