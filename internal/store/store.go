// Package store загружает и сохраняет данные приложения в YAML-файлах.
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

// AgentProfile — профиль модели: провайдер + модель + параметры.
type AgentProfile struct {
	ID       string             `yaml:"id" json:"id"`
	Name     string             `yaml:"name" json:"name"`
	Provider string             `yaml:"provider" json:"provider"`
	Model    string             `yaml:"model" json:"model"`
	Enabled  bool               `yaml:"enabled" json:"enabled"`
	Params   AgentProfileParams `yaml:"params" json:"params"`
}

// AgentProfileParams — параметры профиля, передаваемые LLM.
type AgentProfileParams struct {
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
	MaxAgentSteps  int            `yaml:"max_agent_steps,omitempty" json:"max_agent_steps"`
	HelperAgents   HelperAgents   `yaml:"helper_agents" json:"helper_agents"`
}

// HelperAgents — назначение вспомогательных агентов: ID профилей агентов.
// Пустое значение — вспомогательный агент не назначен.
type HelperAgents struct {
	// PromptAnalyzer — агент, анализирующий prompt-ы пользователя.
	PromptAnalyzer string `yaml:"prompt_analyzer,omitempty" json:"prompt_analyzer"`
	// PromptAnalyzerEnabled — включает/выключает анализ prompt-ов.
	// nil означает «включён» (поведение по умолчанию для старых настроек).
	PromptAnalyzerEnabled *bool `yaml:"prompt_analyzer_enabled,omitempty" json:"prompt_analyzer_enabled"`
	// CommandChecker — агент, проверяющий shell-команды на угрозы.
	CommandChecker string `yaml:"command_checker,omitempty" json:"command_checker"`
}

// PromptAnalyzerOn возвращает, включён ли анализ prompt-ов.
func (h HelperAgents) PromptAnalyzerOn() bool {
	return h.PromptAnalyzerEnabled == nil || *h.PromptAnalyzerEnabled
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
		MaxAgentSteps:  20,
	}
}

// Message — сообщение диалога (роль + содержимое).
type Message struct {
	Role    string `yaml:"role" json:"role"`
	Content string `yaml:"content" json:"content"`
}

// Session — сессия диалога.
type Session struct {
	ID             string           `yaml:"id" json:"id"`
	AgentProfileID string           `yaml:"profile_id" json:"profile_id"`
	Workspace      string           `yaml:"workspace" json:"workspace"`
	CreatedAt      string           `yaml:"created_at" json:"created_at"`
	Messages       []HistoryMessage `yaml:"messages" json:"messages"`
}

// HistoryMessage — сообщение в истории сессии.
type HistoryMessage struct {
	Role       string               `yaml:"role" json:"role"`
	Content    string               `yaml:"content" json:"content"`
	Name       string               `yaml:"name,omitempty" json:"name,omitempty"` // имя инструмента для role=tool
	ToolCallID string               `yaml:"tool_call_id,omitempty" json:"tool_call_id,omitempty"`
	Reasoning  string               `yaml:"reasoning,omitempty" json:"reasoning,omitempty"`
	ToolCalls  []providers.ToolCall `yaml:"tool_calls,omitempty" json:"tool_calls,omitempty"`
	Events     []AgentEvent         `yaml:"events,omitempty" json:"events,omitempty"`
	Status     string               `yaml:"status,omitempty" json:"status,omitempty"`
}

// AgentEvent — событие ReAct-цикла для отображения в интерфейсе.
type AgentEvent struct {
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
	data, err := os.ReadFile(s.path(base + ".json"))
	if err == nil {
		return json.Unmarshal(data, v)
	}
	if !os.IsNotExist(err) {
		return err
	}
	data, err = os.ReadFile(s.path(base + ".yaml"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return yaml.Unmarshal(data, v)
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

// --- AgentProfiles ---

func (s *Store) AgentProfilesPath() string { return s.path("profiles.json") }

// LoadAgentProfiles читает список профилей.
func (s *Store) LoadAgentProfiles() ([]AgentProfile, error) {
	profiles := []AgentProfile{}
	if err := s.loadData("profiles", &profiles); err != nil {
		return nil, err
	}
	return profiles, nil
}

// SaveAgentProfiles сохраняет список профилей.
func (s *Store) SaveAgentProfiles(profiles []AgentProfile) error {
	return s.saveData("profiles", profiles)
}

// UpsertAgentProfile добавляет или обновляет профиль по ID и сохраняет.
func (s *Store) UpsertAgentProfile(p AgentProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	profiles, err := s.LoadAgentProfiles()
	if err != nil {
		return err
	}
	for i := range profiles {
		if profiles[i].ID == p.ID {
			profiles[i] = p
			return s.SaveAgentProfiles(profiles)
		}
	}
	profiles = append(profiles, p)
	return s.SaveAgentProfiles(profiles)
}

// DeleteAgentProfile удаляет профиль по ID.
func (s *Store) DeleteAgentProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	profiles, err := s.LoadAgentProfiles()
	if err != nil {
		return err
	}
	out := profiles[:0]
	for _, p := range profiles {
		if p.ID != id {
			out = append(out, p)
		}
	}
	return s.SaveAgentProfiles(out)
}

// GetAgentProfile возвращает профиль по ID.
func (s *Store) GetAgentProfile(id string) (AgentProfile, error) {
	profiles, err := s.LoadAgentProfiles()
	if err != nil {
		return AgentProfile{}, err
	}
	for _, p := range profiles {
		if p.ID == id {
			return p, nil
		}
	}
	return AgentProfile{}, fmt.Errorf("profile %q not found", id)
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
func (s *Store) LoadSettings() (Settings, error) {
	var st Settings
	if err := s.loadData("settings", &st); err != nil {
		return Settings{}, err
	}
	if st.DisplayFilters == (DisplayFilters{}) {
		st.DisplayFilters = DefaultSettings().DisplayFilters
	}
	if st.MaxAgentSteps == 0 {
		st.MaxAgentSteps = DefaultSettings().MaxAgentSteps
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
