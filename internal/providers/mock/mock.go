// Package mock — mock-провайдер для разработки UI и агента без реальных ключей.
package mock

import (
	"context"
	"fmt"
	"strings"

	"multis-go/internal/providers"
)

// Provider — mock-провайдер.
type Provider struct{}

// New создаёт mock-провайдера.
func New() providers.Provider { return &Provider{} }

// ID возвращает идентификатор провайдера.
func (p *Provider) ID() string { return "mock" }

// ListModels возвращает тестовые модели.
func (p *Provider) ListModels(ctx context.Context) ([]providers.ModelInfo, error) {
	return []providers.ModelInfo{
		{ID: "mock-small", Name: "Mock Small"},
		{ID: "mock-large", Name: "Mock Large"},
	}, nil
}

// SupportedParams возвращает полный набор параметров.
func (p *Provider) SupportedParams(ctx context.Context, model string) (providers.ParamSet, error) {
	return providers.ParamSet{Params: []providers.ParamInfo{
		{Name: "system_prompt", Supported: true},
		{Name: "messages", Supported: true},
		{Name: "tools", Supported: true},
		{Name: "temperature", Supported: true},
		{Name: "max_tokens", Supported: true},
	}}, nil
}

// Chat имитирует ответ модели.
// Если последнее сообщение пользователя содержит "toolcall", возвращает вызов read_file.
func (p *Provider) Chat(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	out := make(chan providers.StreamEvent, 16)
	go func() {
		defer close(out)
		last := ""
		hasToolResult := false
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role == "user" && last == "" {
				last = req.Messages[i].Content
			}
			if req.Messages[i].Role == "tool" {
				hasToolResult = true
			}
		}
		if hasToolResult {
			out <- providers.StreamEvent{Type: "text", Text: "Mock: инструменты отработали, результат получен."}
			out <- providers.StreamEvent{Type: "done"}
			return
		}
		if strings.Contains(last, "toolcall") {
			out <- providers.StreamEvent{Type: "tool_call", ToolCalls: []providers.ToolCall{{
				ID: "call_mock_1", Name: "read_file", Arguments: `{"path":"README.md"}`,
			}}}
			out <- providers.StreamEvent{Type: "done"}
			return
		}
		if strings.Contains(strings.ToLower(last), "run:") {
			cmd := strings.TrimSpace(strings.TrimPrefix(last, "run:"))
			if cmd == last {
				cmd = strings.TrimSpace(strings.TrimPrefix(strings.ToLower(last), "run:"))
			}
			out <- providers.StreamEvent{Type: "tool_call", ToolCalls: []providers.ToolCall{{
				ID: "call_mock_2", Name: "run_command", Arguments: fmt.Sprintf(`{"command":%q}`, cmd),
			}}}
			out <- providers.StreamEvent{Type: "done"}
			return
		}
		out <- providers.StreamEvent{Type: "text", Text: "Mock response: " + last}
		out <- providers.StreamEvent{Type: "usage", Usage: &providers.TokenUsage{Prompt: 128, Completion: 16}}
		out <- providers.StreamEvent{Type: "done"}
	}()
	return out, nil
}
