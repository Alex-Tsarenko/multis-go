package run

import (
	"context"
	"log"
	"strings"
	"time"

	"multis-go/internal/providers"
	"multis-go/internal/store"
)

const sessionTitleTimeout = 30 * time.Second

// generateSessionTitle вычисляет короткое имя сессии по первому сообщению
// пользователя через глобальную вспомогательную text LLM (settings.helper_models.text)
// и сохраняет его в сессию, если имя ещё не задано.
func (m *Manager) generateSessionTitle(sessionID string, settings store.Settings, prompt string) {
	hm := settings.HelperModels.Text
	if !hm.Configured() {
		log.Printf("[run] session title session=%s skipped reason=not_configured", sessionID)
		return
	}
	pvdr, err := m.providerFactory(hm.Provider)
	if err != nil {
		log.Printf("[run] session title session=%s provider=%s model=%s error=%q", sessionID, hm.Provider, hm.Model, err)
		return
	}
	req := providers.ChatRequest{
		Model: hm.Model,
		SystemPrompt: "Generate a very short title (3-5 words max) summarizing the user's message. " +
			"Use the same language as the user's message. " +
			"Reply with the title only, without quotes, prefixes, or trailing punctuation.",
		Messages: []providers.Message{
			{Role: "user", Content: strings.TrimSpace(prompt)},
		},
	}
	if hm.Temperature != nil {
		req.Temperature = *hm.Temperature
	}
	if hm.MaxTokens != nil {
		req.MaxTokens = *hm.MaxTokens
	} else {
		req.MaxTokens = 32
	}

	ctx, cancel := context.WithTimeout(context.Background(), sessionTitleTimeout)
	defer cancel()
	started := time.Now()
	ch, err := pvdr.Chat(ctx, req)
	if err != nil {
		log.Printf("[run] session title session=%s provider=%s model=%s error=%q elapsed=%s", sessionID, hm.Provider, hm.Model, err, time.Since(started).Round(time.Millisecond))
		return
	}
	var b strings.Builder
	for ev := range ch {
		if ev.Type == "error" {
			log.Printf("[run] session title session=%s provider=%s model=%s error=%q elapsed=%s", sessionID, hm.Provider, hm.Model, ev.Err, time.Since(started).Round(time.Millisecond))
			return
		}
		if ev.Type == "text" {
			b.WriteString(ev.Text)
		}
	}
	title := cleanSessionTitle(b.String())
	if title == "" {
		log.Printf("[run] session title session=%s provider=%s model=%s skipped reason=empty_response", sessionID, hm.Provider, hm.Model)
		return
	}

	latest, err := m.store.LoadSession(sessionID)
	if err != nil {
		log.Printf("[run] session title session=%s load error=%q", sessionID, err)
		return
	}
	if latest.Title != "" {
		return
	}
	latest.Title = title
	if err := m.store.SaveSession(latest); err != nil {
		log.Printf("[run] session title session=%s save error=%q", sessionID, err)
		return
	}
	log.Printf("[run] session title session=%s provider=%s model=%s title=%q elapsed=%s", sessionID, hm.Provider, hm.Model, title, time.Since(started).Round(time.Millisecond))
	m.emit(sessionID, Event{Type: "status", Content: "title_updated"})
}

func cleanSessionTitle(raw string) string {
	title := strings.TrimSpace(raw)
	if i := strings.IndexByte(title, '\n'); i >= 0 {
		title = strings.TrimSpace(title[:i])
	}
	title = strings.Trim(title, `"'«»„“`)
	title = strings.TrimRight(title, ".!?;:")
	title = strings.TrimSpace(title)
	runes := []rune(title)
	if len(runes) > 60 {
		title = strings.TrimSpace(string(runes[:60]))
	}
	return title
}
