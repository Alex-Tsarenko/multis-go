package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSettingsMigratesLegacyHelperTemplates(t *testing.T) {
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := st.UpsertSessionTemplate(SessionTemplate{
		ID:       "tpl-decision",
		Name:     "Decision",
		Provider: "ollama",
		Model:    "clef:latest",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("UpsertSessionTemplate: %v", err)
	}
	raw := `{
		"workspace": "/tmp",
		"helper_templates": {
			"prompt_analyzer": "tpl-decision",
			"prompt_analyzer_enabled": false
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0o600); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}

	got, err := st.LoadSettings()
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if got.HelperModels.Decision.Provider != "ollama" || got.HelperModels.Decision.Model != "clef:latest" {
		t.Fatalf("unexpected migrated decision model: %+v", got.HelperModels.Decision)
	}
	if got.Helpers.PromptAnalyzerOn() {
		t.Fatalf("expected prompt_analyzer_enabled=false after migration")
	}
	if got.MaxRunSteps != DefaultSettings().MaxRunSteps {
		t.Fatalf("expected default max_run_steps, got %d", got.MaxRunSteps)
	}
}

func TestLoadSettingsPrefersNewFormatOverLegacy(t *testing.T) {
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := st.UpsertSessionTemplate(SessionTemplate{
		ID:       "tpl-old",
		Provider: "ollama",
		Model:    "old-model",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("UpsertSessionTemplate: %v", err)
	}
	raw := `{
		"helper_models": {
			"decision": { "provider": "ollama", "model": "new-decision" },
			"text": { "provider": "openai", "model": "gpt-mini", "temperature": 0.2, "max_tokens": 256 }
		},
		"helpers": { "prompt_analyzer_enabled": true },
		"helper_templates": {
			"prompt_analyzer": "tpl-old",
			"prompt_analyzer_enabled": false
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0o600); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}

	got, err := st.LoadSettings()
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if got.HelperModels.Decision.Model != "new-decision" {
		t.Fatalf("expected new decision model, got %q", got.HelperModels.Decision.Model)
	}
	if got.HelperModels.Text.Provider != "openai" || got.HelperModels.Text.Model != "gpt-mini" {
		t.Fatalf("unexpected text model: %+v", got.HelperModels.Text)
	}
	if got.HelperModels.Text.Temperature == nil || *got.HelperModels.Text.Temperature != 0.2 {
		t.Fatalf("unexpected text temperature: %v", got.HelperModels.Text.Temperature)
	}
	if got.HelperModels.Text.MaxTokens == nil || *got.HelperModels.Text.MaxTokens != 256 {
		t.Fatalf("unexpected text max_tokens: %v", got.HelperModels.Text.MaxTokens)
	}
	if !got.Helpers.PromptAnalyzerOn() {
		t.Fatalf("expected prompt_analyzer_enabled=true")
	}
}

func TestDefaultHelpersPromptAnalyzerOn(t *testing.T) {
	if !(Helpers{}).PromptAnalyzerOn() {
		t.Fatalf("expected PromptAnalyzerOn() to default to true")
	}
}
