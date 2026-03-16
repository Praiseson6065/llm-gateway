// Gemini provider — translates between OpenAI format and Gemini's API format.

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

// GeminiProvider implements Provider for Google's Gemini API.
type GeminiProvider struct {
	name    string
	baseURL string
	apiKey  string
	models  []string
	client  *http.Client
	healthy bool
	mu      sync.RWMutex
}

// Gemini-specific request/response types (unexported — internal only)
type geminiRequest struct {
	Contents         []geminiContent         `json:"contents"`
	GenerationConfig *geminiGenerationConfig `json:"generationConfig,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiGenerationConfig struct {
	Temperature     *float64 `json:"temperature,omitempty"`
	MaxOutputTokens *int     `json:"maxOutputTokens,omitempty"`
}

type geminiResponse struct {
	Candidates    []geminiCandidate `json:"candidates"`
	UsageMetadata *geminiUsage      `json:"usageMetadata"`
}

type geminiCandidate struct {
	Content      geminiContent `json:"content"`
	FinishReason string        `json:"finishReason"`
}

type geminiUsage struct {
	PromptTokenCount     int `json:"promptTokenCount"`
	CandidatesTokenCount int `json:"candidatesTokenCount"`
	TotalTokenCount      int `json:"totalTokenCount"`
}

// NewGeminiProvider creates a Gemini provider instance.
func NewGeminiProvider(name, baseURL, apiKey string, models []string) *GeminiProvider {
	return &GeminiProvider{
		name:    name,
		baseURL: baseURL,
		apiKey:  apiKey,
		models:  models,
		client:  &http.Client{Timeout: 60 * time.Second},
		healthy: true,
	}
}

func (g *GeminiProvider) Name() string    { return g.name }
func (g *GeminiProvider) Models() []string { return g.models }

func (g *GeminiProvider) IsHealthy() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.healthy
}

func (g *GeminiProvider) setHealthy(h bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.healthy = h
}

// Send translates ChatRequest → Gemini format, calls API, translates response back.
func (g *GeminiProvider) Send(ctx context.Context, req *ChatRequest) (*ChatResponse, error) {
	// Translate messages: "assistant" → "model", "system" → "user"
	var contents []geminiContent
	for _, msg := range req.Messages {
		role := msg.Role
		switch role {
		case "system":
			role = "user"
		case "assistant":
			role = "model"
		}
		contents = append(contents, geminiContent{
			Role:  role,
			Parts: []geminiPart{{Text: msg.Content}},
		})
	}

	gemReq := geminiRequest{Contents: contents}
	if req.Temperature != nil || req.MaxTokens != nil {
		gemReq.GenerationConfig = &geminiGenerationConfig{
			Temperature:     req.Temperature,
			MaxOutputTokens: req.MaxTokens,
		}
	}

	body, err := json.Marshal(gemReq)
	if err != nil {
		return nil, fmt.Errorf("gemini: marshal failed: %w", err)
	}

	url := fmt.Sprintf("%s/models/%s:generateContent?key=%s", g.baseURL, req.Model, g.apiKey)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("gemini: request creation failed: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := g.client.Do(httpReq)
	if err != nil {
		g.setHealthy(false)
		return nil, fmt.Errorf("gemini: request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		g.setHealthy(false)
		return nil, fmt.Errorf("gemini: read failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		g.setHealthy(false)
		return nil, fmt.Errorf("gemini: status %d: %s", resp.StatusCode, string(respBody))
	}

	var gemResp geminiResponse
	if err := json.Unmarshal(respBody, &gemResp); err != nil {
		return nil, fmt.Errorf("gemini: parse failed: %w", err)
	}

	// Translate response back to standard format
	g.setHealthy(true)
	chatResp := &ChatResponse{
		ID:       fmt.Sprintf("gemini-%d", time.Now().UnixNano()),
		Object:   "chat.completion",
		Created:  time.Now().Unix(),
		Model:    req.Model,
		Provider: g.name,
	}

	for i, candidate := range gemResp.Candidates {
		text := ""
		if len(candidate.Content.Parts) > 0 {
			text = candidate.Content.Parts[0].Text
		}
		finishReason := "stop"
		if candidate.FinishReason == "MAX_TOKENS" {
			finishReason = "length"
		}
		chatResp.Choices = append(chatResp.Choices, Choice{
			Index:        i,
			Message:      Message{Role: "assistant", Content: text},
			FinishReason: finishReason,
		})
	}

	if gemResp.UsageMetadata != nil {
		chatResp.Usage = Usage{
			PromptTokens:     gemResp.UsageMetadata.PromptTokenCount,
			CompletionTokens: gemResp.UsageMetadata.CandidatesTokenCount,
			TotalTokens:      gemResp.UsageMetadata.TotalTokenCount,
		}
	}

	return chatResp, nil
}
