// Package params — каталог и фильтрация параметров моделей.
package params

import (
	"fmt"

	"multis-go/internal/providers"
)

// Canonical — канонический список параметров профиля.
var Canonical = []string{
	"system_prompt",
	"messages",
	"temperature",
	"max_tokens",
	"tools",
	"tool_choice",
	"provider_options",
}

// descriptions — описания канонических параметров.
var descriptions = map[string]string{
	"system_prompt":    "Системный промпт",
	"messages":         "Дополнительные контекстные сообщения",
	"temperature":      "Креативность ответов (0..2)",
	"max_tokens":       "Максимум токенов в ответе",
	"tools":            "Использование инструментов агента",
	"tool_choice":      "Политика выбора инструментов (auto/none/required)",
	"provider_options": "Специфичные опции провайдера",
}

// ForModel возвращает объединённый список параметров: канонический каталог
// + данные провайдера. Поддержка определяется данными провайдера, если они есть.
func ForModel(providerSet providers.ParamSet) providers.ParamSet {
	supported := map[string]bool{}
	for _, p := range providerSet.Params {
		supported[p.Name] = p.Supported
	}
	out := providers.ParamSet{Params: []providers.ParamInfo{}}
	for _, name := range Canonical {
		info := providers.ParamInfo{Name: name, Supported: supported[name], Description: descriptions[name]}
		// Если провайдер не сообщил о параметре — считаем поддерживаемым
		// только базовые, остальные помечаем неподдерживаемыми.
		if _, known := supported[name]; !known {
			info.Supported = name == "system_prompt" || name == "messages" || name == "tools"
		}
		out.Params = append(out.Params, info)
	}
	// Provider-specific параметры от провайдера, которых нет в каталоге.
	for _, p := range providerSet.Params {
		found := false
		for _, c := range out.Params {
			if c.Name == p.Name {
				found = true
				break
			}
		}
		if !found {
			out.Params = append(out.Params, p)
		}
	}
	return out
}

// Unsupported возвращает имена параметров, которые пользователь задал в профиле,
// но модель не поддерживает.
func Unsupported(paramSet providers.ParamSet, temperature float64, maxTokens int, tools bool, toolChoice string, hasProviderOptions bool) []string {
	supported := map[string]bool{}
	for _, p := range paramSet.Params {
		supported[p.Name] = p.Supported
	}
	var out []string
	check := func(name string, set bool) {
		if set && !supported[name] {
			out = append(out, name)
		}
	}
	check("temperature", temperature != 0)
	check("max_tokens", maxTokens != 0)
	check("tools", tools)
	check("tool_choice", toolChoice != "" && toolChoice != "auto")
	check("provider_options", hasProviderOptions)
	return out
}

// Warnings формирует человекочитаемые предупреждения о неподдерживаемых параметрах.
func Warnings(paramSet providers.ParamSet, temperature float64, maxTokens int, tools bool, toolChoice string, hasProviderOptions bool) []string {
	names := Unsupported(paramSet, temperature, maxTokens, tools, toolChoice, hasProviderOptions)
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, fmt.Sprintf("Параметр %q не поддерживается выбранной моделью и будет проигнорирован", n))
	}
	return out
}
