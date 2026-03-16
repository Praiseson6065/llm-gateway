// PostgreSQL connection factory.
//
// SINGLE RESPONSIBILITY: Creates and configures a database connection pool.
// Doesn't know about usage logs or cost tracking — that's the cost package's job.

package infrastructure

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/lib/pq" // PostgreSQL driver registers itself via init()
)

// ------------------------------------------------------------------
// NewPostgresDB creates and validates a PostgreSQL connection pool
// ------------------------------------------------------------------
// database/sql manages a POOL of connections internally:
//   - MaxOpenConns: max simultaneous connections
//   - MaxIdleConns: connections kept open when idle
//   - ConnMaxLifetime: how long a connection lives before being recycled
//
// Connection pooling is critical for production:
//   Without it → one new TCP connection per query (slow, resource-heavy)
//   With it → reuse existing connections from the pool (fast, efficient)

func NewPostgresDB(cfg PostgresConfig) (*sql.DB, error) {
	db, err := sql.Open("postgres", cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("postgres open failed: %w", err)
	}

	// Configure connection pool
	db.SetMaxOpenConns(25)                 // max concurrent queries
	db.SetMaxIdleConns(10)                 // keep 10 connections warm
	db.SetConnMaxLifetime(5 * time.Minute) // recycle connections periodically

	// Verify connection with a ping (fail fast)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("postgres ping failed: %w", err)
	}

	return db, nil
}

// ------------------------------------------------------------------
// ClosePostgres gracefully closes the database connection pool
// ------------------------------------------------------------------

func ClosePostgres(db *sql.DB) error {
	if db != nil {
		return db.Close()
	}
	return nil
}
