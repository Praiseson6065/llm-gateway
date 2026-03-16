// Redis connection factory.
//
// SINGLE RESPONSIBILITY: This file does ONE thing — create a Redis connection.
// It doesn't know about caching or rate limiting. Those are concerns of
// the cache and ratelimit packages that RECEIVE this connection.
//
// DEPENDENCY INVERSION: Business logic packages (cache, ratelimit) depend
// on the *redis.Client interface, not on this file. This file is just
// the factory that creates the concrete instance.

package infrastructure

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// ------------------------------------------------------------------
// NewRedisClient creates and validates a Redis connection
// ------------------------------------------------------------------
// Parameters:
//   - cfg: Redis config (addr, password, db) from the typed config
//
// Returns:
//   - *redis.Client: the connected client (shared across packages)
//   - error: if the connection cannot be established
//
// DESIGN DECISIONS:
//   - We ping on creation to fail fast (not lazily on first use)
//   - The client is safe for concurrent use — share one instance

func NewRedisClient(cfg RedisConfig) (*redis.Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr:         cfg.Addr,
		Password:     cfg.Password,
		DB:           cfg.DB,
		DialTimeout:  5 * time.Second,  // fail fast if Redis is unreachable
		ReadTimeout:  3 * time.Second,  // don't hang on slow reads
		WriteTimeout: 3 * time.Second,
		PoolSize:     20,               // max concurrent connections
	})

	// Verify connection with a ping
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis connection failed: %w", err)
	}

	return client, nil
}

// ------------------------------------------------------------------
// CloseRedis gracefully shuts down the Redis connection
// ------------------------------------------------------------------

func CloseRedis(client *redis.Client) error {
	if client != nil {
		return client.Close()
	}
	return nil
}
