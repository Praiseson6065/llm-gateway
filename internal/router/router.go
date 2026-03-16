// Package router provides intelligent request routing with a RouterService interface.
//
// OPEN/CLOSED PRINCIPLE: Adding a new provider doesn't require modifying
// the router. You just implement the Provider interface and add it to
// the provider list — the router handles it automatically.

package router

import (
	"context"
	"fmt"
	"log"
	"sort"

	"github.com/praiseson/llm-gateway/internal/providers"
)

// ------------------------------------------------------------------
// RouterService — interface for request routing
// ------------------------------------------------------------------

type RouterService interface {
	// Route sends a request to the best available provider with fallback.
	Route(ctx context.Context, req *providers.ChatRequest) (*providers.ChatResponse, error)

	// AvailableModels returns all supported models across all providers.
	AvailableModels() []string

	// HealthStatus returns health status of all providers.
	HealthStatus() map[string]bool
}

// ------------------------------------------------------------------
// FallbackRouter — concrete implementation with priority-based fallback
// ------------------------------------------------------------------

type FallbackRouter struct {
	providers []providers.Provider
}

// NewFallbackRouter creates a router with priority-ordered providers.
func NewFallbackRouter(providerList []providers.Provider) *FallbackRouter {
	return &FallbackRouter{
		providers: providerList,
	}
}

// Route tries each eligible provider in priority order until one succeeds.
func (r *FallbackRouter) Route(ctx context.Context, req *providers.ChatRequest) (*providers.ChatResponse, error) {
	var eligible []providers.Provider
	for _, p := range r.providers {
		for _, model := range p.Models() {
			if model == req.Model {
				eligible = append(eligible, p)
				break
			}
		}
	}

	if len(eligible) == 0 {
		return nil, fmt.Errorf("no provider found for model %q", req.Model)
	}

	var lastErr error
	for _, p := range eligible {
		if !p.IsHealthy() {
			log.Printf("[router] Skipping unhealthy provider: %s", p.Name())
			continue
		}

		log.Printf("[router] Trying provider: %s for model: %s", p.Name(), req.Model)
		resp, err := p.Send(ctx, req)
		if err == nil {
			log.Printf("[router] ✓ Success with provider: %s", p.Name())
			return resp, nil
		}

		log.Printf("[router] ✗ Provider %s failed: %v — trying next...", p.Name(), err)
		lastErr = err
	}

	return nil, fmt.Errorf("all providers exhausted for model %q: %w", req.Model, lastErr)
}

// AvailableModels returns a deduplicated, sorted list of all models.
func (r *FallbackRouter) AvailableModels() []string {
	modelSet := make(map[string]bool)
	for _, p := range r.providers {
		for _, model := range p.Models() {
			modelSet[model] = true
		}
	}

	models := make([]string, 0, len(modelSet))
	for model := range modelSet {
		models = append(models, model)
	}
	sort.Strings(models)
	return models
}

// HealthStatus returns a map of provider name → healthy boolean.
func (r *FallbackRouter) HealthStatus() map[string]bool {
	status := make(map[string]bool)
	for _, p := range r.providers {
		status[p.Name()] = p.IsHealthy()
	}
	return status
}
