// Package providers defines the common interface and shared types.
//
// OPEN/CLOSED PRINCIPLE: New providers are added by creating a new file
// that implements the Provider interface. No existing code is modified.
//
// LISKOV SUBSTITUTION PRINCIPLE: Any Provider implementation can be
// used wherever the Provider interface is expected — the router doesn't
// care whether it's Groq, Gemini, or Ollama.

package providers

import (
	"context"

	"github.com/praiseson/llm-gateway/internal/infrastructure"
)

// ------------------------------------------------------------------
// Provider — the interface every LLM backend must implement
// ------------------------------------------------------------------
// This is the Strategy Pattern: the router selects which strategy
// (provider) to use at runtime based on priority and health.

type Provider interface {
	Name() string
	Send(ctx context.Context, req *ChatRequest) (*ChatResponse, error)
	IsHealthy() bool
	Models() []string
}

// ------------------------------------------------------------------
// Request/Response types (OpenAI-compatible format)
// ------------------------------------------------------------------

type ChatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature *float64  `json:"temperature,omitempty"`
	MaxTokens   *int      `json:"max_tokens,omitempty"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatResponse struct {
	ID       string   `json:"id"`
	Object   string   `json:"object"`
	Created  int64    `json:"created"`
	Model    string   `json:"model"`
	Choices  []Choice `json:"choices"`
	Usage    Usage    `json:"usage"`
	Provider string   `json:"provider,omitempty"`
	CacheHit bool     `json:"cache_hit"`
}

type Choice struct {
	Index        int     `json:"index"`
	Message      Message `json:"message"`
	FinishReason string  `json:"finish_reason"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ------------------------------------------------------------------
// NewProviderFromConfig — factory function
// ------------------------------------------------------------------
// FACTORY PATTERN: Creates the right provider type based on config.
// Centralizes the "which concrete type?" decision in one place.

func NewProviderFromConfig(cfg infrastructure.ProviderConfig) Provider {
	// Convert infrastructure.ProviderConfig to internal ProviderConfig
	// (avoiding circular dependency)
	switch cfg.Type {
	case "groq":
		return NewGroqProvider(cfg.Name, cfg.BaseURL, cfg.APIKey, cfg.Models)
	case "gemini":
		return NewGeminiProvider(cfg.Name, cfg.BaseURL, cfg.APIKey, cfg.Models)
	case "ollama":
		return NewOllamaProvider(cfg.Name, cfg.BaseURL, cfg.Models)
	default:
		return nil
	}
}
