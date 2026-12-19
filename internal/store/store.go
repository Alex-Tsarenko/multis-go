// Package store загружает и сохраняет данные приложения в YAML-файлах.
package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"

	"multis-go/internal/providers"
)

// Profile — профиль модели: провайдер + модель + параметры.
type Profile struct {
	ID       string        `yaml:"id" json:"id"`
	Name     string        `yaml:"name" json:"name"`
	Provider string        `yaml:"provider" json:"provider"`
	Model    string        `yaml:"model" json:"model"`
	Enabled  bool          `yaml:"enabled" json:"enabled"`
	Params   ProfileParams `yaml:"params" json:"params"`
}

// ProfileParams — параметры профиля, передаваемые LLM.
type ProfileParams struct {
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
	ID        string           `yaml:"id" json:"id"`
	ProfileID string           `yaml:"profile_id" json:"profile_id"`
	Workspace string           `yaml:"workspace" json:"workspace"`
	CreatedAt string           `yaml:"created_at" json:"created_at"`
	Messages  []HistoryMessage `yaml:"messages" json:"messages"`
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

func loadYAML(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return yaml.Unmarshal(data, v)
}

func saveYAML(path string, v any) error {
	data, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// --- Profiles ---

func (s *Store) ProfilesPath() string { return s.path("profiles.yaml") }

// LoadProfiles читает список профилей.
func (s *Store) LoadProfiles() ([]Profile, error) {
	profiles := []Profile{}
	if err := loadYAML(s.ProfilesPath(), &profiles); err != nil {
		return nil, err
	}
	return profiles, nil
}

// SaveProfiles сохраняет список профилей.
func (s *Store) SaveProfiles(profiles []Profile) error {
	return saveYAML(s.ProfilesPath(), profiles)
}

// UpsertProfile добавляет или обновляет профиль по ID и сохраняет.
func (s *Store) UpsertProfile(p Profile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	profiles, err := s.LoadProfiles()
	if err != nil {
		return err
	}
	for i := range profiles {
		if profiles[i].ID == p.ID {
			profiles[i] = p
			return s.SaveProfiles(profiles)
		}
	}
	profiles = append(profiles, p)
	return s.SaveProfiles(profiles)
}

// DeleteProfile удаляет профиль по ID.
func (s *Store) DeleteProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	profiles, err := s.LoadProfiles()
	if err != nil {
		return err
	}
	out := profiles[:0]
	for _, p := range profiles {
		if p.ID != id {
			out = append(out, p)
		}
	}
	return s.SaveProfiles(out)
}

// GetProfile возвращает профиль по ID.
func (s *Store) GetProfile(id string) (Profile, error) {
	profiles, err := s.LoadProfiles()
	if err != nil {
		return Profile{}, err
	}
	for _, p := range profiles {
		if p.ID == id {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("profile %q not found", id)
}

// --- API keys ---

func (s *Store) KeysPath() string { return s.path("keys.yaml") }

// LoadKeys читает API-ключи.
func (s *Store) LoadKeys() (map[string]string, error) {
	var keys []APIKey
	if err := loadYAML(s.KeysPath(), &keys); err != nil {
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
	if err := loadYAML(s.KeysPath(), &keys); err != nil {
		return err
	}
	for i := range keys {
		if keys[i].Provider == provider {
			keys[i].Key = key
			return saveYAML(s.KeysPath(), keys)
		}
	}
	keys = append(keys, APIKey{Provider: provider, Key: key})
	return saveYAML(s.KeysPath(), keys)
}

// --- Settings ---

func (s *Store) SettingsPath() string { return s.path("settings.yaml") }

// LoadSettings читает настройки (при отсутствии — значения по умолчанию).
func (s *Store) LoadSettings() (Settings, error) {
	var st Settings
	if err := loadYAML(s.SettingsPath(), &st); err != nil {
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
	return saveYAML(s.SettingsPath(), st)
}

// --- Sessions ---

func (s *Store) sessionPath(id string) string {
	return filepath.Join(s.dir, "history", id+".yaml")
}

// SaveSession сохраняет сессию.
func (s *Store) SaveSession(sess Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return saveYAML(s.sessionPath(sess.ID), sess)
}

// LoadSession читает сессию по ID.
func (s *Store) LoadSession(id string) (Session, error) {
	var sess Session
	if err := loadYAML(s.sessionPath(id), &sess); err != nil {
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
	sessions := []Session{}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		sess, err := s.LoadSession(e.Name()[:len(e.Name())-5])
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
	return os.Remove(s.sessionPath(id))
}
