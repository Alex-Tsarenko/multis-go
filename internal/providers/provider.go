// Package providers определяет интерфейс LLM-провайдеров и общие типы.
package providers

import "context"

// Message — сообщение диалога.
type Message struct {
	Role       string     `json:"role"` // system|user|assistant|tool
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"` // имя инструмента для role=tool
}

// ToolSpec — описание инструмента, передаваемое модели.
type ToolSpec struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  string `json:"parameters"` // JSON Schema
}

// ToolCall — вызов инструмента, запрошенный моделью.
type ToolCall struct {
	ID        string `json:"id" yaml:"id"`
	Name      string `json:"name" yaml:"name"`
	Arguments string `json:"arguments" yaml:"arguments"` // JSON-строка аргументов
}

// ModelInfo — информация о модели провайдера.
type ModelInfo struct {
	ID           string   `json:"id"`
	Name         string   `json:"name,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// ParamInfo — поддерживаемый параметр модели.
type ParamInfo struct {
	Name        string `json:"name"`
	Supported   bool   `json:"supported"`
	Description string `json:"description,omitempty"`
}

// ParamSet — набор параметров, поддерживаемых моделью.
type ParamSet struct {
	Params []ParamInfo `json:"params"`
}

// TokenUsage — счётчики токенов, сообщаемые провайдером.
type TokenUsage struct {
	Prompt     int `json:"prompt"`
	Completion int `json:"completion"`
}

// StreamEvent — событие потокового ответа провайдера.
type StreamEvent struct {
	Type      string      `json:"type"` // text|tool_call|done|error|usage
	Text      string      `json:"text,omitempty"`
	ToolCalls []ToolCall  `json:"tool_calls,omitempty"`
	Err       string      `json:"error,omitempty"`
	Usage     *TokenUsage `json:"usage,omitempty"`
}

// ChatRequest — запрос на один шаг чата.
type ChatRequest struct {
	Model           string
	Messages        []Message
	SystemPrompt    string
	Temperature     float64
	MaxTokens       int
	Tools           []ToolSpec
	ToolChoice      string // "", "auto", "none", "required"
	ProviderOptions map[string]any
}

// DecisionRequest — запрос к модели, которая выбирает один из заданных вариантов.
type DecisionRequest struct {
	Model    string
	State    string
	Question string
	Choices  map[string]string
}

// DecisionResult — выбранный вариант и уверенность модели.
type DecisionResult struct {
	Choice        string
	Confidence    float64
	Probabilities map[string]float64 // вероятность каждого варианта
}

// DecisionProvider — дополнительный интерфейс провайдера для decision-моделей.
type DecisionProvider interface {
	Decide(ctx context.Context, req DecisionRequest) (DecisionResult, error)
}

// Provider — интерфейс LLM-провайдера.
type Provider interface {
	// ID возвращает идентификатор провайдера.
	ID() string
	// ListModels возвращает список доступных моделей.
	ListModels(ctx context.Context) ([]ModelInfo, error)
	// SupportedParams возвращает параметры, поддерживаемые моделью.
	SupportedParams(ctx context.Context, model string) (ParamSet, error)
	// Chat выполняет один шаг чата и возвращает поток событий.
	Chat(ctx context.Context, req ChatRequest) (<-chan StreamEvent, error)
}
