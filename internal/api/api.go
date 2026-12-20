// Package api — HTTP API и SSE-эндпоинты приложения.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"multis-go/internal/agent"
	"multis-go/internal/params"
	"multis-go/internal/providers"
	"multis-go/internal/providers/factory"
	"multis-go/internal/store"
)

// Server — HTTP-сервер приложения.
type Server struct {
	store     *store.Store
	agent     *agent.Manager
	mux       *http.ServeMux
	staticDir string
	staticFS  http.FileSystem
}

// NewServer создаёт сервер. staticDir — каталог собранного SPA (может быть пустым).
func NewServer(st *store.Store, staticDir string) *Server {
	s := &Server{store: st, staticDir: staticDir}

	// ProviderFactory: создаёт провайдера с ключами из хранилища.
	pf := func(providerID string) (providers.Provider, error) {
		keys, err := st.LoadKeys()
		if err != nil {
			return nil, err
		}
		return factory.New(providerID, keys)
	}
	s.agent = agent.NewManager(st, pf)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/providers", s.listProviders)
	mux.HandleFunc("GET /api/agent_profiles", s.listAgentProfiles)
	mux.HandleFunc("POST /api/agent_profiles", s.createAgentProfile)
	mux.HandleFunc("GET /api/agent_profiles/{id}", s.getAgentProfile)
	mux.HandleFunc("PUT /api/agent_profiles/{id}", s.updateAgentProfile)
	mux.HandleFunc("DELETE /api/agent_profiles/{id}", s.deleteAgentProfile)
	mux.HandleFunc("GET /api/providers/{id}/models", s.listModels)
	mux.HandleFunc("GET /api/providers/{id}/models/{model}/params", s.modelParams)
	mux.HandleFunc("GET /api/keys/{provider}", s.getKey)
	mux.HandleFunc("PUT /api/keys/{provider}", s.setKey)
	mux.HandleFunc("GET /api/sessions", s.listSessions)
	mux.HandleFunc("POST /api/sessions", s.createSession)
	mux.HandleFunc("GET /api/sessions/{id}", s.getSession)
	mux.HandleFunc("GET /api/sessions/{id}/state", s.sessionState)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.deleteSession)
	mux.HandleFunc("POST /api/sessions/{id}/messages", s.sendMessage)
	mux.HandleFunc("GET /api/sessions/{id}/events", s.sessionEvents)
	mux.HandleFunc("POST /api/sessions/{id}/confirm", s.confirmAction)
	mux.HandleFunc("POST /api/sessions/{id}/stop", s.stopSession)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.setSettings)
	mux.HandleFunc("POST /api/workspace/browse", s.browseWorkspace)
	mux.HandleFunc("POST /api/client-log", s.clientLog)
	mux.Handle("/", s.staticHandler())
	s.mux = mux
	return s
}

// Handler возвращает http.Handler сервера.
func (s *Server) Handler() http.Handler { return s.mux }

// Agent возвращает менеджер агента.
func (s *Server) Agent() *agent.Manager { return s.agent }

// SetStaticFS задаёт файловую систему для раздачи SPA (например, embed.FS).
func (s *Server) SetStaticFS(fs http.FileSystem) { s.staticFS = fs }

// --- helpers ---

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decodeBody(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

func newID() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

// providerFor создаёт провайдера по ID с ключами из хранилища.
func (s *Server) providerFor(providerID string) (providers.Provider, error) {
	keys, err := s.store.LoadKeys()
	if err != nil {
		return nil, err
	}
	return factory.New(providerID, keys)
}

// --- endpoints ---

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) listProviders(w http.ResponseWriter, r *http.Request) {
	type info struct {
		ID       string `json:"id"`
		NeedsKey bool   `json:"needs_key"`
	}
	out := make([]info, 0, len(factory.ProviderIDs))
	for _, id := range factory.ProviderIDs {
		out = append(out, info{ID: id, NeedsKey: factory.NeedsKey(id)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listAgentProfiles(w http.ResponseWriter, r *http.Request) {
	profiles, err := s.store.LoadAgentProfiles()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, profiles)
}

func (s *Server) getAgentProfile(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetAgentProfile(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err.Error())
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) createAgentProfile(w http.ResponseWriter, r *http.Request) {
	var p store.AgentProfile
	if err := decodeBody(r, &p); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	if p.ID == "" {
		p.ID = newID()
	}
	if p.Name == "" || p.Provider == "" || p.Model == "" {
		writeError(w, 400, "name, provider и model обязательны")
		return
	}
	p.Enabled = true
	if err := s.store.UpsertAgentProfile(p); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, p)
}

func (s *Server) updateAgentProfile(w http.ResponseWriter, r *http.Request) {
	var p store.AgentProfile
	if err := decodeBody(r, &p); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	p.ID = r.PathValue("id")
	if _, err := s.store.GetAgentProfile(p.ID); err != nil {
		writeError(w, 404, "профиль не найден")
		return
	}
	if p.Name == "" || p.Provider == "" || p.Model == "" {
		writeError(w, 400, "name, provider и model обязательны")
		return
	}
	if err := s.store.UpsertAgentProfile(p); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) deleteAgentProfile(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteAgentProfile(r.PathValue("id")); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) listModels(w http.ResponseWriter, r *http.Request) {
	pvdr, err := s.providerFor(r.PathValue("id"))
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	models, err := pvdr.ListModels(ctx)
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, models)
}

func (s *Server) modelParams(w http.ResponseWriter, r *http.Request) {
	pvdr, err := s.providerFor(r.PathValue("id"))
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	model := r.PathValue("model")
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	set, err := pvdr.SupportedParams(ctx, model)
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, params.ForModel(set))
}

func (s *Server) getKey(w http.ResponseWriter, r *http.Request) {
	keys, err := s.store.LoadKeys()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	key := keys[r.PathValue("provider")]
	// Возвращаем только факт наличия и маскированный ключ.
	masked := ""
	if key != "" {
		masked = key[:min(4, len(key))] + "..."
	}
	writeJSON(w, 200, map[string]any{"provider": r.PathValue("provider"), "key_set": key != "", "key_preview": masked})
}

func (s *Server) setKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	if err := s.store.SetKey(r.PathValue("provider"), body.Key); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"status": "saved"})
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := s.store.ListSessions()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, sessions)
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AgentProfileID string `json:"profile_id"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	profile, err := s.store.GetAgentProfile(body.AgentProfileID)
	if err != nil {
		writeError(w, 404, "профиль не найден")
		return
	}
	if !profile.Enabled {
		writeError(w, 400, "профиль отключён")
		return
	}
	settings, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	workspace := settings.Workspace
	if workspace == "" {
		workspace, _ = os.UserHomeDir()
	}
	sess := store.Session{
		ID:             newID(),
		AgentProfileID: body.AgentProfileID,
		Workspace:      workspace,
		CreatedAt:      time.Now().Format(time.RFC3339),
	}
	if err := s.store.SaveSession(sess); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, sess)
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	sess, err := s.store.LoadSession(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, "сессия не найдена")
		return
	}
	writeJSON(w, 200, sess)
}

// sessionState возвращает состояние агента и ожидающее подтверждение.
func (s *Server) sessionState(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.LoadSession(r.PathValue("id")); err != nil {
		writeError(w, 404, "сессия не найдена")
		return
	}
	writeJSON(w, 200, map[string]any{
		"agent_status": string(s.agent.Status(r.PathValue("id"))),
		"pending":      s.agent.Pending(r.PathValue("id")),
	})
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.LoadSession(id); err != nil {
		writeError(w, 404, "сессия не найдена")
		return
	}
	s.agent.Remove(id)
	if err := s.store.DeleteSession(id); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) sendMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	if err := decodeBody(r, &body); err != nil || strings.TrimSpace(body.Content) == "" {
		writeError(w, 400, "content обязателен")
		return
	}
	sessionID := r.PathValue("id")
	if err := s.agent.Submit(sessionID, body.Content); err != nil {
		code := 409
		if _, serr := s.store.LoadSession(sessionID); serr != nil {
			code = 404
		}
		writeError(w, code, err.Error())
		return
	}
	writeJSON(w, 202, map[string]string{"status": "accepted"})
}

func (s *Server) sessionEvents(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, err := s.store.LoadSession(sessionID); err != nil {
		writeError(w, 404, "сессия не найдена")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "streaming не поддерживается")
		return
	}

	ch, unsub := s.agent.Subscribe(sessionID)
	defer unsub()

	// Статус-пинг при подключении.
	fmt.Fprintf(w, "event: status\ndata: {\"type\":\"status\",\"content\":%q}\n\n", string(s.agent.Status(sessionID)))
	flusher.Flush()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			data, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
			flusher.Flush()
		}
	}
}

func (s *Server) confirmAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Approved bool `json:"approved"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	if err := s.agent.Confirm(r.PathValue("id"), body.Approved); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (s *Server) stopSession(w http.ResponseWriter, r *http.Request) {
	s.agent.Stop(r.PathValue("id"))
	writeJSON(w, 200, map[string]string{"status": "stopped"})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) setSettings(w http.ResponseWriter, r *http.Request) {
	var st store.Settings
	if err := decodeBody(r, &st); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	if st.Workspace != "" {
		info, err := os.Stat(st.Workspace)
		if err != nil || !info.IsDir() {
			writeError(w, 400, "папка проекта не существует или не является каталогом")
			return
		}
	}
	if err := s.store.SaveSettings(st); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, st)
}

// clientLog принимает события логирования от фронтенда и пишет их в лог сервера.
func (s *Server) clientLog(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Area string `json:"area"`
		Msg  string `json:"msg"`
		Data any    `json:"data,omitempty"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	if body.Msg == "" {
		writeError(w, 400, "msg обязателен")
		return
	}
	if len(body.Msg) > 2000 {
		body.Msg = body.Msg[:2000]
	}
	if body.Data != nil {
		log.Printf("[ui:%s] %s data=%v", body.Area, body.Msg, body.Data)
	} else {
		log.Printf("[ui:%s] %s", body.Area, body.Msg)
	}
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

// browseWorkspace открывает системный диалог выбора папки (macOS).
func (s *Server) browseWorkspace(w http.ResponseWriter, r *http.Request) {
	if runtime.GOOS != "darwin" {
		writeError(w, 501, "выбор папки поддерживается только на macOS")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "osascript", "-e", `POSIX path of (choose folder with prompt "Выберите папку проекта")`)
	out, err := cmd.Output()
	if err != nil {
		// Отмена диалога — не ошибка: возвращаем пустой путь.
		writeJSON(w, 200, map[string]string{"path": ""})
		return
	}
	path := strings.TrimSpace(string(out))
	path = strings.TrimSuffix(path, "/")
	writeJSON(w, 200, map[string]string{"path": path})
}

func (s *Server) staticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Статика может быть задана позже через SetStaticFS — читаем лениво.
		fs := s.staticFS
		rootDir := ""
		if fs == nil {
			if s.staticDir == "" {
				if strings.HasPrefix(r.URL.Path, "/api/") {
					writeError(w, 404, "not found")
					return
				}
				writeError(w, 503, "frontend не собран")
				return
			}
			fs = http.Dir(s.staticDir)
			rootDir = s.staticDir
		}
		fileServer := http.FileServer(fs)
		// SPA fallback: не-API пути → index.html.
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			if rootDir != "" {
				p := filepath.Join(rootDir, filepath.Clean(r.URL.Path))
				if info, err := os.Stat(p); err != nil || info.IsDir() {
					r.URL.Path = "/"
				}
			} else {
				clean := filepath.ToSlash(filepath.Clean("/" + r.URL.Path))
				if f, err := fs.Open(clean); err != nil {
					r.URL.Path = "/"
				} else {
					st, statErr := f.Stat()
					f.Close()
					if statErr != nil || st.IsDir() {
						r.URL.Path = "/"
					}
				}
			}
		}
		fileServer.ServeHTTP(w, r)
	})
}
