// Package openai — адаптер OpenAI.
package openai

import (
	"multis-go/internal/providers"
	"multis-go/internal/providers/openaicompat"
)

// Provider — провайдер OpenAI.
type Provider struct {
	*openaicompat.Client
}

// New создаёт провайдера с API-ключом пользователя.
func New(apiKey string) providers.Provider {
	return &Provider{openaicompat.New("openai", "https://api.openai.com/v1", apiKey)}
}

// ID возвращает идентификатор провайдера.
func (p *Provider) ID() string { return "openai" }
