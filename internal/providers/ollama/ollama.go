// Package ollama — адаптер локального Ollama.
package ollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"multis-go/internal/providers"
)

const defaultBaseURL = "http://localhost:11434"

// Provider — провайдер Ollama.
type Provider struct {
	baseURL string
	http    *http.Client
}

// New создаёт провайдера. baseURL пустой → http://localhost:11434.
func New(baseURL string) providers.Provider {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Provider{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: 10 * time.Minute}}
}

// ID возвращает идентификатор провайдера.
func (p *Provider) ID() string { return "ollama" }

// Decide calls Ollama System One for models with the decision capability.
func (p *Provider) Decide(ctx context.Context, req providers.DecisionRequest) (providers.DecisionResult, error) {
	type choiceQuestion struct {
		Type         string            `json:"type"`
		Instructions string            `json:"instructions"`
		Criteria     map[string]string `json:"criteria"`
	}
	var resp struct {
		Answers map[string]struct {
			Type          string             `json:"type"`
			Choice        string             `json:"choice"`
			Confidence    float64            `json:"confidence"`
			Probabilities map[string]float64 `json:"probabilities"`
		} `json:"answers"`
	}
	body := struct {
		Model     string                    `json:"model"`
		State     string                    `json:"state"`
		Questions map[string]choiceQuestion `json:"questions"`
	}{
		Model: req.Model,
		State: req.State,
		Questions: map[string]choiceQuestion{
			"intent": {
				Type:         "choice",
				Instructions: req.Question,
				Criteria:     req.Choices,
			},
		},
	}
	if err := p.do(ctx, http.MethodPost, "/v1/systemone", body, &resp); err != nil {
		return providers.DecisionResult{}, err
	}
	answer, ok := resp.Answers["intent"]
	if !ok || answer.Type != "choice" || answer.Choice == "" {
		return providers.DecisionResult{}, fmt.Errorf("ollama decision: ответ intent отсутствует или невалиден")
	}
	return providers.DecisionResult{Choice: answer.Choice, Confidence: answer.Confidence, Probabilities: answer.Probabilities}, nil
}

// ListModels возвращает список моделей через /api/tags.
func (p *Provider) ListModels(ctx context.Context) ([]providers.ModelInfo, error) {
	var resp struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := p.do(ctx, http.MethodGet, "/api/tags", nil, &resp); err != nil {
		return nil, err
	}
	models := make([]providers.ModelInfo, 0, len(resp.Models))
	for _, m := range resp.Models {
		id := m.Name
		if id == "" {
			id = m.Model
		}
		models = append(models, providers.ModelInfo{ID: id, Name: id})
	}
	// Capabilities каждой модели — через /api/show (параллельно).
	var wg sync.WaitGroup
	for i := range models {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var show struct {
				Capabilities []string `json:"capabilities"`
			}
			if err := p.do(ctx, http.MethodPost, "/api/show", map[string]string{"model": models[i].ID}, &show); err == nil {
				models[i].Capabilities = show.Capabilities
			}
		}(i)
	}
	wg.Wait()
	return models, nil
}

// SupportedParams возвращает параметры модели через /api/show.
func (p *Provider) SupportedParams(ctx context.Context, model string) (providers.ParamSet, error) {
	set := providers.ParamSet{Params: []providers.ParamInfo{
		{Name: "system_prompt", Supported: true},
		{Name: "messages", Supported: true},
		{Name: "tools", Supported: true},
		{Name: "temperature", Supported: true},
		{Name: "max_tokens", Supported: true},
		{Name: "provider_options", Supported: true},
	}}
	// Детали capabilities из /api/show.
	var resp struct {
		Capabilities []string `json:"capabilities"`
	}
	if err := p.do(ctx, http.MethodPost, "/api/show", map[string]string{"model": model}, &resp); err == nil {
		caps := map[string]bool{}
		for _, c := range resp.Capabilities {
			caps[c] = true
		}
		for i := range set.Params {
			switch set.Params[i].Name {
			case "tools":
				set.Params[i].Supported = caps["tools"]
			}
		}
	}
	return set, nil
}

func (p *Provider) do(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.baseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return fmt.Errorf("ollama недоступен (%s): %w", p.baseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("ollama: HTTP %d: %s", resp.StatusCode, truncate(string(b), 300))
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

// providerOptionInt извлекает целочисленную опцию из provider_options.
// Значения приходят из JSON/YAML как float64, int или строка.
func providerOptionInt(opts map[string]any, key string) (int, bool) {
	v, ok := opts[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	case string:
		var parsed int
		if _, err := fmt.Sscanf(n, "%d", &parsed); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// normalizeArgs приводит arguments из ответа Ollama к JSON-строке.
// Ollama может прислать и объект {"a":1}, и строку "{\"a\":1}".
func normalizeArgs(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return string(raw)
}

// ollamaTool — формат инструмента Ollama.
type ollamaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type chatReq struct {
	Model    string         `json:"model"`
	Messages []ollamaMsg    `json:"messages"`
	Stream   bool           `json:"stream"`
	Think    *bool          `json:"think,omitempty"`
	Tools    []ollamaTool   `json:"tools,omitempty"`
	Options  map[string]any `json:"options,omitempty"`
}

type ollamaToolCall struct {
	ID       string `json:"id,omitempty"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"` // объект JSON (или строка с JSON)
	} `json:"function"`
}

type ollamaMsg struct {
	Role      string           `json:"role"`
	Content   string           `json:"content"`
	Name      string           `json:"name,omitempty"` // имя инструмента для role=tool
	ToolCalls []ollamaToolCall `json:"tool_calls,omitempty"`
}

// toOllamaMessages конвертирует общие сообщения в формат Ollama.
func toOllamaMessages(systemPrompt string, msgs []providers.Message) []ollamaMsg {
	out := make([]ollamaMsg, 0, len(msgs)+1)
	if systemPrompt != "" {
		out = append(out, ollamaMsg{Role: "system", Content: systemPrompt})
	}
	for _, m := range msgs {
		om := ollamaMsg{Role: m.Role, Content: m.Content, Name: m.Name}
		if m.Role == "assistant" {
			for _, tc := range m.ToolCalls {
				var otc ollamaToolCall
				otc.ID = tc.ID
				otc.Function.Name = tc.Name
				// Ollama ждёт arguments объектом, а не JSON-строкой.
				if json.Valid([]byte(tc.Arguments)) {
					otc.Function.Arguments = json.RawMessage(tc.Arguments)
				} else {
					otc.Function.Arguments = json.RawMessage(`{}`)
				}
				om.ToolCalls = append(om.ToolCalls, otc)
			}
		}
		out = append(out, om)
	}
	return out
}

// Chat выполняет один шаг чата через /api/chat со стримингом.
func (p *Provider) Chat(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	body := chatReq{
		Model:    req.Model,
		Messages: toOllamaMessages(req.SystemPrompt, req.Messages),
		Stream:   true,
	}
	for _, t := range req.Tools {
		var params map[string]any
		_ = json.Unmarshal([]byte(t.Parameters), &params)
		ot := ollamaTool{Type: "function"}
		ot.Function.Name = t.Name
		ot.Function.Description = t.Description
		ot.Function.Parameters = params
		body.Tools = append(body.Tools, ot)
	}
	// Thinking-режим отключён по умолчанию; включается через
	// provider_options.think = true в профиле.
	think := false
	if v, ok := req.ProviderOptions["think"].(bool); ok {
		think = v
	}
	body.Think = &think
	opts := map[string]any{}
	if req.Temperature != 0 {
		opts["temperature"] = req.Temperature
	}
	if req.MaxTokens != 0 {
		opts["num_predict"] = req.MaxTokens
	}
	// provider_options.num_ctx — размер контекстного окна. Без него
	// Ollama использует ~4096 токенов и молча обрезает длинные промпты.
	if n, ok := providerOptionInt(req.ProviderOptions, "num_ctx"); ok && n > 0 {
		opts["num_ctx"] = n
	}
	if len(opts) > 0 {
		body.Options = opts
	}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/api/chat", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("ollama недоступен (%s): %w", p.baseURL, err)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama: HTTP %d: %s", resp.StatusCode, truncate(string(b), 500))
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
		var pending []providers.ToolCall
		for scanner.Scan() {
			line := scanner.Bytes()
			if len(line) == 0 {
				continue
			}
			var chunk struct {
				Message struct {
					Role      string `json:"role"`
					Content   string `json:"content"`
					ToolCalls []struct {
						ID       string `json:"id"`
						Function struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"message"`
				Done            bool `json:"done"`
				PromptEvalCount int  `json:"prompt_eval_count"`
				EvalCount       int  `json:"eval_count"`
			}
			if err := json.Unmarshal(line, &chunk); err != nil {
				continue
			}
			if chunk.Message.Content != "" && !send(providers.StreamEvent{Type: "text", Text: chunk.Message.Content}) {
				return
			}
			for _, tc := range chunk.Message.ToolCalls {
				pending = append(pending, providers.ToolCall{
					ID:        firstNonEmpty(tc.ID, fmt.Sprintf("call_%d", len(pending))),
					Name:      tc.Function.Name,
					Arguments: normalizeArgs(tc.Function.Arguments),
				})
			}
			if chunk.Done {
				if chunk.PromptEvalCount > 0 && !send(providers.StreamEvent{
					Type:  "usage",
					Usage: &providers.TokenUsage{Prompt: chunk.PromptEvalCount, Completion: chunk.EvalCount},
				}) {
					return
				}
				if len(pending) > 0 && !send(providers.StreamEvent{Type: "tool_call", ToolCalls: pending}) {
					return
				}
				send(providers.StreamEvent{Type: "done"})
				return
			}
		}
		if err := scanner.Err(); err != nil {
			send(providers.StreamEvent{Type: "error", Err: err.Error()})
			return
		}
		if len(pending) > 0 && !send(providers.StreamEvent{Type: "tool_call", ToolCalls: pending}) {
			return
		}
		send(providers.StreamEvent{Type: "done"})
	}()
	return out, nil
}
