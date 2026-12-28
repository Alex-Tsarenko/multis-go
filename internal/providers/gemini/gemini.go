// Package gemini — адаптер Google Gemini (generativelanguage API).
package gemini

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"multis-go/internal/providers"
)

const baseURL = "https://generativelanguage.googleapis.com/v1beta"

// Provider — провайдер Gemini.
type Provider struct {
	apiKey string
	http   *http.Client
}

// New создаёт провайдера с API-ключом.
func New(apiKey string) providers.Provider {
	return &Provider{apiKey: apiKey, http: &http.Client{Timeout: 10 * time.Minute}}
}

// ID возвращает идентификатор провайдера.
func (p *Provider) ID() string { return "gemini" }

func (p *Provider) endpoint(path string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return baseURL + path + sep + "key=" + url.QueryEscape(p.apiKey)
}

// ListModels возвращает список моделей через /v1beta/models.
func (p *Provider) ListModels(ctx context.Context) ([]providers.ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint("/models"), nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return nil, providerError(resp.StatusCode, b)
	}
	var out struct {
		Models []struct {
			Name string `json:"name"` // "models/gemini-2.0-flash"
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("gemini: %w", err)
	}
	models := make([]providers.ModelInfo, 0, len(out.Models))
	for _, m := range out.Models {
		id := strings.TrimPrefix(m.Name, "models/")
		models = append(models, providers.ModelInfo{ID: id, Name: id})
	}
	return models, nil
}

// SupportedParams возвращает базовый набор параметров Gemini.
func (p *Provider) SupportedParams(ctx context.Context, model string) (providers.ParamSet, error) {
	return providers.ParamSet{Params: []providers.ParamInfo{
		{Name: "system_prompt", Supported: true},
		{Name: "messages", Supported: true},
		{Name: "tools", Supported: true},
		{Name: "temperature", Supported: true},
		{Name: "max_tokens", Supported: true},
	}}, nil
}

// --- generateContent ---

type part struct {
	Text             string        `json:"text,omitempty"`
	FunctionCall     *functionCall `json:"functionCall,omitempty"`
	FunctionResponse *functionResp `json:"functionResponse,omitempty"`
}

type functionCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type functionResp struct {
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type content struct {
	Role  string `json:"role"` // user|model
	Parts []part `json:"parts"`
}

type genConfig struct {
	Temperature     *float64 `json:"temperature,omitempty"`
	MaxOutputTokens *int     `json:"maxOutputTokens,omitempty"`
}

type toolDecl struct {
	FunctionDeclarations []struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"functionDeclarations"`
}

type genRequest struct {
	Contents          []content  `json:"contents"`
	SystemInstruction *content   `json:"systemInstruction,omitempty"`
	GenerationConfig  *genConfig `json:"generationConfig,omitempty"`
	Tools             []toolDecl `json:"tools,omitempty"`
}

// toContents конвертирует общие сообщения в формат Gemini.
func toContents(systemPrompt string, msgs []providers.Message) ([]content, *content) {
	var sys *content
	if systemPrompt != "" {
		sys = &content{Role: "user", Parts: []part{{Text: systemPrompt}}}
	}
	out := make([]content, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case "assistant":
			c := content{Role: "model"}
			if len(m.ToolCalls) > 0 {
				for _, tc := range m.ToolCalls {
					var args map[string]any
					_ = json.Unmarshal([]byte(tc.Arguments), &args)
					if args == nil {
						args = map[string]any{}
					}
					c.Parts = append(c.Parts, part{FunctionCall: &functionCall{Name: tc.Name, Args: args}})
				}
			} else {
				c.Parts = append(c.Parts, part{Text: m.Content})
			}
			out = append(out, c)
		case "tool":
			out = append(out, content{Role: "user", Parts: []part{{FunctionResponse: &functionResp{
				Name:     m.Name,
				Response: map[string]any{"result": m.Content},
			}}}})
		default:
			out = append(out, content{Role: "user", Parts: []part{{Text: m.Content}}})
		}
	}
	return out, sys
}

// Chat выполняет один шаг чата через streamGenerateContent (SSE).
func (p *Provider) Chat(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	contents, sys := toContents(req.SystemPrompt, req.Messages)
	body := genRequest{Contents: contents, SystemInstruction: sys}
	if req.Temperature != 0 || req.MaxTokens != 0 {
		gc := &genConfig{}
		if req.Temperature != 0 {
			gc.Temperature = &req.Temperature
		}
		if req.MaxTokens != 0 {
			gc.MaxOutputTokens = &req.MaxTokens
		}
		body.GenerationConfig = gc
	}
	if len(req.Tools) > 0 {
		td := toolDecl{}
		for _, t := range req.Tools {
			var params map[string]any
			_ = json.Unmarshal([]byte(t.Parameters), &params)
			td.FunctionDeclarations = append(td.FunctionDeclarations, struct {
				Name        string         `json:"name"`
				Description string         `json:"description"`
				Parameters  map[string]any `json:"parameters"`
			}{Name: t.Name, Description: t.Description, Parameters: params})
		}
		body.Tools = []toolDecl{td}
	}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := p.endpoint("/models/" + req.Model + ":streamGenerateContent?alt=sse")
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return nil, providerError(resp.StatusCode, b)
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
		var calls []providers.ToolCall
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if payload == "" {
				continue
			}
			var chunk struct {
				Candidates []struct {
					Content struct {
						Parts []struct {
							Text             string        `json:"text"`
							FunctionCall     *functionCall `json:"functionCall"`
							FunctionResponse *functionResp `json:"functionResponse"`
						} `json:"parts"`
					} `json:"content"`
				} `json:"candidates"`
				UsageMetadata *struct {
					PromptTokens     int `json:"promptTokenCount"`
					CandidatesTokens int `json:"candidatesTokenCount"`
				} `json:"usageMetadata"`
			}
			if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
				continue
			}
			if chunk.UsageMetadata != nil && !send(providers.StreamEvent{Type: "usage", Usage: &providers.TokenUsage{
				Prompt: chunk.UsageMetadata.PromptTokens, Completion: chunk.UsageMetadata.CandidatesTokens,
			}}) {
				return
			}
			for _, cand := range chunk.Candidates {
				for _, pt := range cand.Content.Parts {
					if pt.Text != "" && !send(providers.StreamEvent{Type: "text", Text: pt.Text}) {
						return
					}
					if pt.FunctionCall != nil {
						args, _ := json.Marshal(pt.FunctionCall.Args)
						calls = append(calls, providers.ToolCall{
							ID:        fmt.Sprintf("call_%d", len(calls)),
							Name:      pt.FunctionCall.Name,
							Arguments: string(args),
						})
					}
				}
			}
		}
		if err := scanner.Err(); err != nil {
			send(providers.StreamEvent{Type: "error", Err: err.Error()})
			return
		}
		if len(calls) > 0 && !send(providers.StreamEvent{Type: "tool_call", ToolCalls: calls}) {
			return
		}
		send(providers.StreamEvent{Type: "done"})
	}()
	return out, nil
}

// providerError формирует читаемую ошибку, извлекая message из JSON-тела.
func providerError(status int, body []byte) error {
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
	return fmt.Errorf("gemini: HTTP %d: %s", status, msg)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
