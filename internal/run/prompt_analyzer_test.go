package run

import (
	"context"
	"errors"
	"testing"

	"multis-go/internal/providers"
	"multis-go/internal/store"
)

type stubDecisionProvider struct {
	result providers.DecisionResult
	err    error
	calls  int
	model  string
}

func (s *stubDecisionProvider) ID() string {
	return "ollama"
}
func (s *stubDecisionProvider) ListModels(context.Context) ([]providers.ModelInfo, error) {
	return nil, nil
}
func (s *stubDecisionProvider) SupportedParams(context.Context, string) (providers.ParamSet, error) {
	return providers.ParamSet{}, nil
}
func (s *stubDecisionProvider) Chat(context.Context, providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	return nil, nil
}
func (s *stubDecisionProvider) Decide(_ context.Context, req providers.DecisionRequest) (providers.DecisionResult, error) {
	s.calls++
	s.model = req.Model
	return s.result, s.err
}

func TestDetectShellCommandUsesHelperModel(t *testing.T) {
	stub := &stubDecisionProvider{
		result: providers.DecisionResult{
			Choice:        "command",
			Confidence:    0.95,
			Probabilities: map[string]float64{"command": 0.95, "chat": 0.05},
		},
	}
	m := NewManager(nil, func(id string) (providers.Provider, error) {
		if id != "ollama" {
			return nil, errors.New("unexpected provider")
		}
		return stub, nil
	})
	settings := store.Settings{
		HelperModels: store.HelperModels{
			Decision: store.HelperModel{Provider: "ollama", Model: "clef:latest"},
		},
	}

	got := m.detectShellCommand(context.Background(), "s1", settings, "  ls -la ")
	if got != "ls -la" {
		t.Fatalf("got %q, want %q", got, "ls -la")
	}
	if stub.calls != 1 || stub.model != "clef:latest" {
		t.Fatalf("unexpected stub call: calls=%d model=%q", stub.calls, stub.model)
	}
}

func TestDetectShellCommandSkippedWhenDisabledOrUnconfigured(t *testing.T) {
	stub := &stubDecisionProvider{}
	m := NewManager(nil, func(string) (providers.Provider, error) {
		return stub, nil
	})
	off := false
	disabled := store.Settings{
		HelperModels: store.HelperModels{
			Decision: store.HelperModel{Provider: "ollama", Model: "clef:latest"},
		},
		Helpers: store.Helpers{PromptAnalyzerEnabled: &off},
	}
	if got := m.detectShellCommand(context.Background(), "s1", disabled, "ls"); got != "" {
		t.Fatalf("expected empty when disabled, got %q", got)
	}
	if got := m.detectShellCommand(context.Background(), "s1", store.Settings{}, "ls"); got != "" {
		t.Fatalf("expected empty when unconfigured, got %q", got)
	}
	if stub.calls != 0 {
		t.Fatalf("expected 0 provider calls, got %d", stub.calls)
	}
}

func TestDetectShellCommandFallbackOnProviderError(t *testing.T) {
	stub := &stubDecisionProvider{err: errors.New("boom")}
	m := NewManager(nil, func(string) (providers.Provider, error) {
		return stub, nil
	})
	settings := store.Settings{
		HelperModels: store.HelperModels{
			Decision: store.HelperModel{Provider: "ollama", Model: "clef:latest"},
		},
	}
	if got := m.detectShellCommand(context.Background(), "s1", settings, "ls"); got != "" {
		t.Fatalf("expected empty on error, got %q", got)
	}
}
