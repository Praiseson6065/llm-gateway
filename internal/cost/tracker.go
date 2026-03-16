// Package cost provides token-based cost tracking with a clean CostService interface.
//
// BUG FIX: The previous version used the request context in a goroutine that
// runs AFTER the HTTP response is sent. This caused "context canceled" errors
// because the request context is canceled when the response is written.
// FIX: Use context.Background() for async database writes.

package cost

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"
)

// ------------------------------------------------------------------
// CostService — interface for cost tracking
// ------------------------------------------------------------------
// INTERFACE SEGREGATION: Small, focused interface.
// The handler only needs these methods — it doesn't need to know
// about database schemas or SQL queries.

type CostService interface {
	// CalculateCost computes USD cost from token counts and model pricing.
	CalculateCost(model string, inputTokens, outputTokens int) float64

	// LogUsage persists a usage record to the database.
	// This should be called asynchronously (in a goroutine).
	LogUsage(entry UsageLog)

	// GetUsageSummary returns aggregated stats for an API key.
	GetUsageSummary(ctx context.Context, apiKey string, since time.Time) (*UsageSummary, error)
}

// ------------------------------------------------------------------
// ModelPrice holds per-1K-token pricing for a model
// ------------------------------------------------------------------

type ModelPrice struct {
	Input  float64
	Output float64
}

// ------------------------------------------------------------------
// UsageLog — a single request's cost and metadata
// ------------------------------------------------------------------

type UsageLog struct {
	APIKey       string
	Provider     string
	Model        string
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	LatencyMs    int64
	Timestamp    time.Time
	CacheHit     bool
}

// ------------------------------------------------------------------
// UsageSummary — aggregated stats for a time period
// ------------------------------------------------------------------

type UsageSummary struct {
	TotalRequests int     `json:"total_requests"`
	TotalCost     float64 `json:"total_cost_usd"`
	CacheHits     int     `json:"cache_hits"`
	CacheMisses   int     `json:"cache_misses"`
	AvgLatencyMs  float64 `json:"avg_latency_ms"`
}

// ------------------------------------------------------------------
// PostgresCostTracker — concrete implementation using PostgreSQL
// ------------------------------------------------------------------

type PostgresCostTracker struct {
	db      *sql.DB
	pricing map[string]ModelPrice
}

// NewPostgresCostTracker creates a cost tracker backed by PostgreSQL.
// Auto-creates the usage_logs table if it doesn't exist.
func NewPostgresCostTracker(db *sql.DB, pricing map[string]ModelPrice) (*PostgresCostTracker, error) {
	tracker := &PostgresCostTracker{
		db:      db,
		pricing: pricing,
	}

	if err := tracker.createTable(); err != nil {
		return nil, fmt.Errorf("failed to create usage_logs table: %w", err)
	}

	return tracker, nil
}

// createTable creates the usage_logs table and indexes.
func (t *PostgresCostTracker) createTable() error {
	query := `
	CREATE TABLE IF NOT EXISTS usage_logs (
		id            SERIAL PRIMARY KEY,
		api_key       VARCHAR(255) NOT NULL,
		provider      VARCHAR(50)  NOT NULL,
		model         VARCHAR(100) NOT NULL,
		input_tokens  INTEGER NOT NULL,
		output_tokens INTEGER NOT NULL,
		cost_usd      DECIMAL(10, 6) NOT NULL,
		latency_ms    BIGINT NOT NULL,
		cache_hit     BOOLEAN DEFAULT FALSE,
		created_at    TIMESTAMP WITH TIME ZONE DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_usage_logs_api_key ON usage_logs(api_key);
	CREATE INDEX IF NOT EXISTS idx_usage_logs_created_at ON usage_logs(created_at);
	`
	_, err := t.db.ExecContext(context.Background(), query)
	return err
}

// CalculateCost computes USD cost for a request.
func (t *PostgresCostTracker) CalculateCost(model string, inputTokens, outputTokens int) float64 {
	price, exists := t.pricing[model]
	if !exists {
		return 0.0
	}
	return (float64(inputTokens) / 1000.0 * price.Input) +
		(float64(outputTokens) / 1000.0 * price.Output)
}

// LogUsage persists a usage record to PostgreSQL.
//
// BUG FIX: Uses context.Background() instead of request context.
// The request context gets canceled when the HTTP response is sent,
// but we want the database write to complete even after the response.
func (t *PostgresCostTracker) LogUsage(entry UsageLog) {
	query := `
	INSERT INTO usage_logs (api_key, provider, model, input_tokens, output_tokens, cost_usd, latency_ms, cache_hit)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`

	// Using context.Background() — NOT the request context!
	// This ensures the INSERT completes even after the HTTP response is sent.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := t.db.ExecContext(ctx, query,
		entry.APIKey,
		entry.Provider,
		entry.Model,
		entry.InputTokens,
		entry.OutputTokens,
		entry.CostUSD,
		entry.LatencyMs,
		entry.CacheHit,
	)

	if err != nil {
		log.Printf("[cost] Failed to log usage: %v", err)
	}
}

// GetUsageSummary returns aggregated stats for an API key.
func (t *PostgresCostTracker) GetUsageSummary(ctx context.Context, apiKey string, since time.Time) (*UsageSummary, error) {
	query := `
	SELECT
		COUNT(*)                                                     AS total_requests,
		COALESCE(SUM(cost_usd), 0)                                   AS total_cost,
		COALESCE(SUM(CASE WHEN cache_hit THEN 1 ELSE 0 END), 0)     AS cache_hits,
		COALESCE(SUM(CASE WHEN NOT cache_hit THEN 1 ELSE 0 END), 0) AS cache_misses,
		COALESCE(AVG(latency_ms), 0)                                 AS avg_latency
	FROM usage_logs
	WHERE api_key = $1 AND created_at >= $2
	`

	summary := &UsageSummary{}
	err := t.db.QueryRowContext(ctx, query, apiKey, since).Scan(
		&summary.TotalRequests,
		&summary.TotalCost,
		&summary.CacheHits,
		&summary.CacheMisses,
		&summary.AvgLatencyMs,
	)
	return summary, err
}
