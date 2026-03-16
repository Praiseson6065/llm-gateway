// Package main is the entry point — wires all dependencies and starts the Gin server.
//
// DEPENDENCY INJECTION:
// This file is the "composition root" — the ONE place where concrete
// implementations are created and wired together. No other file creates
// concrete instances; they all depend on interfaces.
//
// DESIGN PATTERN — Composition Root:
//   1. Load config (infrastructure layer)
//   2. Create connections (Redis, Postgres)
//   3. Create concrete services (cache, rate limiter, cost tracker, etc.)
//   4. Inject services into handlers via constructors
//   5. Bind handlers to routes
//   6. Start server with graceful shutdown

package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/praiseson/llm-gateway/internal/auth"
	"github.com/praiseson/llm-gateway/internal/cache"
	"github.com/praiseson/llm-gateway/internal/cost"
	"github.com/praiseson/llm-gateway/internal/handler"
	"github.com/praiseson/llm-gateway/internal/infrastructure"
	"github.com/praiseson/llm-gateway/internal/metrics"
	"github.com/praiseson/llm-gateway/internal/providers"
	"github.com/praiseson/llm-gateway/internal/ratelimit"
	"github.com/praiseson/llm-gateway/internal/router"
)

func main() {
	log.Println("🚀 Starting LLM Gateway...")

	// ==========================================
	// 1. LOAD CONFIG (Single source of truth)
	// ==========================================
	cfg, err := infrastructure.LoadConfig()
	if err != nil {
		log.Fatalf("❌ Failed to load config: %v", err)
	}
	log.Println("✅ Config loaded")

	// ==========================================
	// 2. CONNECT TO REDIS
	// ==========================================
	rdb, err := infrastructure.NewRedisClient(cfg.Redis)
	if err != nil {
		log.Printf("⚠️  Redis not available: %v (caching/rate limiting degraded)", err)
	} else {
		log.Println("✅ Connected to Redis")
	}

	// ==========================================
	// 3. CONNECT TO POSTGRESQL
	// ==========================================
	db, err := infrastructure.NewPostgresDB(cfg.Postgres)
	if err != nil {
		log.Printf("⚠️  PostgreSQL not available: %v (cost tracking disabled)", err)
	} else {
		log.Println("✅ Connected to PostgreSQL")
	}

	// ==========================================
	// 4. CREATE SERVICES (concrete implementations)
	// ==========================================

	// --- Rate Limiter ---
	var rateLimiter ratelimit.RateLimiterService
	rateLimiter = ratelimit.NewRedisRateLimiter(rdb)
	log.Println("✅ Rate limiter initialized")

	// --- Cache ---
	var responseCache cache.CacheService
	cacheTTL := cfg.Cache.ParseCacheTTL()
	responseCache = cache.NewRedisCacheService(rdb, cacheTTL)
	log.Printf("✅ Cache initialized (TTL: %s)", cacheTTL)

	// --- Providers (sorted by priority) ---
	sort.Slice(cfg.Providers, func(i, j int) bool {
		return cfg.Providers[i].Priority < cfg.Providers[j].Priority
	})

	var providerList []providers.Provider
	for _, pcfg := range cfg.Providers {
		p := providers.NewProviderFromConfig(pcfg)
		if p != nil {
			providerList = append(providerList, p)
			log.Printf("✅ Registered provider: %s (%s) — models: %v", pcfg.Name, pcfg.Type, pcfg.Models)
		} else {
			log.Printf("⚠️  Unknown provider type: %s (skipping)", pcfg.Type)
		}
	}

	// --- Router ---
	var llmRouter router.RouterService
	llmRouter = router.NewFallbackRouter(providerList)
	log.Printf("✅ Router initialized with %d providers", len(providerList))

	// --- Cost Tracker ---
	pricingMap := make(map[string]cost.ModelPrice)
	for model, p := range cfg.Pricing {
		pricingMap[model] = cost.ModelPrice{Input: p.Input, Output: p.Output}
	}

	var costTracker cost.CostService
	if db != nil {
		ct, err := cost.NewPostgresCostTracker(db, pricingMap)
		if err != nil {
			log.Printf("⚠️  Cost tracker failed: %v", err)
		} else {
			costTracker = ct
			log.Println("✅ Cost tracker initialized")
		}
	}

	// --- Metrics ---
	var m metrics.MetricsService
	m = metrics.NewPrometheusMetrics()
	log.Println("✅ Prometheus metrics initialized")

	// ==========================================
	// 5. CREATE HANDLER (inject all interfaces)
	// ==========================================
	chatHandler := handler.NewChatHandler(llmRouter, responseCache, costTracker, m)

	// ==========================================
	// 6. SET UP GIN ROUTER
	// ==========================================
	engine := gin.Default() // includes Logger + Recovery middleware

	// --- Public routes (no auth) ---
	engine.GET("/health", chatHandler.HandleHealth)
	engine.GET("/metrics", gin.WrapH(promhttp.Handler()))

	// --- Protected routes (auth + rate limiting) ---
	protected := engine.Group("/v1")
	protected.Use(auth.Middleware(cfg.APIKeys))
	protected.Use(ratelimit.Middleware(rateLimiter))
	{
		protected.POST("/chat/completions", chatHandler.HandleChatCompletion)
		protected.GET("/usage", chatHandler.HandleUsage)
	}

	// ==========================================
	// 7. START SERVER WITH GRACEFUL SHUTDOWN
	// ==========================================
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:      engine,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 120 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Printf("🌐 LLM Gateway listening on http://localhost:%d", cfg.Server.Port)
		log.Printf("📊 Metrics at http://localhost:%d/metrics", cfg.Server.Port)
		log.Printf("💚 Health at http://localhost:%d/health", cfg.Server.Port)
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatalf("❌ Server error: %v", err)
		}
	}()

	// Wait for shutdown signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("🛑 Shutting down gracefully...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("❌ Forced shutdown: %v", err)
	}

	// Clean up
	infrastructure.CloseRedis(rdb)
	infrastructure.ClosePostgres(db)

	log.Println("👋 Server stopped. Goodbye!")
}
