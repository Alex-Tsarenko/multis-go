// Package terminal — интерактивный shell-сеанс внутри AI-сессии.
//
// Для каждой сессии лениво запускается /bin/sh с рабочей директорией
// равной рабочей области сессии. Команды пользователя передаются в stdin
// построчно; состояние shell (cwd, переменные) сохраняется между командами.
// После каждой введённой строки добавляется маркер-команда, по которой
// читающий поток отличает конец вывода команды и узнаёт её код выхода.
package terminal

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"sync"
)

// Event — событие терминала для SSE.
type Event struct {
	Type    string `json:"type"` // out | done | confirm
	Content string `json:"content,omitempty"`
	Code    int    `json:"code,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

const (
	// markerCmd — команда-маркер, отправляемая в shell после каждой
	// пользовательской строки. Печатает строку __MDONE__<код>__.
	markerCmd = `printf '\n__MDONE__%d__\n' "$?"` + "\n"
	// tailKeep — хвост буфера, который нельзя отправлять подписчикам:
	// в нём может начаться маркер, разорванный границей чтения.
	tailKeep   = 32
	maxBacklog = 128 * 1024
	subBuffer  = 1024
)

var doneRe = regexp.MustCompile(`__MDONE__(\d+)__`)

type shell struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	mu      sync.Mutex
	subs    map[chan Event]struct{}
	pending []byte // непросканированный вывод
	backlog []byte // последние байты вывода для новых подписчиков
	dead    bool
}

func (s *shell) alive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.dead
}

// broadcast обрабатывает очередной кусок вывода shell: вырезает маркеры,
// рассылает текст подписчикам и копит backlog.
func (s *shell) broadcast(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, data...)
	for {
		loc := doneRe.FindSubmatchIndex(s.pending)
		if loc == nil {
			// Безопасно отдаём всё, кроме хвоста возможного маркера.
			safe := len(s.pending) - tailKeep
			if safe > 0 {
				s.emitLocked(s.pending[:safe])
				s.pending = append([]byte(nil), s.pending[safe:]...)
			}
			return
		}
		if loc[0] > 0 {
			s.emitLocked(s.pending[:loc[0]])
		}
		code, _ := strconv.Atoi(string(s.pending[loc[2]:loc[3]]))
		s.sendLocked(Event{Type: "done", Code: code})
		s.pending = append([]byte(nil), s.pending[loc[1]:]...)
	}
}

// emitLocked отправляет текст подписчикам и в backlog.
// Вызывать с удерживаемым s.mu.
func (s *shell) emitLocked(data []byte) {
	if len(data) == 0 {
		return
	}
	s.backlog = append(s.backlog, data...)
	if len(s.backlog) > maxBacklog {
		s.backlog = append([]byte(nil), s.backlog[len(s.backlog)-maxBacklog:]...)
	}
	s.sendLocked(Event{Type: "out", Content: string(data)})
}

func (s *shell) sendLocked(ev Event) {
	for ch := range s.subs {
		select {
		case ch <- ev:
		default: // медленный подписчик — пропускаем, backlog уже содержит текст
		}
	}
}

// finish помечает shell завершённым и закрывает каналы подписчиков.
func (s *shell) finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dead {
		return
	}
	s.dead = true
	if len(s.pending) > 0 {
		s.emitLocked(s.pending)
		s.pending = nil
	}
	for ch := range s.subs {
		close(ch)
		delete(s.subs, ch)
	}
}

// pendingCommand — команда, ожидающая подтверждения пользователя.
type pendingCommand struct {
	command string
	reason  string
}

// Manager управляет shell-сеансами всех AI-сессий.
type Manager struct {
	mu      sync.Mutex
	shells  map[string]*shell
	pending map[string]pendingCommand
}

// NewManager создаёт менеджер терминалов.
func NewManager() *Manager {
	return &Manager{shells: map[string]*shell{}, pending: map[string]pendingCommand{}}
}

// Ensure гарантирует живой shell сессии в каталоге dir, при необходимости
// запуская его. Завершённый shell пересоздаётся.
func (m *Manager) Ensure(sessionID, dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sh, ok := m.shells[sessionID]; ok {
		if sh.alive() {
			return nil
		}
		delete(m.shells, sessionID)
	}
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("рабочая область недоступна: %w", err)
	}
	cmd := exec.Command("/bin/sh")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=dumb")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("не удалось запустить shell: %w", err)
	}
	sh := &shell{cmd: cmd, stdin: stdin, subs: map[chan Event]struct{}{}}
	go m.readLoop(sh, stdout)
	go m.readLoop(sh, stderr)
	go func() {
		_ = cmd.Wait()
		sh.finish()
		m.mu.Lock()
		delete(m.shells, sessionID)
		m.mu.Unlock()
		log.Printf("[terminal] session=%s shell завершён", sessionID)
	}()
	m.shells[sessionID] = sh
	log.Printf("[terminal] session=%s shell запущен dir=%s", sessionID, dir)
	return nil
}

func (m *Manager) readLoop(sh *shell, r io.Reader) {
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			sh.broadcast(append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			return
		}
	}
}

// Input отправляет строку команды в shell с маркером завершения.
func (m *Manager) Input(sessionID, line string) error {
	m.mu.Lock()
	sh, ok := m.shells[sessionID]
	m.mu.Unlock()
	if !ok || !sh.alive() {
		return fmt.Errorf("терминал не запущен")
	}
	sh.mu.Lock()
	defer sh.mu.Unlock()
	_, err := io.WriteString(sh.stdin, line+"\n"+markerCmd)
	return err
}

// RequestConfirm откладывает команду до подтверждения пользователя:
// сохраняет её и рассылает событие confirm подписчикам терминала.
// Ошибка — если по сессии уже есть команда на подтверждении.
func (m *Manager) RequestConfirm(sessionID, command, reason string) error {
	m.mu.Lock()
	if _, ok := m.pending[sessionID]; ok {
		m.mu.Unlock()
		return fmt.Errorf("команда уже ожидает подтверждения")
	}
	m.pending[sessionID] = pendingCommand{command: command, reason: reason}
	m.mu.Unlock()
	m.emit(sessionID, Event{Type: "confirm", Content: command, Reason: reason})
	return nil
}

// Confirm снимает ожидающую команду и возвращает её текст при approve.
// ok=false — по сессии нет ожидающей команды; approved=false — команда
// отклонена (текст не возвращается).
func (m *Manager) Confirm(sessionID string, approved bool) (command string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, exists := m.pending[sessionID]
	if !exists {
		return "", false
	}
	delete(m.pending, sessionID)
	if !approved {
		return "", true
	}
	return p.command, true
}

// emit рассылает событие подписчикам shell без записи в backlog.
func (m *Manager) emit(sessionID string, ev Event) {
	m.mu.Lock()
	sh := m.shells[sessionID]
	m.mu.Unlock()
	if sh == nil {
		return
	}
	sh.mu.Lock()
	defer sh.mu.Unlock()
	sh.sendLocked(ev)
}

// Print выводит текст в терминал сессии без выполнения команды.
func (m *Manager) Print(sessionID, text string) {
	m.mu.Lock()
	sh, ok := m.shells[sessionID]
	m.mu.Unlock()
	if !ok {
		return
	}
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if sh.dead {
		return
	}
	sh.emitLocked([]byte(text))
}

// Subscribe возвращает канал событий shell. Первым событием приходит
// backlog — последние байты вывода до подписки.
func (m *Manager) Subscribe(sessionID string) (<-chan Event, func()) {
	m.mu.Lock()
	sh := m.shells[sessionID]
	m.mu.Unlock()
	ch := make(chan Event, subBuffer)
	if sh == nil {
		close(ch)
		return ch, func() {}
	}
	sh.mu.Lock()
	if len(sh.backlog) > 0 {
		ch <- Event{Type: "out", Content: string(sh.backlog)}
	}
	sh.subs[ch] = struct{}{}
	sh.mu.Unlock()
	return ch, func() {
		sh.mu.Lock()
		defer sh.mu.Unlock()
		if _, ok := sh.subs[ch]; ok {
			delete(sh.subs, ch)
			close(ch)
		}
	}
}

// Remove останавливает shell сессии (при удалении AI-сессии).
func (m *Manager) Remove(sessionID string) {
	m.mu.Lock()
	sh, ok := m.shells[sessionID]
	delete(m.shells, sessionID)
	delete(m.pending, sessionID)
	m.mu.Unlock()
	if !ok {
		return
	}
	_ = sh.stdin.Close()
	if sh.cmd.Process != nil {
		_ = sh.cmd.Process.Kill()
	}
	sh.finish()
}
