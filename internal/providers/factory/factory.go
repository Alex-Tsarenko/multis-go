// Package factory создаёт провайдеров по их ID с API-ключами из хранилища.
package factory

import (
	"fmt"

	"multis-go/internal/providers"
	"multis-go/internal/providers/deepseek"
	"multis-go/internal/providers/gemini"
	"multis-go/internal/providers/mock"
	"multis-go/internal/providers/ollama"
	"multis-go/internal/providers/openai"
	"multis-go/internal/providers/openrouter"
)

// ProviderIDs — список поддерживаемых провайдеров.
var ProviderIDs = []string{"ollama", "openrouter", "gemini", "deepseek", "openai", "mock"}

// New создаёт провайдера по ID. apiKeys — карта provider→key.
// Для ollama apiKey не нужен; mock не требует ключа.
func New(id string, apiKeys map[string]string) (providers.Provider, error) {
	switch id {
	case "ollama":
		return ollama.New(""), nil
	case "openrouter":
		return openrouter.New(apiKeys["openrouter"]), nil
	case "gemini":
		if apiKeys["gemini"] == "" {
			return nil, fmt.Errorf("gemini: API-ключ не задан")
		}
		return gemini.New(apiKeys["gemini"]), nil
	case "deepseek":
		return deepseek.New(apiKeys["deepseek"]), nil
	case "openai":
		return openai.New(apiKeys["openai"]), nil
	case "mock":
		return mock.New(), nil
	default:
		return nil, fmt.Errorf("неизвестный провайдер %q", id)
	}
}

// NeedsKey возвращает true, если провайдеру нужен API-ключ.
func NeedsKey(id string) bool {
	switch id {
	case "ollama", "mock":
		return false
	default:
		return true
	}
}
