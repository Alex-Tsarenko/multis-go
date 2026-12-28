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

	"multis-go/internal/params"
	"multis-go/internal/plugins"
	"multis-go/internal/providers"
	"multis-go/internal/providers/factory"
	"multis-go/internal/run"
	"multis-go/internal/store"
	"multis-go/internal/terminal"
)

// Server — HTTP-сервер приложения.
type Server struct {
	store     *store.Store
	runner    *run.Manager
	terms     *terminal.Manager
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
	s.runner = run.NewManager(st, pf)
	s.terms = terminal.NewManager()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/providers", s.listProviders)
	mux.HandleFunc("GET /api/session_templates", s.listSessionTemplates)
	mux.HandleFunc("POST /api/session_templates", s.createSessionTemplate)
	mux.HandleFunc("GET /api/session_templates/{id}", s.getSessionTemplate)
	mux.HandleFunc("PUT /api/session_templates/{id}", s.updateSessionTemplate)
	mux.HandleFunc("DELETE /api/session_templates/{id}", s.deleteSessionTemplate)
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
	mux.HandleFunc("GET /api/sessions/{id}/terminal/events", s.terminalEvents)
	mux.HandleFunc("POST /api/sessions/{id}/terminal/input", s.terminalInput)
	mux.HandleFunc("POST /api/sessions/{id}/terminal/confirm", s.terminalConfirm)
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

// Runner возвращает менеджер запусков.
func (s *Server) Runner() *run.Manager { return s.runner }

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

func (s *Server) listSessionTemplates(w http.ResponseWriter, r *http.Request) {
	templates, err := s.store.LoadSessionTemplates()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, templates)
}

func (s *Server) getSessionTemplate(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.GetSessionTemplate(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err.Error())
		return
	}
	writeJSON(w, 200, t)
}

func (s *Server) createSessionTemplate(w http.ResponseWriter, r *http.Request) {
	var t store.SessionTemplate
	if err := decodeBody(r, &t); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	if t.ID == "" {
		t.ID = newID()
	}
	if t.Name == "" || t.Provider == "" || t.Model == "" {
		writeError(w, 400, "name, provider и model обязательны")
		return
	}
	t.Enabled = true
	if err := s.store.UpsertSessionTemplate(t); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, t)
}

func (s *Server) updateSessionTemplate(w http.ResponseWriter, r *http.Request) {
	var t store.SessionTemplate
	if err := decodeBody(r, &t); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	t.ID = r.PathValue("id")
	if _, err := s.store.GetSessionTemplate(t.ID); err != nil {
		writeError(w, 404, "шаблон не найден")
		return
	}
	if t.Name == "" || t.Provider == "" || t.Model == "" {
		writeError(w, 400, "name, provider и model обязательны")
		return
	}
	if err := s.store.UpsertSessionTemplate(t); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, t)
}

func (s *Server) deleteSessionTemplate(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteSessionTemplate(r.PathValue("id")); err != nil {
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
		SessionTemplateID string `json:"template_id"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	template, err := s.store.GetSessionTemplate(body.SessionTemplateID)
	if err != nil {
		writeError(w, 404, "шаблон не найден")
		return
	}
	if !template.Enabled {
		writeError(w, 400, "шаблон отключён")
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
		ID:                newID(),
		SessionTemplateID: body.SessionTemplateID,
		Workspace:         workspace,
		CreatedAt:         time.Now().Format(time.RFC3339),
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

// sessionState возвращает состояние запуска и ожидающее подтверждение.
func (s *Server) sessionState(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.LoadSession(r.PathValue("id")); err != nil {
		writeError(w, 404, "сессия не найдена")
		return
	}
	writeJSON(w, 200, map[string]any{
		"status":  string(s.runner.Status(r.PathValue("id"))),
		"pending": s.runner.Pending(r.PathValue("id")),
		"usage":   s.runner.Usage(r.PathValue("id")),
	})
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.LoadSession(id); err != nil {
		writeError(w, 404, "сессия не найдена")
		return
	}
	s.runner.Remove(id)
	s.terms.Remove(id)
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
	if err := s.runner.Submit(sessionID, body.Content); err != nil {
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

	ch, unsub := s.runner.Subscribe(sessionID)
	defer unsub()

	// Статус-пинг при подключении.
	fmt.Fprintf(w, "event: status\ndata: {\"type\":\"status\",\"content\":%q}\n\n", string(s.runner.Status(sessionID)))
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
	if err := s.runner.Confirm(r.PathValue("id"), body.Approved); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (s *Server) stopSession(w http.ResponseWriter, r *http.Request) {
	s.runner.Stop(r.PathValue("id"))
	writeJSON(w, 200, map[string]string{"status": "stopped"})
}

// sessionWorkspace возвращает рабочую область сессии для терминала.
func (s *Server) sessionWorkspace(w http.ResponseWriter, r *http.Request) (string, bool) {
	sess, err := s.store.LoadSession(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, "сессия не найдена")
		return "", false
	}
	if sess.Workspace == "" {
		writeError(w, 400, "у сессии не задана рабочая область")
		return "", false
	}
	return sess.Workspace, true
}

// terminalEvents — SSE-поток вывода shell-сеанса сессии.
func (s *Server) terminalEvents(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	ws, ok := s.sessionWorkspace(w, r)
	if !ok {
		return
	}
	if err := s.terms.Ensure(sessionID, ws); err != nil {
		writeError(w, 500, err.Error())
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

	ch, unsub := s.terms.Subscribe(sessionID)
	defer unsub()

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
			fmt.Fprintf(w, "event: terminal\ndata: %s\n\n", data)
			flusher.Flush()
		}
	}
}

// terminalInput принимает строку команды для shell-сеанса сессии.
func (s *Server) terminalInput(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data string `json:"data"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	if strings.ContainsAny(body.Data, "\r\n") || strings.TrimSpace(body.Data) == "" {
		writeError(w, 400, "data должна быть одной непустой строкой")
		return
	}
	sessionID := r.PathValue("id")
	ws, ok := s.sessionWorkspace(w, r)
	if !ok {
		return
	}
	if err := s.terms.Ensure(sessionID, ws); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	// Плагин анализа команд (settings.terminal_plugin): risk=safe — выполняем
	// сразу, любая другая оценка или ошибка проверки — команда откладывается
	// до подтверждения пользователя через /terminal/confirm.
	if st, err := s.store.LoadSettings(); err == nil && st.TerminalPlugin != "" {
		res, perr := plugins.Check(r.Context(), st.TerminalPlugin, ws, body.Data)
		if perr != nil {
			log.Printf("[terminal] plugin=%s session=%s error=%q", st.TerminalPlugin, sessionID, perr)
			s.deferTerminalCommand(w, sessionID, body.Data,
				fmt.Sprintf("проверка команды не удалась: %v", perr))
			return
		}
		if !res.Safe() {
			reason := res.Reason
			if reason == "" {
				reason = fmt.Sprintf("плагин оценил риск команды как %q", res.Risk)
			}
			s.deferTerminalCommand(w, sessionID, body.Data, reason)
			return
		}
	}
	if err := s.terms.Input(sessionID, body.Data); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 202, map[string]string{"status": "accepted"})
}

// deferTerminalCommand переводит команду терминала в режим ожидания
// подтверждения: шлёт событие confirm в терминал и отвечает 202/pending_confirm
// либо 409, если по сессии уже есть команда на подтверждении.
func (s *Server) deferTerminalCommand(w http.ResponseWriter, sessionID, command, reason string) {
	if err := s.terms.RequestConfirm(sessionID, command, reason); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	writeJSON(w, 202, map[string]string{"status": "pending_confirm"})
}

// terminalConfirm — решение пользователя по команде терминала,
// ожидающей подтверждения. При approve команда отправляется в shell.
func (s *Server) terminalConfirm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Approved bool `json:"approved"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeError(w, 400, "невалидный JSON")
		return
	}
	sessionID := r.PathValue("id")
	ws, ok := s.sessionWorkspace(w, r)
	if !ok {
		return
	}
	command, ok := s.terms.Confirm(sessionID, body.Approved)
	if !ok {
		writeError(w, 409, "нет команды, ожидающей подтверждения")
		return
	}
	if !body.Approved {
		s.terms.Print(sessionID, "[команда отклонена]\n")
		writeJSON(w, 200, map[string]string{"status": "rejected"})
		return
	}
	if err := s.terms.Ensure(sessionID, ws); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if err := s.terms.Input(sessionID, command); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"status": "accepted"})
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
