// Groq provider — OpenAI-compatible API client.
// Groq uses the same format as OpenAI, so no translation is needed.

package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// GroqProvider implements Provider for Groq's API.
type GroqProvider struct {
	name    string
	baseURL string
	apiKey  string
	models  []string
	client  *http.Client
	healthy bool
	mu      sync.RWMutex
}

// NewGroqProvider creates a Groq provider instance.
func NewGroqProvider(name, baseURL, apiKey string, models []string) *GroqProvider {
	return &GroqProvider{
		name:    name,
		baseURL: baseURL,
		apiKey:  apiKey,
		models:  models,
		client:  &http.Client{Timeout: 30 * time.Second},
		healthy: true,
	}
}

func (g *GroqProvider) Name() string    { return g.name }
func (g *GroqProvider) Models() []string { return g.models }

func (g *GroqProvider) IsHealthy() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.healthy
}

func (g *GroqProvider) setHealthy(h bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.healthy = h
}

// Send forwards a chat request to Groq's OpenAI-compatible API.
func (g *GroqProvider) Send(ctx context.Context, req *ChatRequest) (*ChatResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("groq: marshal failed: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		g.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("groq: request creation failed: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+g.apiKey)

	resp, err := g.client.Do(httpReq)
	if err != nil {
		g.setHealthy(false)
		return nil, fmt.Errorf("groq: request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		g.setHealthy(false)
		return nil, fmt.Errorf("groq: read failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		g.setHealthy(false)
		return nil, fmt.Errorf("groq: status %d: %s", resp.StatusCode, string(respBody))
	}

	var chatResp ChatResponse
	if err := json.Unmarshal(respBody, &chatResp); err != nil {
		return nil, fmt.Errorf("groq: parse failed: %w", err)
	}

	g.setHealthy(true)
	chatResp.Provider = g.name
	return &chatResp, nil
}
