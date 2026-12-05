// Package llm — клиент OpenAI-совместимого /chat/completions (llama.cpp llama-server, vLLM) с ответом по
// JSON Schema. Ни инструментов, ни истории: один запрос — один разбор.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
)

// maxResponseBytes — предел ответа сервера (разбор — единицы килобайт).
const maxResponseBytes = 1 << 20

// Client реализует usecase.Chat.
type Client struct {
	http      *http.Client
	apiKey    string // необязательный Bearer (llama-server --api-key); не логируется
	maxTokens int
}

var _ usecase.Chat = (*Client)(nil)

// New создаёт клиента. Таймаут — через контекст вызова.
func New(apiKey string, maxTokens int) *Client {
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	return &Client{http: &http.Client{Transport: &http.Transport{
		Proxy:                 nil, // тексты не уходят через прокси окружения
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 0, // ответ модели может ждать минуты: предел задаёт контекст
	}}, apiKey: apiKey, maxTokens: maxTokens}
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type request struct {
	Model          string         `json:"model"`
	Messages       []message      `json:"messages"`
	Temperature    float64        `json:"temperature"`
	MaxTokens      int            `json:"max_tokens"`
	ResponseFormat responseFormat `json:"response_format"`
	// ChatTemplateKwargs выключает «рассуждения» у моделей, которые их поддерживают (Qwen3):
	// разбору они не нужны, а ответ по грамматике JSON с ними ломается.
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs"`
	Stream             bool           `json:"stream"`
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema jsonSchema `json:"json_schema"`
}

type jsonSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type response struct {
	Choices []struct {
		Message      message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
}

// Complete отправляет промпты и возвращает текст ответа. Тексты ошибок не цитируют ни промпт, ни ответ.
func (c *Client) Complete(ctx context.Context, m usecase.Model, system, user string, schema json.RawMessage) (string, error) {
	body, err := json.Marshal(request{
		Model:              m.Name,
		Messages:           []message{{Role: "system", Content: system}, {Role: "user", Content: user}},
		Temperature:        0.2,
		MaxTokens:          c.maxTokens,
		ResponseFormat:     responseFormat{Type: "json_schema", JSONSchema: jsonSchema{Name: "recording_analysis", Strict: true, Schema: schema}},
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	})
	if err != nil {
		return "", err
	}
	url := strings.TrimRight(m.URL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("llm: bad model url: %w", usecase.ErrModelUnavailable)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("llm: timeout: %w", usecase.ErrModelUnavailable)
		}
		return "", fmt.Errorf("llm: request failed: %w", usecase.ErrModelUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return "", fmt.Errorf("llm: read response: %w", usecase.ErrModelUnavailable)
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		// llama-server отвечает 503, пока грузит модель, и когда все слоты заняты.
		return "", fmt.Errorf("llm: HTTP %d: %w", resp.StatusCode, usecase.ErrModelUnavailable)
	case resp.StatusCode != http.StatusOK:
		// 4xx: этот сервер не принимает запрос (схема, контекст длиннее окна). Следующая модель может принять.
		return "", fmt.Errorf("llm: HTTP %d: %w", resp.StatusCode, domain.ErrBadOutput)
	case len(data) > maxResponseBytes:
		return "", fmt.Errorf("llm: response too large: %w", domain.ErrBadOutput)
	}
	var r response
	if err := json.Unmarshal(data, &r); err != nil || len(r.Choices) == 0 {
		return "", fmt.Errorf("llm: unexpected response shape: %w", domain.ErrBadOutput)
	}
	choice := r.Choices[0]
	if choice.FinishReason == "length" {
		return "", fmt.Errorf("llm: answer cut at max_tokens: %w", domain.ErrBadOutput)
	}
	if strings.TrimSpace(choice.Message.Content) == "" {
		return "", fmt.Errorf("llm: empty answer: %w", domain.ErrBadOutput)
	}
	return choice.Message.Content, nil
}
