// Package handler provides Gin HTTP handlers for the LLM Gateway.
//
// SINGLE RESPONSIBILITY: Handlers deal ONLY with HTTP concerns:
//   - Parse request body
//   - Validate input
//   - Call services (router, cache, cost, metrics)
//   - Format and return JSON response
//
// DEPENDENCY INVERSION: The handler struct depends on INTERFACES,
// not concrete implementations. This is the D in SOLID.
// The handler doesn't know (or care) if the cache is Redis or in-memory,
// if cost tracking uses PostgreSQL or MongoDB, etc.
//
// CONSTRUCTOR INJECTION: All dependencies are injected via NewChatHandler().
// No global variables, no service locator — clean, testable, explicit.

package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/praiseson/llm-gateway/internal/auth"
	"github.com/praiseson/llm-gateway/internal/cache"
	"github.com/praiseson/llm-gateway/internal/cost"
	"github.com/praiseson/llm-gateway/internal/metrics"
	"github.com/praiseson/llm-gateway/internal/providers"
	"github.com/praiseson/llm-gateway/internal/router"
)

// ------------------------------------------------------------------
// ChatHandler — holds all dependencies for handling LLM requests
// ------------------------------------------------------------------
// Every field is an INTERFACE. The handler doesn't know about Redis,
// PostgreSQL, Prometheus, or any concrete implementation.
// This is the Dependency Inversion Principle in action.

type ChatHandler struct {
	router       router.RouterService   // Routes requests to LLM providers
	cache        cache.CacheService     // Caches responses to save cost
	costTracker  cost.CostService       // Tracks usage and cost
	metrics      metrics.MetricsService // Records Prometheus metrics
}

// ------------------------------------------------------------------
// NewChatHandler creates a handler with all dependencies injected
// ------------------------------------------------------------------
// Constructor injection: dependencies are passed in, not created internally.
// costTracker can be nil if PostgreSQL is unavailable — the handler
// gracefully skips cost tracking in that case.

func NewChatHandler(
	r router.RouterService,
	c cache.CacheService,
	ct cost.CostService,  // can be nil
	m metrics.MetricsService,
) *ChatHandler {
	return &ChatHandler{
		router:      r,
		cache:       c,
		costTracker: ct,
		metrics:     m,
	}
}

// ------------------------------------------------------------------
// HandleChatCompletion — POST /v1/chat/completions
// ------------------------------------------------------------------
// The main LLM proxy endpoint. Flow:
//   1. Parse + validate request
//   2. Check cache → return instantly if hit
//   3. Route to LLM provider → fallback on failure
//   4. Cache response, track cost, record metrics
//   5. Return response

func (h *ChatHandler) HandleChatCompletion(c *gin.Context) {
	startTime := time.Now()

	// Track active requests
	h.metrics.IncActiveRequests()
	defer h.metrics.DecActiveRequests()

	// --- Parse request body ---
	var req providers.ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body: " + err.Error()})
		return
	}

	// --- Validate ---
	if req.Model == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "model is required"})
		return
	}
	if len(req.Messages) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "messages are required"})
		return
	}

	apiKey := auth.GetAPIKey(c)
	promptKey := buildCacheKey(req.Messages)

	// --- Check cache ---
	if cached, hit := h.cache.Get(c.Request.Context(), promptKey, req.Model); hit {
		log.Printf("[handler] Cache HIT for model=%s key=%s", req.Model, apiKey)

		latency := time.Since(startTime).Seconds()
		h.metrics.RecordRequest("cache", req.Model, "200", latency, 0, true)
		h.metrics.SetCacheHitRatio(h.cache.HitRate())

		c.Header("X-Cache", "HIT")
		c.Data(http.StatusOK, "application/json", []byte(cached))

		// Async cost log (cache hits are free)
		if h.costTracker != nil {
			go h.costTracker.LogUsage(cost.UsageLog{
				APIKey:    apiKey,
				Provider:  "cache",
				Model:     req.Model,
				CostUSD:   0,
				LatencyMs: time.Since(startTime).Milliseconds(),
				CacheHit:  true,
			})
		}
		return
	}

	// --- Route to LLM provider ---
	log.Printf("[handler] Cache MISS for model=%s key=%s — routing to provider", req.Model, apiKey)

	resp, err := h.router.Route(c.Request.Context(), &req)
	if err != nil {
		latency := time.Since(startTime).Seconds()
		h.metrics.RecordRequest("error", req.Model, "502", latency, 0, false)
		h.metrics.SetCacheHitRatio(h.cache.HitRate())
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	// --- Calculate cost ---
	var costUSD float64
	if h.costTracker != nil {
		costUSD = h.costTracker.CalculateCost(req.Model, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
	}

	// --- Record metrics ---
	latency := time.Since(startTime).Seconds()
	h.metrics.RecordRequest(resp.Provider, req.Model, "200", latency, costUSD, false)
	h.metrics.SetCacheHitRatio(h.cache.HitRate())

	// --- Cache the response ---
	respJSON, err := json.Marshal(resp)
	if err == nil {
		h.cache.Set(c.Request.Context(), promptKey, req.Model, string(respJSON))
	}

	// --- Async cost logging ---
	if h.costTracker != nil {
		go h.costTracker.LogUsage(cost.UsageLog{
			APIKey:       apiKey,
			Provider:     resp.Provider,
			Model:        req.Model,
			InputTokens:  resp.Usage.PromptTokens,
			OutputTokens: resp.Usage.CompletionTokens,
			CostUSD:      costUSD,
			LatencyMs:    time.Since(startTime).Milliseconds(),
			CacheHit:     false,
		})
	}

	// --- Return response ---
	c.Header("X-Cache", "MISS")
	c.Header("X-Provider", resp.Provider)
	c.Header("X-Cost-USD", fmt.Sprintf("%.6f", costUSD))
	c.JSON(http.StatusOK, resp)
}

// ------------------------------------------------------------------
// HandleHealth — GET /health
// ------------------------------------------------------------------

func (h *ChatHandler) HandleHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":    "ok",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"providers": h.router.HealthStatus(),
		"models":    h.router.AvailableModels(),
	})
}

// ------------------------------------------------------------------
// HandleUsage — GET /v1/usage
// ------------------------------------------------------------------

func (h *ChatHandler) HandleUsage(c *gin.Context) {
	if h.costTracker == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "cost tracking not available"})
		return
	}

	apiKey := auth.GetAPIKey(c)
	days := 7

	if d := c.Query("days"); d != "" {
		if parsed, err := strconv.Atoi(d); err == nil && parsed > 0 {
			days = parsed
		}
	}

	since := time.Now().AddDate(0, 0, -days)
	summary, err := h.costTracker.GetUsageSummary(c.Request.Context(), apiKey, since)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch usage stats"})
		return
	}

	c.JSON(http.StatusOK, summary)
}

// ------------------------------------------------------------------
// buildCacheKey concatenates all messages for hashing
// ------------------------------------------------------------------

func buildCacheKey(messages []providers.Message) string {
	var parts []string
	for _, msg := range messages {
		parts = append(parts, msg.Role+":"+msg.Content)
	}
	return strings.Join(parts, "|")
}
