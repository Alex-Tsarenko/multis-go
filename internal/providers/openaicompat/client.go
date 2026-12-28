// Package openaicompat — адаптер для OpenAI-совместимых API
// (OpenAI, OpenRouter, DeepSeek).
package openaicompat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"multis-go/internal/providers"
)

// Client — клиент OpenAI-совместимого API.
type Client struct {
	ProviderID string
	BaseURL    string
	APIKey     string
	http       *http.Client
}

// New создаёт клиент. apiKey может быть пустым (например, локальные прокси).
func New(id, baseURL, apiKey string) *Client {
	return &Client{
		ProviderID: id,
		BaseURL:    strings.TrimRight(baseURL, "/"),
		APIKey:     apiKey,
		http:       &http.Client{Timeout: 10 * time.Minute},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	// OpenRouter рекомендует заголовки атрибуции; безвредны для всех.
	if c.ProviderID == "openrouter" {
		req.Header.Set("HTTP-Referer", "http://localhost:8080")
		req.Header.Set("X-Title", "multis-go")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return providerError(c.ProviderID, resp.StatusCode, data)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// providerError формирует читаемую ошибку провайдера,
// извлекая message из JSON-тела ответа, если оно есть.
func providerError(providerID string, status int, body []byte) error {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := ""
	if err := json.Unmarshal(body, &parsed); err == nil {
		msg = parsed.Error.Message
	}
	if msg == "" {
		msg = truncate(string(body), 300)
	}
	return fmt.Errorf("%s: HTTP %d: %s", providerID, status, msg)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// ListModels возвращает список моделей.
func (c *Client) ListModels(ctx context.Context) ([]providers.ModelInfo, error) {
	var resp struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/models", nil, &resp); err != nil {
		return nil, err
	}
	models := make([]providers.ModelInfo, 0, len(resp.Data))
	for _, m := range resp.Data {
		models = append(models, providers.ModelInfo{ID: m.ID, Name: m.Name})
	}
	return models, nil
}

// SupportedParams возвращает базовый набор параметров OpenAI-совместимого API.
// Детализация по конкретной модели недоступна без каталога — params фильтрует статически.
func (c *Client) SupportedParams(ctx context.Context, model string) (providers.ParamSet, error) {
	return providers.ParamSet{Params: []providers.ParamInfo{
		{Name: "temperature", Supported: true},
		{Name: "max_tokens", Supported: true},
		{Name: "tools", Supported: true},
		{Name: "tool_choice", Supported: true},
		{Name: "system_prompt", Supported: true},
	}}, nil
}

// --- chat completions ---

type chatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chatRequest struct {
	Model         string         `json:"model"`
	Messages      []chatMessage  `json:"messages"`
	Stream        bool           `json:"stream"`
	StreamOptions *streamOptions `json:"stream_options,omitempty"`
	Temperature   *float64       `json:"temperature,omitempty"`
	MaxTokens     *int           `json:"max_tokens,omitempty"`
	Tools         []toolSpec     `json:"tools,omitempty"`
	ToolChoice    any            `json:"tool_choice,omitempty"`
}

// streamOptions запрашивает usage в последнем чанке стрима.
type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type toolSpec struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

// Chat выполняет один шаг чата со стримингом.
func (c *Client) Chat(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	msgs := make([]chatMessage, 0, len(req.Messages)+1)
	if req.SystemPrompt != "" {
		msgs = append(msgs, chatMessage{Role: "system", Content: req.SystemPrompt})
	}
	for _, m := range req.Messages {
		cm := chatMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID, Name: m.Name}
		for _, tc := range m.ToolCalls {
			var fn toolCall
			fn.ID = tc.ID
			fn.Type = "function"
			fn.Function.Name = tc.Name
			fn.Function.Arguments = tc.Arguments
			cm.ToolCalls = append(cm.ToolCalls, fn)
		}
		msgs = append(msgs, cm)
	}

	body := chatRequest{Model: req.Model, Messages: msgs, Stream: true, StreamOptions: &streamOptions{IncludeUsage: true}}
	if req.Temperature != 0 {
		body.Temperature = &req.Temperature
	}
	if req.MaxTokens != 0 {
		body.MaxTokens = &req.MaxTokens
	}
	if len(req.Tools) > 0 {
		for _, t := range req.Tools {
			var params map[string]any
			_ = json.Unmarshal([]byte(t.Parameters), &params)
			ts := toolSpec{Type: "function"}
			ts.Function.Name = t.Name
			ts.Function.Description = t.Description
			ts.Function.Parameters = params
			body.Tools = append(body.Tools, ts)
		}
		switch req.ToolChoice {
		case "none":
			body.ToolChoice = "none"
		case "required":
			body.ToolChoice = "required"
		default:
			body.ToolChoice = "auto"
		}
	}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	// ProviderOptions — произвольные top-level поля запроса (provider-specific).
	if len(req.ProviderOptions) > 0 {
		var m map[string]any
		if err := json.Unmarshal(data, &m); err == nil {
			for k, v := range req.ProviderOptions {
				m[k] = v
			}
			if data, err = json.Marshal(m); err != nil {
				return nil, err
			}
		}
	}
	send := func(payload []byte) (*http.Response, error) {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if c.APIKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
		}
		if c.ProviderID == "openrouter" {
			httpReq.Header.Set("HTTP-Referer", "http://localhost:8080")
			httpReq.Header.Set("X-Title", "multis-go")
		}
		return c.http.Do(httpReq)
	}

	resp, err := send(data)
	if err != nil {
		return nil, err
	}
	// Некоторые reasoning-модели (например, OpenAI Luna) отклоняют function tools
	// с дефолтным reasoning_effort. Если провайдер сам подсказывает решение и
	// пользователь не задал reasoning_effort через provider_options — повторяем
	// запрос с reasoning_effort=none (reasoning при этом отключается).
	if resp.StatusCode == http.StatusBadRequest && len(req.Tools) > 0 {
		if _, userSet := req.ProviderOptions["reasoning_effort"]; !userSet {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if bytes.Contains(b, []byte("reasoning_effort")) {
				var m map[string]any
				if err := json.Unmarshal(data, &m); err == nil {
					m["reasoning_effort"] = "none"
					if retry, merr := json.Marshal(m); merr == nil {
						if resp, err = send(retry); err != nil {
							return nil, err
						}
					}
				}
			} else {
				return nil, providerError(c.ProviderID, resp.StatusCode, b)
			}
		}
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return nil, providerError(c.ProviderID, resp.StatusCode, b)
	}

	out := make(chan providers.StreamEvent, 64)
	go func() {
		defer resp.Body.Close()
		defer close(out)
		// send не блокируется вечно, если читатель ушёл (отмена контекста).
		send := func(ev providers.StreamEvent) bool {
			select {
			case out <- ev:
				return true
			case <-ctx.Done():
				return false
			}
		}
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		var toolCalls []providers.ToolCall
		toolArgs := map[int]*strings.Builder{}
		toolNames := map[int]string{}
		toolIDs := map[int]string{}

		// collectCalls собирает вызовы по всем известным индексам —
		// включая вызовы без дельт аргументов.
		collectCalls := func() {
			idxs := map[int]struct{}{}
			for i := range toolArgs {
				idxs[i] = struct{}{}
			}
			for i := range toolNames {
				idxs[i] = struct{}{}
			}
			for i := range toolIDs {
				idxs[i] = struct{}{}
			}
			for idx := range idxs {
				args := "{}"
				if toolArgs[idx] != nil {
					args = toolArgs[idx].String()
				}
				id := toolIDs[idx]
				if id == "" {
					id = fmt.Sprintf("call_%d", idx)
				}
				toolCalls = append(toolCalls, providers.ToolCall{ID: id, Name: toolNames[idx], Arguments: args})
			}
		}

		flushTools := func() bool {
			if len(toolCalls) == 0 {
				return true
			}
			ok := send(providers.StreamEvent{Type: "tool_call", ToolCalls: toolCalls})
			toolCalls = nil
			toolArgs = map[int]*strings.Builder{}
			toolNames = map[int]string{}
			toolIDs = map[int]string{}
			return ok
		}

		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			payload := strings.TrimPrefix(line, "data: ")
			if payload == "[DONE]" {
				break
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content   string `json:"content"`
						ToolCalls []struct {
							Index    int    `json:"index"`
							ID       string `json:"id"`
							Function struct {
								Name      string `json:"name"`
								Arguments string `json:"arguments"`
							} `json:"function"`
						} `json:"tool_calls"`
					} `json:"delta"`
					FinishReason *string `json:"finish_reason"`
				} `json:"choices"`
				Usage *struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
				} `json:"usage"`
			}
			if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
				continue
			}
			// Usage приходит отдельным чанком без choices.
			if chunk.Usage != nil {
				if !send(providers.StreamEvent{Type: "usage", Usage: &providers.TokenUsage{
					Prompt: chunk.Usage.PromptTokens, Completion: chunk.Usage.CompletionTokens,
				}}) {
					return
				}
			}
			if len(chunk.Choices) == 0 {
				continue
			}
			ch := chunk.Choices[0]
			if ch.Delta.Content != "" && !send(providers.StreamEvent{Type: "text", Text: ch.Delta.Content}) {
				return
			}
			for _, tc := range ch.Delta.ToolCalls {
				idx := tc.Index
				if tc.ID != "" {
					toolIDs[idx] = tc.ID
				}
				if tc.Function.Name != "" {
					toolNames[idx] = tc.Function.Name
				}
				if tc.Function.Arguments != "" {
					if toolArgs[idx] == nil {
						toolArgs[idx] = &strings.Builder{}
					}
					toolArgs[idx].WriteString(tc.Function.Arguments)
				}
			}
			if ch.FinishReason != nil && *ch.FinishReason == "tool_calls" {
				collectCalls()
				if !flushTools() {
					return
				}
			}
		}
		// Страховка: некоторые провайдеры не шлют finish_reason=tool_calls.
		if len(toolCalls) == 0 && (len(toolArgs) > 0 || len(toolNames) > 0 || len(toolIDs) > 0) {
			collectCalls()
			if !flushTools() {
				return
			}
		}
		if err := scanner.Err(); err != nil {
			send(providers.StreamEvent{Type: "error", Err: err.Error()})
			return
		}
		send(providers.StreamEvent{Type: "done"})
	}()
	return out, nil
}
