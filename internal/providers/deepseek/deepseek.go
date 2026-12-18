// Package deepseek — адаптер DeepSeek (OpenAI-совместимый API).
package deepseek

import (
	"multis-go/internal/providers"
	"multis-go/internal/providers/openaicompat"
)

// Provider — провайдер DeepSeek.
type Provider struct {
	*openaicompat.Client
}

// New создаёт провайдера с API-ключом пользователя.
func New(apiKey string) providers.Provider {
	return &Provider{openaicompat.New("deepseek", "https://api.deepseek.com", apiKey)}
}

// ID возвращает идентификатор провайдера.
func (p *Provider) ID() string { return "deepseek" }
