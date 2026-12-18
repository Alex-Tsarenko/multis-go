// Package openrouter — адаптер OpenRouter (OpenAI-совместимый API).
package openrouter

import (
	"multis-go/internal/providers"
	"multis-go/internal/providers/openaicompat"
)

// Provider — провайдер OpenRouter.
type Provider struct {
	*openaicompat.Client
}

// New создаёт провайдера с API-ключом пользователя.
func New(apiKey string) providers.Provider {
	return &Provider{openaicompat.New("openrouter", "https://openrouter.ai/api/v1", apiKey)}
}

// ID возвращает идентификатор провайдера.
func (p *Provider) ID() string { return "openrouter" }
