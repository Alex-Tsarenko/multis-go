package params

import (
	"testing"

	"multis-go/internal/providers"
)

func TestForModel(t *testing.T) {
	set := ForModel(providers.ParamSet{Params: []providers.ParamInfo{
		{Name: "temperature", Supported: true},
		{Name: "tools", Supported: false},
		{Name: "custom_opt", Supported: true},
	}})
	m := map[string]providers.ParamInfo{}
	for _, p := range set.Params {
		m[p.Name] = p
	}
	if !m["temperature"].Supported {
		t.Error("temperature должен поддерживаться")
	}
	if m["tools"].Supported {
		t.Error("tools не должен поддерживаться")
	}
	if !m["custom_opt"].Supported {
		t.Error("provider-specific параметр должен сохраниться")
	}
	if !m["system_prompt"].Supported {
		t.Error("system_prompt поддерживается по умолчанию")
	}
}

func TestWarnings(t *testing.T) {
	set := providers.ParamSet{Params: []providers.ParamInfo{
		{Name: "temperature", Supported: false},
		{Name: "max_tokens", Supported: true},
	}}
	w := Warnings(set, 0.5, 0, false, "", false)
	if len(w) != 1 {
		t.Fatalf("ожидалось 1 предупреждение, got %d: %v", len(w), w)
	}
}
