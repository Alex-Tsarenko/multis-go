package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"multis-go/internal/providers"
	"multis-go/internal/workspace"
)

const (
	commandTimeout = 120 * time.Second
	maxOutputSize  = 64 * 1024
)

// runCommand — выполнение shell-команды внутри рабочей области.
type runCommand struct{}

func (runCommand) Spec() providers.ToolSpec {
	return providers.ToolSpec{
		Name:        "run_command",
		Description: "Выполнить shell-команду в корне рабочей области и вернуть её вывод",
		Parameters:  `{"type":"object","properties":{"command":{"type":"string","description":"Команда для выполнения через /bin/sh -c"}},"required":["command"]}`,
	}
}

func (runCommand) Execute(ctx context.Context, ws *workspace.Workspace, argsJSON string) (string, error) {
	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return "", fmt.Errorf("невалидные аргументы run_command: %w", err)
	}
	if strings.TrimSpace(args.Command) == "" {
		return "", fmt.Errorf("пустая команда")
	}
	runCtx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "/bin/sh", "-c", args.Command)
	cmd.Dir = ws.Root
	var stdout, stderr strings.Builder
	cmd.Stdout = &tailWriter{w: &stdout, max: maxOutputSize}
	cmd.Stderr = &tailWriter{w: &stderr, max: maxOutputSize}
	err := cmd.Run()
	out := stdout.String()
	if stderr.Len() > 0 {
		if out != "" {
			out += "\n"
		}
		out += "[stderr]\n" + stderr.String()
	}
	if err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			return out + "\n[команда прервана по таймауту 120с]", fmt.Errorf("timeout")
		}
		return out, fmt.Errorf("команда завершилась с ошибкой: %w", err)
	}
	return out, nil
}

// tailWriter ограничивает буфер, сохраняя хвост вывода.
type tailWriter struct {
	w   *strings.Builder
	max int
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.w.Write(p)
	if t.w.Len() > t.max {
		s := t.w.String()
		t.w.Reset()
		t.w.WriteString("... [вывод обрезан, показан хвост] ...\n")
		t.w.WriteString(s[len(s)-t.max:])
	}
	return len(p), nil
}
