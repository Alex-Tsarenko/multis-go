// Package run — ReAct-цикл AI-сессии.
package run

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"multis-go/internal/providers"
	"multis-go/internal/store"
	"multis-go/internal/tools"
	"multis-go/internal/workspace"
)

// Status — состояние AI-сессии.
type Status string

const (
	StatusIdle        Status = "idle"
	StatusRunning     Status = "running"
	StatusWaitConfirm Status = "waiting_confirm"
	StatusDone        Status = "done"
	StatusError       Status = "error"
	StatusStopped     Status = "stopped"
)

// Event — событие запуска для SSE и истории.
type Event struct {
	Type    string `json:"type"` // status|text|tool_call|tool_result|confirmation|final|error
	Content string `json:"content,omitempty"`
	Data    any    `json:"data,omitempty"`
	TS      string `json:"ts"`
}

// PendingConfirmation — ожидающее подтверждение действие.
type PendingConfirmation struct {
	ToolCall providers.ToolCall `json:"tool_call"`
	Reason   string             `json:"reason"`
}

// ProviderFactory создаёт провайдера по ID (с учётом ключей).
type ProviderFactory func(providerID string) (providers.Provider, error)

type runtime struct {
	mu      sync.Mutex
	status  Status
	cancel  context.CancelFunc
	pending *PendingConfirmation
	confirm chan bool
	events  []Event // события текущего запуска (для истории)
	usage   *providers.TokenUsage
}

// Manager управляет ReAct-циклами всех сессий.
type Manager struct {
	store           *store.Store
	registry        *tools.Registry
	providerFactory ProviderFactory
	mu              sync.Mutex
	runtimes        map[string]*runtime
	subscribers     map[string]map[chan Event]struct{}
}

// NewManager создаёт менеджер запусков.
func NewManager(st *store.Store, pf ProviderFactory) *Manager {
	return &Manager{
		store:           st,
		registry:        tools.NewRegistry(),
		providerFactory: pf,
		runtimes:        map[string]*runtime{},
		subscribers:     map[string]map[chan Event]struct{}{},
	}
}

func (m *Manager) runtime(sessionID string) *runtime {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.runtimes[sessionID]; ok {
		return r
	}
	r := &runtime{status: StatusIdle}
	m.runtimes[sessionID] = r
	return r
}

// Status возвращает состояние сессии.
func (m *Manager) Status(sessionID string) Status {
	r := m.runtime(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

// Subscribe подписывает на события сессии. Возвращает канал и функцию отписки.
func (m *Manager) Subscribe(sessionID string) (<-chan Event, func()) {
	ch := make(chan Event, 256)
	m.mu.Lock()
	if m.subscribers[sessionID] == nil {
		m.subscribers[sessionID] = map[chan Event]struct{}{}
	}
	m.subscribers[sessionID][ch] = struct{}{}
	m.mu.Unlock()
	return ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		// Закрываем канал только если он ещё подписан — Remove мог
		// уже закрыть и удалить его (идемпотентная отписка).
		if subs, ok := m.subscribers[sessionID]; ok {
			if _, exists := subs[ch]; exists {
				delete(subs, ch)
				close(ch)
			}
		}
	}
}

func (m *Manager) emit(sessionID string, ev Event) {
	ev.TS = time.Now().Format(time.RFC3339)
	r := m.runtime(sessionID)
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
	m.mu.Lock()
	for ch := range m.subscribers[sessionID] {
		select {
		case ch <- ev:
		default: // медленный подписчик — пропускаем
		}
	}
	m.mu.Unlock()
}

// Submit отправляет prompt пользователя и запускает ReAct-цикл.
// Цикл не привязан к HTTP-запросу — живёт до завершения или Stop.
func (m *Manager) Submit(sessionID, content string) error {
	sess, err := m.store.LoadSession(sessionID)
	if err != nil {
		return fmt.Errorf("сессия не найдена: %w", err)
	}
	template, err := m.store.GetSessionTemplate(sess.SessionTemplateID)
	if err != nil {
		return fmt.Errorf("шаблон не найден: %w", err)
	}
	r := m.runtime(sessionID)
	r.mu.Lock()
	if r.status == StatusRunning || r.status == StatusWaitConfirm {
		r.mu.Unlock()
		return fmt.Errorf("сессия уже выполняется")
	}
	r.events = nil
	r.usage = nil
	r.status = StatusRunning
	r.mu.Unlock()

	m.emit(sessionID, Event{Type: "status", Content: "running"})

	runCtx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.cancel = cancel
	r.mu.Unlock()

	go m.runLoop(runCtx, sessionID, sess, content, template)
	return nil
}

// Stop прерывает выполнение сессии.
func (m *Manager) Stop(sessionID string) {
	r := m.runtime(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		r.cancel()
	}
	if r.confirm != nil {
		select {
		case r.confirm <- false:
		default:
		}
	}
}

// Remove останавливает сессию и удаляет её состояние (при удалении сессии).
func (m *Manager) Remove(sessionID string) {
	m.Stop(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.runtimes, sessionID)
	for ch := range m.subscribers[sessionID] {
		close(ch)
		delete(m.subscribers[sessionID], ch)
	}
	delete(m.subscribers, sessionID)
}

// Confirm отвечает на ожидающее подтверждение.
func (m *Manager) Confirm(sessionID string, approved bool) error {
	r := m.runtime(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status != StatusWaitConfirm || r.confirm == nil {
		return fmt.Errorf("нет ожидающего подтверждения")
	}
	select {
	case r.confirm <- approved:
	default:
		return fmt.Errorf("подтверждение уже обработано")
	}
	return nil
}

// Pending возвращает ожидающее подтверждение (для UI при переподключении).
func (m *Manager) Pending(sessionID string) *PendingConfirmation {
	r := m.runtime(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pending
}

// Usage возвращает последние счётчики токенов провайдера (для UI при переподключении).
func (m *Manager) Usage(sessionID string) *providers.TokenUsage {
	r := m.runtime(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.usage
}

func (m *Manager) setStatus(sessionID string, s Status) {
	r := m.runtime(sessionID)
	r.mu.Lock()
	r.status = s
	r.mu.Unlock()
	m.emit(sessionID, Event{Type: "status", Content: string(s)})
}

func (m *Manager) drainEvents(sessionID string) []Event {
	r := m.runtime(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	events := append([]Event(nil), r.events...)
	r.events = nil
	return events
}

// saveSession сохраняет сессию, если она ещё существует
// (защита от воскрешения файла после удаления сессии).
func (m *Manager) saveSession(sess store.Session) {
	existing, err := m.store.LoadSession(sess.ID)
	if err != nil {
		return
	}
	if sess.Title == "" && existing.Title != "" {
		sess.Title = existing.Title
	}
	_ = m.store.SaveSession(sess)
}

// saveAssistant добавляет assistant-сообщение с событиями запуска в историю.
func (m *Manager) saveAssistant(sess *store.Session, content, status string) {
	runEvents := make([]store.RunEvent, 0)
	for _, e := range m.drainEvents(sess.ID) {
		runEvents = append(runEvents, store.RunEvent{Type: e.Type, Content: e.Content, TS: e.TS})
	}
	sess.Messages = append(sess.Messages, store.HistoryMessage{
		Role:    "assistant",
		Content: content,
		Events:  runEvents,
		Status:  status,
	})
	m.saveSession(*sess)
}

func (m *Manager) failRun(sessionID string, sess store.Session, err error) {
	m.emit(sessionID, Event{Type: "error", Content: err.Error()})
	m.setStatus(sessionID, StatusError)
	m.saveAssistant(&sess, "", "error")
}

// runLoop обрабатывает prompt и сохраняет его перед классификацией и выполнением.
func (m *Manager) runLoop(ctx context.Context, sessionID string, sess store.Session, prompt string, template store.SessionTemplate) {
	sess.Messages = append(sess.Messages, store.HistoryMessage{Role: "user", Content: prompt})
	m.saveSession(sess)

	settings, _ := m.store.LoadSettings()
	slashName, slashRest := parseSlashCommand(prompt)
	command := ""
	route := "react"
	switch {
	case isInterfaceCommandName(slashName):
		route = "slash:" + slashName
	default:
		command = m.detectShellCommand(ctx, sessionID, settings, prompt)
		if command != "" {
			route = "command"
		}
	}
	log.Printf("[run] run session=%s route=%s prompt=%q", sessionID, route, truncate(strings.TrimSpace(prompt), 200))

	ws, err := workspace.New(sess.Workspace)
	if err != nil {
		if command != "" {
			m.failRun(sessionID, sess, err)
			return
		}
		m.failRun(sessionID, sess, err)
		return
	}
	defer func() {
		if ctx.Err() != nil {
			m.setStatus(sessionID, StatusStopped)
			m.saveAssistant(&sess, "", "stopped")
		}
	}()

	if isInterfaceCommandName(slashName) {
		m.runInterfaceCommand(ctx, sessionID, &sess, slashName, slashRest)
		return
	}
	if sess.Title == "" {
		go m.generateSessionTitle(sessionID, settings, prompt)
	}
	if command != "" {
		m.runDirectCommand(ctx, sessionID, &sess, ws, command)
		return
	}
	pvdr, err := m.providerFactory(template.Provider)
	if err != nil {
		m.failRun(sessionID, sess, fmt.Errorf("провайдер %s: %w", template.Provider, err))
		return
	}

	maxSteps := settings.MaxRunSteps
	if maxSteps <= 0 {
		maxSteps = 20
	}

	var toolSpecs []providers.ToolSpec
	toolChoice := template.Params.ToolChoice
	useNativeTools := false
	if template.Params.Tools {
		// Проверяем, поддерживает ли модель нативный tool calling.
		// Если нет — работаем через JSON-протокол (fallback).
		useNativeTools = m.supportsNativeTools(ctx, pvdr, template.Model)
		if useNativeTools {
			toolSpecs = m.registry.Specs()
			if toolChoice == "" {
				toolChoice = "auto"
			}
		}
	} else {
		toolChoice = "none"
	}

	baseMessages := m.toProviderMessages(&sess, template, useNativeTools)
	// JSON-fallback: модель без нативного tool calling получает
	// инструменты через системную инструкцию с JSON-протоколом.
	if template.Params.Tools && !useNativeTools {
		baseMessages = append([]providers.Message{{
			Role:    "system",
			Content: jsonProtocolInstruction(m.registry.Specs()),
		}}, baseMessages...)
	}

	for step := 0; step < maxSteps; step++ {
		if ctx.Err() != nil {
			return
		}

		req := providers.ChatRequest{
			Model:           template.Model,
			Messages:        baseMessages,
			SystemPrompt:    template.Params.SystemPrompt,
			Temperature:     template.Params.Temperature,
			MaxTokens:       template.Params.MaxTokens,
			Tools:           toolSpecs,
			ToolChoice:      toolChoice,
			ProviderOptions: template.Params.ProviderOptions,
		}

		stream, err := pvdr.Chat(ctx, req)
		if err != nil {
			m.failRun(sessionID, sess, fmt.Errorf("ошибка провайдера: %w", err))
			return
		}

		var textBuf strings.Builder
		var toolCalls []providers.ToolCall
		streamErr := ""
		for ev := range stream {
			switch ev.Type {
			case "text":
				textBuf.WriteString(ev.Text)
				m.emit(sessionID, Event{Type: "text", Content: ev.Text})
			case "tool_call":
				toolCalls = append(toolCalls, ev.ToolCalls...)
			case "error":
				streamErr = ev.Err
			case "usage":
				if ev.Usage != nil {
					r := m.runtime(sessionID)
					r.mu.Lock()
					r.usage = ev.Usage
					r.mu.Unlock()
					m.emit(sessionID, Event{Type: "usage", Data: ev.Usage})
				}
			}
			if ctx.Err() != nil {
				return
			}
		}
		if streamErr != "" {
			m.failRun(sessionID, sess, fmt.Errorf("ошибка провайдера: %s", streamErr))
			return
		}
		assistantText := textBuf.String()

		// JSON-fallback: модель без нативного tool calling отвечает JSON-блоком.
		if !useNativeTools && len(toolCalls) == 0 {
			if calls, rest := parseJSONToolCalls(assistantText); len(calls) > 0 {
				toolCalls = calls
				assistantText = rest
			}
		}

		if len(toolCalls) == 0 {
			m.emit(sessionID, Event{Type: "final", Content: assistantText})
			m.setStatus(sessionID, StatusDone)
			m.saveAssistant(&sess, assistantText, "ok")
			return
		}

		// Assistant-шаг с tool_calls — в рабочую историю и в сессию.
		// В JSON-fallback режиме tool_calls не передаём провайдеру —
		// протокол работает через текст.
		var msgToolCalls []providers.ToolCall
		if useNativeTools {
			msgToolCalls = toolCalls
		}
		baseMessages = append(baseMessages, providers.Message{
			Role:      "assistant",
			Content:   assistantText,
			ToolCalls: msgToolCalls,
		})
		sess.Messages = append(sess.Messages, store.HistoryMessage{
			Role:      "assistant",
			Content:   assistantText,
			ToolCalls: toolCalls,
			Status:    "step",
		})
		m.saveSession(sess)

		for _, tc := range toolCalls {
			if ctx.Err() != nil {
				return
			}
			m.emit(sessionID, Event{Type: "tool_call", Content: fmt.Sprintf("%s(%s)", tc.Name, tc.Arguments), Data: tc})

			output, isErr := m.executeToolCall(ctx, sessionID, ws, tc)
			m.emit(sessionID, Event{Type: "tool_result", Content: fmt.Sprintf("%s → %s", tc.Name, firstLine(output)), Data: map[string]any{"output": truncate(output, 2000), "error": isErr}})

			if useNativeTools {
				baseMessages = append(baseMessages, providers.Message{
					Role: "tool", Content: output, Name: tc.Name, ToolCallID: tc.ID,
				})
			} else {
				// В JSON-fallback режиме результат передаём как user-сообщение.
				baseMessages = append(baseMessages, providers.Message{
					Role:    "user",
					Content: fmt.Sprintf("[Результат инструмента %s]\n%s", tc.Name, output),
				})
			}
			sess.Messages = append(sess.Messages, store.HistoryMessage{
				Role:       "tool",
				Content:    output,
				Name:       tc.Name,
				ToolCallID: tc.ID,
				Status:     map[bool]string{true: "error", false: "ok"}[isErr],
			})
			m.saveSession(sess)
		}
	}

	m.emit(sessionID, Event{Type: "error", Content: fmt.Sprintf("достигнут лимит шагов (%d)", maxSteps)})
	m.setStatus(sessionID, StatusError)
	m.saveAssistant(&sess, "", "error")
}

// executeToolCall классифицирует, при необходимости запрашивает подтверждение
// и выполняет инструмент.
func (m *Manager) executeToolCall(ctx context.Context, sessionID string, ws *workspace.Workspace, tc providers.ToolCall) (string, bool) {
	if tools.ClassifyToolCall(tc.Name, tc.Arguments) == tools.Dangerous {
		approved := m.requestConfirmation(ctx, sessionID, tc)
		if !approved {
			return "Действие отклонено пользователем", true
		}
	}
	tool, ok := m.registry.Get(tc.Name)
	if !ok {
		return fmt.Sprintf("Неизвестный инструмент: %s", tc.Name), true
	}
	output, err := tool.Execute(ctx, ws, tc.Arguments)
	if err != nil {
		if output != "" {
			return fmt.Sprintf("%v\n%s", err, output), true
		}
		return fmt.Sprintf("Ошибка выполнения: %v", err), true
	}
	return output, false
}

// requestConfirmation приостанавливает цикл до ответа пользователя или отмены.
func (m *Manager) requestConfirmation(ctx context.Context, sessionID string, tc providers.ToolCall) bool {
	r := m.runtime(sessionID)
	pending := &PendingConfirmation{
		ToolCall: tc,
		Reason:   "Команда может выйти за пределы рабочей области или выполнить потенциально опасную операцию",
	}
	ch := make(chan bool, 1)
	r.mu.Lock()
	r.status = StatusWaitConfirm
	r.pending = pending
	r.confirm = ch
	r.mu.Unlock()

	m.emit(sessionID, Event{Type: "confirmation", Content: fmt.Sprintf("Подтвердите действие: %s(%s)", tc.Name, tc.Arguments), Data: pending})

	select {
	case approved := <-ch:
		r.mu.Lock()
		r.pending = nil
		r.confirm = nil
		r.status = StatusRunning
		r.mu.Unlock()
		m.emit(sessionID, Event{Type: "status", Content: "running"})
		return approved
	case <-ctx.Done():
		r.mu.Lock()
		r.pending = nil
		r.confirm = nil
		r.status = StatusRunning
		r.mu.Unlock()
		return false
	}
}

// supportsNativeTools проверяет поддержку tool calling у модели.
// При ошибке запроса считаем, что поддержка есть (адаптер сам обработает).
func (m *Manager) supportsNativeTools(ctx context.Context, pvdr providers.Provider, model string) bool {
	set, err := pvdr.SupportedParams(ctx, model)
	if err != nil {
		return true
	}
	for _, p := range set.Params {
		if p.Name == "tools" {
			return p.Supported
		}
	}
	return true
}

// jsonProtocolInstruction — инструкция JSON-протокола для fallback-режима.
func jsonProtocolInstruction(specs []providers.ToolSpec) string {
	var b strings.Builder
	b.WriteString("You have access to tools but MUST NOT use native tool calling. " +
		"To call a tool, output ONLY a JSON object (optionally inside ```json fences) with this exact shape:\n" +
		`{"tool_calls":[{"name":"<tool_name>","arguments":{<args object>}}]}` +
		"\nAvailable tools:\n")
	for _, t := range specs {
		fmt.Fprintf(&b, "- %s: %s\n  parameters: %s\n", t.Name, t.Description, t.Parameters)
	}
	b.WriteString("If no tool is needed, answer normally without JSON. You may write reasoning text before the JSON block.")
	return b.String()
}

// parseJSONToolCalls извлекает tool_calls из ответа модели в JSON-протоколе.
// Возвращает найденные вызовы и текст ответа без JSON-блока.
func parseJSONToolCalls(text string) ([]providers.ToolCall, string) {
	// Кандидаты: содержимое ```json fenced-блока или весь текст.
	candidates := []string{text}
	if i := strings.Index(text, "```"); i >= 0 {
		rest := text[i+3:]
		if j := strings.Index(rest, "```"); j >= 0 {
			candidates = append([]string{rest[:j]}, candidates...)
		}
	}
	for _, cand := range candidates {
		trimmed := strings.TrimSpace(cand)
		// Ищем JSON-объект с "tool_calls".
		start := strings.Index(trimmed, "{")
		end := strings.LastIndex(trimmed, "}")
		if start < 0 || end <= start {
			continue
		}
		var parsed struct {
			ToolCalls []struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"tool_calls"`
		}
		if err := json.Unmarshal([]byte(trimmed[start:end+1]), &parsed); err != nil || len(parsed.ToolCalls) == 0 {
			continue
		}
		var calls []providers.ToolCall
		for i, tc := range parsed.ToolCalls {
			args, _ := json.Marshal(tc.Arguments)
			calls = append(calls, providers.ToolCall{
				ID:        fmt.Sprintf("call_json_%d", i),
				Name:      tc.Name,
				Arguments: string(args),
			})
		}
		// Убираем JSON-блок из текста — остаток считается рассуждением.
		rest := strings.Replace(text, trimmed[start:end+1], "", 1)
		rest = strings.ReplaceAll(rest, "```json", "")
		rest = strings.ReplaceAll(rest, "```", "")
		return calls, strings.TrimSpace(rest)
	}
	return nil, text
}

// toProviderMessages конвертирует историю сессии в сообщения для провайдера.
// В JSON-fallback режиме (nativeTools=false) tool-сообщения передаются как user.
func (m *Manager) toProviderMessages(sess *store.Session, template store.SessionTemplate, nativeTools bool) []providers.Message {
	out := make([]providers.Message, 0, len(sess.Messages)+len(template.Params.Messages))
	for _, pm := range template.Params.Messages {
		out = append(out, providers.Message{Role: pm.Role, Content: pm.Content})
	}
	for _, hm := range sess.Messages {
		switch hm.Role {
		case "user":
			out = append(out, providers.Message{Role: "user", Content: hm.Content})
		case "assistant":
			if hm.Status == "command" && !nativeTools {
				continue
			}
			var calls []providers.ToolCall
			if nativeTools {
				calls = hm.ToolCalls
			}
			out = append(out, providers.Message{Role: "assistant", Content: hm.Content, ToolCalls: calls})
		case "tool":
			if nativeTools {
				out = append(out, providers.Message{Role: "tool", Content: hm.Content, Name: hm.Name, ToolCallID: hm.ToolCallID})
			} else {
				out = append(out, providers.Message{
					Role:    "user",
					Content: fmt.Sprintf("[Результат инструмента %s]\n%s", hm.Name, hm.Content),
				})
			}
		}
	}
	return out
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	if len(s) > 120 {
		return s[:120] + "..."
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
