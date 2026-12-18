// Package workspace — jail рабочей области: проверка, что пути остаются внутри корня.
package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Workspace — рабочая область агента.
type Workspace struct {
	Root string // абсолютный путь к корню
}

// New создаёт рабочую область, проверяя существование каталога.
func New(root string) (*Workspace, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("рабочая область недоступна: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("рабочая область не является каталогом: %s", resolved)
	}
	return &Workspace{Root: resolved}, nil
}

// RootPath возвращает корневой путь.
func (w *Workspace) RootPath() string { return w.Root }

// Resolve разрешает путь относительно корня области и проверяет,
// что результат остаётся внутри области. Относительные пути считаются
// от корня; ".." и symlink-уходы отклоняются.
func (w *Workspace) Resolve(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("пустой путь")
	}
	var abs string
	if filepath.IsAbs(path) {
		abs = filepath.Clean(path)
	} else {
		abs = filepath.Join(w.Root, path)
	}
	// EvalSymlinks требует существования пути; для записи новых файлов
	// резолвим ближайшего существующего предка.
	resolved, err := evalExisting(abs)
	if err != nil {
		return "", err
	}
	if resolved != w.Root && !strings.HasPrefix(resolved, w.Root+string(os.PathSeparator)) {
		return "", fmt.Errorf("путь %q выходит за пределы рабочей области %q", path, w.Root)
	}
	return abs, nil
}

// evalExisting раскрывает симлинки для существующей части пути.
func evalExisting(path string) (string, error) {
	// Сначала пробуем весь путь.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	}
	// Идём вверх до существующего предка.
	var tail []string
	cur := path
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Join(parts...), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("не удалось разрешить путь %q", path)
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}
