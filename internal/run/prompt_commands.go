package run

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"multis-go/internal/providers"
	"multis-go/internal/serverlog"
	"multis-go/internal/store"
	"multis-go/internal/workspace"
)

// promptAnalyzerTimeout — лимит на ответ вспомогательного агента,
// чтобы анализ prompt-а не задерживал запуск ReAct-цикла.
const promptAnalyzerTimeout = 60 * time.Second
const promptAnalyzerMinCommandProbability = 0.8

// slashHelp — текст команды /help.
const slashHelp = `Доступные команды:
/help — показать этот список
/clear — очистить историю сообщений сессии
/stop — остановить текущий запуск сессии
/clearlog — очистить лог-файл сервера
/<команда> — выполнить shell-команду напрямую, например /ls -la`

// interfaceCommandNames — slash-команды, обрабатываемые интерфейсом
// без обращения к LLM. Прочие prompt-ы с '/' в начале считаются
// явными shell-командами (см. isShellCommandPrompt).
var interfaceCommandNames = map[string]bool{
	"help":     true,
	"clear":    true,
	"clearlog": true,
	"stop":     true,
}

func isInterfaceCommandName(name string) bool {
	return interfaceCommandNames[name]
}

// isShellCommandPrompt — prompt вида "/<команда>": первый символ '/',
// далее не пустая shell-команда. "//" не считается командой.
func isShellCommandPrompt(prompt string) bool {
	t := strings.TrimSpace(prompt)
	if !strings.HasPrefix(t, "/") || strings.HasPrefix(t, "//") {
		return false
	}
	return strings.TrimSpace(strings.TrimPrefix(t, "/")) != ""
}

// parseSlashCommand выделяет имя slash-команды из prompt-а.
// Возвращает пустое имя, если prompt не является slash-командой.
func parseSlashCommand(prompt string) (name, rest string) {
	t := strings.TrimSpace(prompt)
	if !strings.HasPrefix(t, "/") || strings.HasPrefix(t, "//") {
		return "", ""
	}
	fields := strings.Fields(t)
	if len(fields) == 0 {
		return "", ""
	}
	name = strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	if name == "" {
		return "", ""
	}
	return name, strings.TrimSpace(strings.TrimPrefix(t, fields[0]))
}

// runInterfaceCommand обрабатывает slash-команду без обращения к LLM.
// Пользовательское сообщение уже добавлено в sess.Messages вызывающим кодом.
func (m *Manager) runInterfaceCommand(ctx context.Context, sessionID string, sess *store.Session, name, rest string) {
	switch name {
	case "help":
		m.finishCommand(sessionID, sess, slashHelp)
	case "clear":
		// Удаляем старую историю, сохраняя саму команду очистки.
		clearMessage := ""
		if len(sess.Messages) > 0 {
			clearMessage = sess.Messages[len(sess.Messages)-1].Content
		}
		sess.Messages = nil
		if clearMessage != "" {
			sess.Messages = append(sess.Messages, store.HistoryMessage{Role: "user", Content: clearMessage})
		}
		m.saveSession(*sess)
		m.drainEvents(sessionID)
		m.finishCommand(sessionID, sess, "Предыдущая история сообщений очищена")
	case "clearlog":
		serverlog.Clear()
		m.finishCommand(sessionID, sess, "Лог-файл сервера очищен")
	case "stop":
		// Отменяем контекст запуска: отложенная функция в runLoop
		// переведёт сессию в stopped и сохранит маркер в историю.
		m.Stop(sessionID)
	default:
		m.finishCommand(sessionID, sess, fmt.Sprintf("Неизвестная команда %q.\n%s", "/"+name, slashHelp))
	}
}

// finishCommand завершает запуск ответом команды: событие final,
// статус done и assistant-сообщение в истории.
func (m *Manager) finishCommand(sessionID string, sess *store.Session, reply string) {
	m.emit(sessionID, Event{Type: "final", Content: reply})
	m.setStatus(sessionID, StatusDone)
	m.saveAssistant(sess, reply, "ok")
}

// detectShellCommand проверяет prompt через Decision-модель из
// settings.helper_templates.prompt_analyzer. Возвращает исходный prompt,
// если он является командой для прямого запуска.
func (m *Manager) detectShellCommand(ctx context.Context, sessionID string, settings store.Settings, prompt string) string {
	log.Printf("[run] prompt analyzer session=%s prompt=%q", sessionID, truncate(strings.TrimSpace(prompt), 200))
	templateID := settings.HelperTemplates.PromptAnalyzer
	if templateID == "" {
		log.Printf("[run] prompt analyzer session=%s skipped reason=not_configured", sessionID)
		return ""
	}
	if !settings.HelperTemplates.PromptAnalyzerOn() {
		log.Printf("[run] prompt analyzer session=%s skipped reason=disabled", sessionID)
		return ""
	}
	template, err := m.store.GetSessionTemplate(templateID)
	if err != nil {
		log.Printf("[run] prompt analyzer session=%s template=%s error=%q", sessionID, templateID, err)
		return ""
	}
	pvdr, err := m.providerFactory(template.Provider)
	if err != nil {
		log.Printf("[run] prompt analyzer session=%s provider=%s model=%s error=%q", sessionID, template.Provider, template.Model, err)
		return ""
	}
	decisionProvider, ok := pvdr.(providers.DecisionProvider)
	if !ok {
		log.Printf("[run] prompt analyzer session=%s provider=%s model=%s error=decision_api_unsupported", sessionID, template.Provider, template.Model)
		return ""
	}
	actx, cancel := context.WithTimeout(ctx, promptAnalyzerTimeout)
	defer cancel()
	started := time.Now()
	result, err := decisionProvider.Decide(actx, providers.DecisionRequest{
		Model:    template.Model,
		State:    strings.TrimSpace(prompt),
		Question: "Is the entire message itself a shell command that the user wants to run exactly as written? Choose command only when the message is directly executable shell text. Choose chat for questions, explanations, or natural-language requests that would need to be translated into a command.",
		Choices: map[string]string{
			"command": "The entire message is a shell command written directly by the user, such as ls or git status, to run exactly as written.",
			"chat":    "The message is a question, explanation request, or natural-language task rather than a directly written shell command.",
		},
	})
	if err != nil {
		log.Printf("[run] prompt analyzer session=%s provider=%s model=%s error=%q elapsed=%s", sessionID, template.Provider, template.Model, err, time.Since(started).Round(time.Millisecond))
		return ""
	}
	decision := result.Choice
	if isConfidentCommandChoice(result) {
		log.Printf("[run] prompt analyzer session=%s provider=%s model=%s decision=command confidence=%.3f probabilities=%s elapsed=%s", sessionID, template.Provider, template.Model, result.Confidence, formatProbabilities(result.Probabilities), time.Since(started).Round(time.Millisecond))
		return strings.TrimSpace(prompt)
	}
	if decision == "command" {
		decision = "low_confidence"
	} else if decision != "chat" {
		decision = fmt.Sprintf("invalid:%s", result.Choice)
	}
	log.Printf("[run] prompt analyzer session=%s provider=%s model=%s decision=%s confidence=%.3f probabilities=%s elapsed=%s", sessionID, template.Provider, template.Model, decision, result.Confidence, formatProbabilities(result.Probabilities), time.Since(started).Round(time.Millisecond))
	return ""
}

// isConfidentCommandChoice проверяет, достаточно ли высока вероятность варианта
// "command" для прямого запуска. Если провайдер не вернул probabilities,
// используется запасная проверка по result.Confidence.
func isConfidentCommandChoice(result providers.DecisionResult) bool {
	if result.Choice != "command" {
		return false
	}
	if len(result.Probabilities) > 0 {
		return result.Probabilities["command"] >= promptAnalyzerMinCommandProbability
	}
	return result.Confidence >= promptAnalyzerMinCommandProbability
}

// formatProbabilities форматирует карту вероятностей как "a=0.50 b=0.50"
// в отсортированном по ключу порядке для стабильных логов.
func formatProbabilities(probs map[string]float64) string {
	keys := make([]string, 0, len(probs))
	for k := range probs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%.3f", k, probs[k]))
	}
	return strings.Join(parts, " ")
}

// runDirectCommand выполняет shell-команду от имени пользователя без
// ReAct-цикла и сохраняет полный результат как tool-сообщение.
func (m *Manager) runDirectCommand(ctx context.Context, sessionID string, sess *store.Session, ws *workspace.Workspace, command string) {
	args, _ := json.Marshal(map[string]string{"command": command})
	tc := providers.ToolCall{ID: "call_direct_0", Name: "run_command", Arguments: string(args)}
	sess.Messages = append(sess.Messages, store.HistoryMessage{
		Role:      "assistant",
		ToolCalls: []providers.ToolCall{tc},
		Status:    "command",
	})
	m.saveSession(*sess)
	m.emit(sessionID, Event{Type: "tool_call", Content: fmt.Sprintf("%s(%s)", tc.Name, tc.Arguments), Data: tc})

	output, isErr := m.executeToolCall(ctx, sessionID, ws, tc)
	m.emit(sessionID, Event{Type: "tool_result", Content: fmt.Sprintf("%s → %s", tc.Name, firstLine(output)), Data: map[string]any{"output": truncate(output, 2000), "error": isErr}})
	sess.Messages = append(sess.Messages, store.HistoryMessage{
		Role:       "tool",
		Content:    output,
		Name:       tc.Name,
		ToolCallID: tc.ID,
		Status:     map[bool]string{true: "error", false: "ok"}[isErr],
	})
	m.saveSession(*sess)

	if ctx.Err() != nil {
		return
	}
	m.emit(sessionID, Event{Type: "final", Content: output})
	if isErr {
		m.setStatus(sessionID, StatusError)
		return
	}
	m.setStatus(sessionID, StatusDone)
}
