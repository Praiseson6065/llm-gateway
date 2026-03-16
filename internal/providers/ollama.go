// Ollama provider — local LLM inference, no API key needed.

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

// OllamaProvider implements Provider for local Ollama instances.
type OllamaProvider struct {
	name    string
	baseURL string
	models  []string
	client  *http.Client
	healthy bool
	mu      sync.RWMutex
}

// Ollama-specific types (unexported)
type ollamaRequest struct {
	Model    string          `json:"model"`
	Messages []ollamaMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Options  *ollamaOptions  `json:"options,omitempty"`
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaOptions struct {
	Temperature *float64 `json:"temperature,omitempty"`
	NumPredict  *int     `json:"num_predict,omitempty"`
}

type ollamaResponse struct {
	Model           string        `json:"model"`
	Message         ollamaMessage `json:"message"`
	Done            bool          `json:"done"`
	PromptEvalCount int           `json:"prompt_eval_count"`
	EvalCount       int           `json:"eval_count"`
}

// NewOllamaProvider creates an Ollama provider instance.
func NewOllamaProvider(name, baseURL string, models []string) *OllamaProvider {
	return &OllamaProvider{
		name:    name,
		baseURL: baseURL,
		models:  models,
		client:  &http.Client{Timeout: 120 * time.Second},
		healthy: true,
	}
}

func (o *OllamaProvider) Name() string    { return o.name }
func (o *OllamaProvider) Models() []string { return o.models }

func (o *OllamaProvider) IsHealthy() bool {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.healthy
}

func (o *OllamaProvider) setHealthy(h bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.healthy = h
}

// Send forwards a request to the local Ollama instance.
func (o *OllamaProvider) Send(ctx context.Context, req *ChatRequest) (*ChatResponse, error) {
	var messages []ollamaMessage
	for _, msg := range req.Messages {
		messages = append(messages, ollamaMessage{Role: msg.Role, Content: msg.Content})
	}

	ollamaReq := ollamaRequest{
		Model:    req.Model,
		Messages: messages,
		Stream:   false,
	}
	if req.Temperature != nil || req.MaxTokens != nil {
		ollamaReq.Options = &ollamaOptions{
			Temperature: req.Temperature,
			NumPredict:  req.MaxTokens,
		}
	}

	body, err := json.Marshal(ollamaReq)
	if err != nil {
		return nil, fmt.Errorf("ollama: marshal failed: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		o.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("ollama: request creation failed: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(httpReq)
	if err != nil {
		o.setHealthy(false)
		return nil, fmt.Errorf("ollama: request failed (is Ollama running?): %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		o.setHealthy(false)
		return nil, fmt.Errorf("ollama: read failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		o.setHealthy(false)
		return nil, fmt.Errorf("ollama: status %d: %s", resp.StatusCode, string(respBody))
	}

	var ollamaResp ollamaResponse
	if err := json.Unmarshal(respBody, &ollamaResp); err != nil {
		return nil, fmt.Errorf("ollama: parse failed: %w", err)
	}

	o.setHealthy(true)
	return &ChatResponse{
		ID:       fmt.Sprintf("ollama-%d", time.Now().UnixNano()),
		Object:   "chat.completion",
		Created:  time.Now().Unix(),
		Model:    ollamaResp.Model,
		Provider: o.name,
		Choices: []Choice{{
			Index:        0,
			Message:      Message{Role: ollamaResp.Message.Role, Content: ollamaResp.Message.Content},
			FinishReason: "stop",
		}},
		Usage: Usage{
			PromptTokens:     ollamaResp.PromptEvalCount,
			CompletionTokens: ollamaResp.EvalCount,
			TotalTokens:      ollamaResp.PromptEvalCount + ollamaResp.EvalCount,
		},
	}, nil
}
