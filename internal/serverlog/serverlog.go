// Package serverlog дублирует лог сервера (log.Printf) в файл
// <dataDir>/server.log и позволяет обрезать его по команде /clear.
package serverlog

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// lockedFile сериализует записи и обрезание лог-файла.
type lockedFile struct {
	mu sync.Mutex
	f  *os.File
}

func (w *lockedFile) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.f.Write(p)
}

// Clear обрезает лог-файл и сбрасывает смещение записи.
func (w *lockedFile) Clear() {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.f.Truncate(0)
	_, _ = w.f.Seek(0, io.SeekStart)
}

var current *lockedFile

// Setup направляет стандартный лог также в <dir>/server.log.
// Ошибка открытия файла не фатальна: лог остаётся только в stderr.
func Setup(dir string) {
	f, err := os.OpenFile(filepath.Join(dir, "server.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	current = &lockedFile{f: f}
	log.SetOutput(io.MultiWriter(os.Stderr, current))
}

// Clear обрезает лог-файл, если Setup был вызван.
func Clear() {
	if current != nil {
		current.Clear()
	}
}
