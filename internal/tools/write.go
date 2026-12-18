package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"multis-go/internal/providers"
	"multis-go/internal/workspace"
)

// writeFile — запись/перезапись файла внутри рабочей области.
type writeFile struct{}

func (writeFile) Spec() providers.ToolSpec {
	return providers.ToolSpec{
		Name:        "write_file",
		Description: "Записать содержимое в файл внутри рабочей области (создаёт или перезаписывает)",
		Parameters:  `{"type":"object","properties":{"path":{"type":"string","description":"Путь к файлу относительно рабочей области"},"content":{"type":"string","description":"Полное содержимое файла"}},"required":["path","content"]}`,
	}
}

func (writeFile) Execute(ctx context.Context, ws *workspace.Workspace, argsJSON string) (string, error) {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return "", fmt.Errorf("невалидные аргументы write_file: %w", err)
	}
	abs, err := ws.Resolve(args.Path)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(abs, []byte(args.Content), 0o644); err != nil {
		return "", err
	}
	return fmt.Sprintf("Файл %s записан (%d байт)", args.Path, len(args.Content)), nil
}

// editFile — точечная замена фрагмента в файле.
type editFile struct{}

func (editFile) Spec() providers.ToolSpec {
	return providers.ToolSpec{
		Name:        "edit",
		Description: "Заменить точный фрагмент текста в файле внутри рабочей области",
		Parameters:  `{"type":"object","properties":{"path":{"type":"string","description":"Путь к файлу относительно рабочей области"},"old":{"type":"string","description":"Существующий фрагмент текста (должен встречаться ровно один раз)"},"new":{"type":"string","description":"Текст для замены"}},"required":["path","old","new"]}`,
	}
}

func (editFile) Execute(ctx context.Context, ws *workspace.Workspace, argsJSON string) (string, error) {
	var args struct {
		Path string `json:"path"`
		Old  string `json:"old"`
		New  string `json:"new"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return "", fmt.Errorf("невалидные аргументы edit: %w", err)
	}
	abs, err := ws.Resolve(args.Path)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", fmt.Errorf("файл не найден: %w", err)
	}
	content := string(data)
	if args.Old == "" {
		return "", fmt.Errorf("аргумент old не может быть пустым")
	}
	count := strings.Count(content, args.Old)
	if count == 0 {
		return "", fmt.Errorf("фрагмент не найден в %s", args.Path)
	}
	if count > 1 {
		return "", fmt.Errorf("фрагмент встречается %d раз в %s — уточните old", count, args.Path)
	}
	updated := strings.Replace(content, args.Old, args.New, 1)
	if err := os.WriteFile(abs, []byte(updated), 0o644); err != nil {
		return "", err
	}
	return fmt.Sprintf("Файл %s обновлён", args.Path), nil
}
