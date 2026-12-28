// Package plugins — запуск внешних плагинов из каталога plugins/.
//
// Плагин — каталог plugins/<name>/ со скриптом-входом (см. manifest.yaml).
// Скрипт вызывается как `python3 <entrypoint> <cwd> <command>` и печатает
// в stdout JSON-результат {"risk": "...", "reason": "..."}.
package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

// pluginTimeout — лимит на анализ одной команды терминала.
const pluginTimeout = 20 * time.Second

// nameRe — допустимые имена плагинов (имя = имя каталога в plugins/).
var nameRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// manifest — поля manifest.yaml плагина, нужные серверу.
type manifest struct {
	Entrypoint string `yaml:"entrypoint"`
}

// Result — результат анализа команды плагином.
// Risk: safe — команда безопасна; любое другое значение (unknown, medium,
// high или нераспознанное) считается требующим подтверждения.
type Result struct {
	Risk   string `json:"risk"`
	Reason string `json:"reason"`
}

// Safe сообщает, можно ли выполнять команду без подтверждения.
func (r *Result) Safe() bool { return r.Risk == "safe" }

// Check запускает плагин name для анализа command в каталоге cwd
// и возвращает структурированный результат.
func Check(ctx context.Context, name, cwd, command string) (*Result, error) {
	if !nameRe.MatchString(name) {
		return nil, fmt.Errorf("недопустимое имя плагина %q", name)
	}
	dir := filepath.Join("plugins", name)
	entry, err := entrypoint(dir, name)
	if err != nil {
		return nil, err
	}
	script := filepath.Join(dir, entry)
	if _, err := os.Stat(script); err != nil {
		return nil, fmt.Errorf("плагин %q не найден: %w", name, err)
	}
	rctx, cancel := context.WithTimeout(ctx, pluginTimeout)
	defer cancel()
	cmd := exec.CommandContext(rctx, "python3", script, cwd, command)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("плагин %q: %w", name, err)
	}
	var res Result
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, fmt.Errorf("плагин %q: невалидный JSON-ответ: %w", name, err)
	}
	return &res, nil
}

// entrypoint читает entrypoint из manifest.yaml плагина;
// при отсутствии manifest — fallback на <name>.py.
func entrypoint(dir, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.yaml"))
	if err != nil {
		if os.IsNotExist(err) {
			return name + ".py", nil
		}
		return "", err
	}
	var m manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return "", fmt.Errorf("плагин %q: невалидный manifest.yaml: %w", name, err)
	}
	if m.Entrypoint == "" {
		return name + ".py", nil
	}
	return m.Entrypoint, nil
}
