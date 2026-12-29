// Package store загружает и сохраняет данные приложения в JSON-файлах (legacy YAML читается для миграции).
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"

	"multis-go/internal/providers"
)

// SessionTemplate — шаблон сессии: провайдер + модель + параметры.
type SessionTemplate struct {
	ID       string                `yaml:"id" json:"id"`
	Name     string                `yaml:"name" json:"name"`
	Provider string                `yaml:"provider" json:"provider"`
	Model    string                `yaml:"model" json:"model"`
	Enabled  bool                  `yaml:"enabled" json:"enabled"`
	Params   SessionTemplateParams `yaml:"params" json:"params"`
}

// SessionTemplateParams — параметры шаблона сессии, передаваемые LLM.
type SessionTemplateParams struct {
	SystemPrompt    string              `yaml:"system_prompt,omitempty" json:"system_prompt"`
	Messages        []providers.Message `yaml:"messages,omitempty" json:"messages"`
	Temperature     float64             `yaml:"temperature,omitempty" json:"temperature"`
	MaxTokens       int                 `yaml:"max_tokens,omitempty" json:"max_tokens"`
	Tools           bool                `yaml:"tools" json:"tools"`
	ToolChoice      string              `yaml:"tool_choice,omitempty" json:"tool_choice"`
	ProviderOptions map[string]any      `yaml:"provider_options,omitempty" json:"provider_options"`
}

// APIKey — API-ключ провайдера.
type APIKey struct {
	Provider string `yaml:"provider" json:"provider"`
	Key      string `yaml:"key" json:"key"`
}

// Settings — настройки приложения.
type Settings struct {
	Workspace      string         `yaml:"workspace,omitempty" json:"workspace"`
	DisplayFilters DisplayFilters `yaml:"display_filters" json:"display_filters"`
	MaxRunSteps    int            `yaml:"max_run_steps,omitempty" json:"max_run_steps"`
	HelperModels   HelperModels   `yaml:"helper_models" json:"helper_models"`
	Helpers        Helpers        `yaml:"helpers" json:"helpers"`
	// TerminalPlugin — имя плагина из plugins/, анализирующего команды терминала.
	TerminalPlugin string `yaml:"terminal_plugin,omitempty" json:"terminal_plugin"`

	// legacyPromptAnalyzerTemplate хранит ID шаблона из старых настроек
	// (helper_templates.prompt_analyzer) только на время загрузки для миграции.
	legacyPromptAnalyzerTemplate string
}

// HelperModels — две глобальные лёгкие вспомогательные LLM (отдельно от шаблонов сессий).
type HelperModels struct {
	// Decision — модель с capability "decision" для задач выбора варианта.
	Decision HelperModel `yaml:"decision" json:"decision"`
	// Text — быстрая текстовая модель для коротких вспомогательных текстовых задач.
	Text HelperModel `yaml:"text" json:"text"`
}

// HelperModel — прямое указание провайдера, модели и базовых параметров.
type HelperModel struct {
	Provider    string   `yaml:"provider,omitempty" json:"provider"`
	Model       string   `yaml:"model,omitempty" json:"model"`
	Temperature *float64 `yaml:"temperature,omitempty" json:"temperature,omitempty"`
	MaxTokens   *int     `yaml:"max_tokens,omitempty" json:"max_tokens,omitempty"`
}

// Configured сообщает, заданы ли провайдер и модель.
func (m HelperModel) Configured() bool {
	return m.Provider != "" && m.Model != ""
}

// Helpers — глобальные переключатели вспомогательных операций программы.
// Каждому помощнику приложение само сопоставляет тип модели (decision или text).
type Helpers struct {
	// PromptAnalyzerEnabled — включает/выключает анализ prompt-ов (использует HelperModels.Decision).
	// nil означает «включён» (поведение по умолчанию).
	PromptAnalyzerEnabled *bool `yaml:"prompt_analyzer_enabled,omitempty" json:"prompt_analyzer_enabled"`
}

// PromptAnalyzerOn возвращает, включён ли помощник «Анализ prompt-а».
func (h Helpers) PromptAnalyzerOn() bool {
	return h.PromptAnalyzerEnabled == nil || *h.PromptAnalyzerEnabled
}

// legacyHelperTemplates — старый формат настроек для миграции.
type legacyHelperTemplates struct {
	PromptAnalyzer        string `yaml:"prompt_analyzer,omitempty" json:"prompt_analyzer"`
	PromptAnalyzerEnabled *bool  `yaml:"prompt_analyzer_enabled,omitempty" json:"prompt_analyzer_enabled"`
}

func (s *Settings) applyLegacy(ht, ha *legacyHelperTemplates, maxAgentSteps *int) {
	legacy := ht
	if legacy == nil {
		legacy = ha
	}
	if legacy != nil {
		if s.Helpers.PromptAnalyzerEnabled == nil && legacy.PromptAnalyzerEnabled != nil {
			s.Helpers.PromptAnalyzerEnabled = legacy.PromptAnalyzerEnabled
		}
		if !s.HelperModels.Decision.Configured() && legacy.PromptAnalyzer != "" {
			s.legacyPromptAnalyzerTemplate = legacy.PromptAnalyzer
		}
	}
	if s.MaxRunSteps == 0 && maxAgentSteps != nil {
		s.MaxRunSteps = *maxAgentSteps
	}
}

// DisplayFilters — какие типы событий показывать в интерфейсе.
type DisplayFilters struct {
	Reasoning     bool `yaml:"reasoning" json:"reasoning"`
	ToolCalls     bool `yaml:"tool_calls" json:"tool_calls"`
	ToolResults   bool `yaml:"tool_results" json:"tool_results"`
	Confirmations bool `yaml:"confirmations" json:"confirmations"`
	ModelText     bool `yaml:"model_text" json:"model_text"`
	Errors        bool `yaml:"errors" json:"errors"`
}

// DefaultSettings — настройки по умолчанию.
func DefaultSettings() Settings {
	return Settings{
		DisplayFilters: DisplayFilters{Reasoning: true, ToolCalls: true, ToolResults: true, Confirmations: true, ModelText: true, Errors: true},
		MaxRunSteps:    20,
	}
}

// UnmarshalJSON читает настройки и поддерживает legacy-ключи
// helper_templates, helper_agents и max_agent_steps.
func (s *Settings) UnmarshalJSON(data []byte) error {
	type plain Settings
	var aux struct {
		plain
		HelperTemplates *legacyHelperTemplates `json:"helper_templates"`
		HelperAgents    *legacyHelperTemplates `json:"helper_agents"`
		MaxAgentSteps   *int                   `json:"max_agent_steps"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*s = Settings(aux.plain)
	s.applyLegacy(aux.HelperTemplates, aux.HelperAgents, aux.MaxAgentSteps)
	return nil
}

// UnmarshalYAML — то же для legacy YAML-файлов настроек.
func (s *Settings) UnmarshalYAML(node *yaml.Node) error {
	type plain Settings
	var aux struct {
		plain           `yaml:",inline"`
		HelperTemplates *legacyHelperTemplates `yaml:"helper_templates"`
		HelperAgents    *legacyHelperTemplates `yaml:"helper_agents"`
		MaxAgentSteps   *int                   `yaml:"max_agent_steps"`
	}
	if err := node.Decode(&aux); err != nil {
		return err
	}
	*s = Settings(aux.plain)
	s.applyLegacy(aux.HelperTemplates, aux.HelperAgents, aux.MaxAgentSteps)
	return nil
}

// Message — сообщение диалога (роль + содержимое).
type Message struct {
	Role    string `yaml:"role" json:"role"`
	Content string `yaml:"content" json:"content"`
}

// Session — AI-сессия диалога.
type Session struct {
	ID                string           `yaml:"id" json:"id"`
	Title             string           `yaml:"title,omitempty" json:"title,omitempty"`
	SessionTemplateID string           `yaml:"template_id" json:"template_id"`
	Workspace         string           `yaml:"workspace" json:"workspace"`
	CreatedAt         string           `yaml:"created_at" json:"created_at"`
	Messages          []HistoryMessage `yaml:"messages" json:"messages"`
}

// UnmarshalJSON читает сессию и поддерживает legacy-ключ profile_id.
func (s *Session) UnmarshalJSON(data []byte) error {
	type plain Session
	var aux struct {
		plain
		ProfileID *string `json:"profile_id"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*s = Session(aux.plain)
	if s.SessionTemplateID == "" && aux.ProfileID != nil {
		s.SessionTemplateID = *aux.ProfileID
	}
	return nil
}

// UnmarshalYAML — то же для legacy YAML-файлов сессий.
func (s *Session) UnmarshalYAML(node *yaml.Node) error {
	type plain Session
	var aux struct {
		plain     `yaml:",inline"`
		ProfileID *string `yaml:"profile_id"`
	}
	if err := node.Decode(&aux); err != nil {
		return err
	}
	*s = Session(aux.plain)
	if s.SessionTemplateID == "" && aux.ProfileID != nil {
		s.SessionTemplateID = *aux.ProfileID
	}
	return nil
}

// HistoryMessage — сообщение в истории сессии.
type HistoryMessage struct {
	Role       string               `yaml:"role" json:"role"`
	Content    string               `yaml:"content" json:"content"`
	Name       string               `yaml:"name,omitempty" json:"name,omitempty"` // имя инструмента для role=tool
	ToolCallID string               `yaml:"tool_call_id,omitempty" json:"tool_call_id,omitempty"`
	Reasoning  string               `yaml:"reasoning,omitempty" json:"reasoning,omitempty"`
	ToolCalls  []providers.ToolCall `yaml:"tool_calls,omitempty" json:"tool_calls,omitempty"`
	Events     []RunEvent           `yaml:"events,omitempty" json:"events,omitempty"`
	Status     string               `yaml:"status,omitempty" json:"status,omitempty"`
}

// RunEvent — событие запуска для отображения в интерфейсе.
type RunEvent struct {
	Type    string `yaml:"type" json:"type"` // reasoning|tool_call|tool_result|confirmation|final|error|status
	Content string `yaml:"content" json:"content"`
	TS      string `yaml:"ts" json:"ts"`
}

// Store — файловое хранилище данных.
type Store struct {
	dir string
	mu  sync.Mutex // сериализует read-modify-write операции
}

// New создаёт хранилище в каталоге dir (создаёт его при необходимости).
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "history"), 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// Dir возвращает корневой каталог данных.
func (s *Store) Dir() string { return s.dir }

func (s *Store) path(name string) string { return filepath.Join(s.dir, name) }

// Данные хранятся в JSON: yaml.v3 умеет эмитить литеральные блоки (|4-),
// которые сам же не парсит (строки с ведущим \n), что ломало файлы сессий.
// Чтение поддерживает legacy-файлы .yaml для миграции.

// loadData читает base+".json"; при его отсутствии — legacy base+".yaml".
// Отсутствие обоих файлов — не ошибка.
func (s *Store) loadData(base string, v any) error {
	return s.loadDataAny(v, base)
}

// loadDataAny читает первый существующий файл среди bases: для каждого
// base пробует ".json", затем legacy ".yaml". Отсутствие всех — не ошибка.
func (s *Store) loadDataAny(v any, bases ...string) error {
	for _, base := range bases {
		data, err := os.ReadFile(s.path(base + ".json"))
		if err == nil {
			return json.Unmarshal(data, v)
		}
		if !os.IsNotExist(err) {
			return err
		}
		data, err = os.ReadFile(s.path(base + ".yaml"))
		if err == nil {
			return yaml.Unmarshal(data, v)
		}
		if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// saveData атомарно сохраняет v в base+".json" и удаляет legacy .yaml.
func (s *Store) saveData(base string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	p := s.path(base + ".json")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		return err
	}
	_ = os.Remove(s.path(base + ".yaml"))
	return nil
}

// --- SessionTemplates ---

// sessionTemplatesBases — актуальное имя файла и legacy-имена для миграции.
var sessionTemplatesBases = []string{"session_templates", "profiles"}

func (s *Store) SessionTemplatesPath() string { return s.path("session_templates.json") }

// LoadSessionTemplates читает список шаблонов сессий.
func (s *Store) LoadSessionTemplates() ([]SessionTemplate, error) {
	templates := []SessionTemplate{}
	if err := s.loadDataAny(&templates, sessionTemplatesBases...); err != nil {
		return nil, err
	}
	return templates, nil
}

// SaveSessionTemplates сохраняет список шаблонов сессий.
func (s *Store) SaveSessionTemplates(templates []SessionTemplate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveSessionTemplatesLocked(templates)
}

// UpsertSessionTemplate добавляет или обновляет шаблон по ID и сохраняет.
func (s *Store) UpsertSessionTemplate(t SessionTemplate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	templates, err := s.LoadSessionTemplates()
	if err != nil {
		return err
	}
	for i := range templates {
		if templates[i].ID == t.ID {
			templates[i] = t
			return s.saveSessionTemplatesLocked(templates)
		}
	}
	templates = append(templates, t)
	return s.saveSessionTemplatesLocked(templates)
}

// DeleteSessionTemplate удаляет шаблон по ID.
func (s *Store) DeleteSessionTemplate(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	templates, err := s.LoadSessionTemplates()
	if err != nil {
		return err
	}
	out := templates[:0]
	for _, t := range templates {
		if t.ID != id {
			out = append(out, t)
		}
	}
	return s.saveSessionTemplatesLocked(out)
}

// saveSessionTemplatesLocked сохраняет шаблоны; вызывающий код должен
// держать s.mu. Отдельно от SaveSessionTemplates, который берёт блокировку.
func (s *Store) saveSessionTemplatesLocked(templates []SessionTemplate) error {
	if err := s.saveData("session_templates", templates); err != nil {
		return err
	}
	for _, base := range sessionTemplatesBases[1:] {
		for _, ext := range []string{".json", ".yaml"} {
			_ = os.Remove(s.path(base + ext))
		}
	}
	return nil
}

// GetSessionTemplate возвращает шаблон по ID.
func (s *Store) GetSessionTemplate(id string) (SessionTemplate, error) {
	templates, err := s.LoadSessionTemplates()
	if err != nil {
		return SessionTemplate{}, err
	}
	for _, t := range templates {
		if t.ID == id {
			return t, nil
		}
	}
	return SessionTemplate{}, fmt.Errorf("шаблон %q не найден", id)
}

// --- API keys ---

func (s *Store) KeysPath() string { return s.path("keys.json") }

// LoadKeys читает API-ключи.
func (s *Store) LoadKeys() (map[string]string, error) {
	var keys []APIKey
	if err := s.loadData("keys", &keys); err != nil {
		return nil, err
	}
	m := make(map[string]string, len(keys))
	for _, k := range keys {
		m[k.Provider] = k.Key
	}
	return m, nil
}

// SetKey сохраняет API-ключ провайдера.
func (s *Store) SetKey(provider, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []APIKey
	if err := s.loadData("keys", &keys); err != nil {
		return err
	}
	for i := range keys {
		if keys[i].Provider == provider {
			keys[i].Key = key
			return s.saveData("keys", keys)
		}
	}
	keys = append(keys, APIKey{Provider: provider, Key: key})
	return s.saveData("keys", keys)
}

// --- Settings ---

func (s *Store) SettingsPath() string { return s.path("settings.json") }

// LoadSettings читает настройки (при отсутствии — значения по умолчанию).
// При наличии legacy-настройки helper_templates.prompt_analyzer переносит
// provider/model из соответствующего шаблона сессии в helper_models.decision.
func (s *Store) LoadSettings() (Settings, error) {
	var st Settings
	if err := s.loadData("settings", &st); err != nil {
		return Settings{}, err
	}
	if st.DisplayFilters == (DisplayFilters{}) {
		st.DisplayFilters = DefaultSettings().DisplayFilters
	}
	if st.MaxRunSteps == 0 {
		st.MaxRunSteps = DefaultSettings().MaxRunSteps
	}
	if st.legacyPromptAnalyzerTemplate != "" && !st.HelperModels.Decision.Configured() {
		if tpl, err := s.GetSessionTemplate(st.legacyPromptAnalyzerTemplate); err == nil && tpl.Provider != "" && tpl.Model != "" {
			st.HelperModels.Decision = HelperModel{
				Provider: tpl.Provider,
				Model:    tpl.Model,
			}
		}
		st.legacyPromptAnalyzerTemplate = ""
	}
	return st, nil
}

// SaveSettings сохраняет настройки.
func (s *Store) SaveSettings(st Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveData("settings", st)
}

// --- Sessions ---

func (s *Store) sessionBase(id string) string {
	return filepath.Join("history", id)
}

// SaveSession сохраняет сессию.
func (s *Store) SaveSession(sess Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveData(s.sessionBase(sess.ID), sess)
}

// LoadSession читает сессию по ID.
func (s *Store) LoadSession(id string) (Session, error) {
	var sess Session
	if err := s.loadData(s.sessionBase(id), &sess); err != nil {
		return Session{}, err
	}
	if sess.ID == "" {
		return Session{}, fmt.Errorf("session %q not found", id)
	}
	return sess, nil
}

// ListSessions возвращает список сессий (без сообщений).
func (s *Store) ListSessions() ([]Session, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "history"))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := filepath.Ext(e.Name())
		if ext != ".json" && ext != ".yaml" {
			continue
		}
		id := e.Name()[:len(e.Name())-len(ext)]
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sessions := []Session{}
	for _, id := range ids {
		sess, err := s.LoadSession(id)
		if err != nil {
			continue
		}
		sess.Messages = nil
		sessions = append(sessions, sess)
	}
	return sessions, nil
}

// DeleteSession удаляет сессию.
func (s *Store) DeleteSession(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := s.sessionBase(id)
	for _, ext := range []string{".json", ".yaml"} {
		if err := os.Remove(s.path(base + ext)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
