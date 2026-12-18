package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"multis-go/internal/providers"
	"multis-go/internal/workspace"
)

// readFile — чтение файла внутри рабочей области.
type readFile struct{}

func (readFile) Spec() providers.ToolSpec {
	return providers.ToolSpec{
		Name:        "read_file",
		Description: "Прочитать содержимое текстового файла внутри рабочей области",
		Parameters:  `{"type":"object","properties":{"path":{"type":"string","description":"Путь к файлу относительно рабочей области"}},"required":["path"]}`,
	}
}

func (readFile) Execute(ctx context.Context, ws *workspace.Workspace, argsJSON string) (string, error) {
	var args struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return "", fmt.Errorf("невалидные аргументы read_file: %w", err)
	}
	abs, err := ws.Resolve(args.Path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("файл не найден: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s — каталог, чтение каталогов не поддерживается", args.Path)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	const maxSize = 256 * 1024
	if len(data) > maxSize {
		data = data[:maxSize]
		return string(data) + "\n... [файл обрезан: превышен лимит 256KB]", nil
	}
	return string(data), nil
}
