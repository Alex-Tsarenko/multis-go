// Package tools — инструменты агента: файлы и команды внутри рабочей области.
package tools

import (
	"context"

	"multis-go/internal/providers"
	"multis-go/internal/workspace"
)

// Tool — инструмент агента.
type Tool interface {
	// Spec возвращает описание инструмента для модели.
	Spec() providers.ToolSpec
	// Execute выполняет инструмент. Безопасность уже проверена агентом.
	Execute(ctx context.Context, ws *workspace.Workspace, argsJSON string) (string, error)
}

// Safety — классификация вызова инструмента.
type Safety int

const (
	// Safe — выполняется автоматически.
	Safe Safety = iota
	// Dangerous — требует подтверждения пользователя.
	Dangerous
)

// Registry — реестр инструментов агента.
type Registry struct {
	tools map[string]Tool
}

// NewRegistry создаёт реестр со всеми инструментами v1.
func NewRegistry() *Registry {
	r := &Registry{tools: map[string]Tool{}}
	for _, t := range []Tool{
		readFile{},
		writeFile{},
		editFile{},
		runCommand{},
	} {
		r.tools[t.Spec().Name] = t
	}
	return r
}

// Get возвращает инструмент по имени.
func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// Specs возвращает описания всех инструментов для модели.
func (r *Registry) Specs() []providers.ToolSpec {
	out := make([]providers.ToolSpec, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t.Spec())
	}
	return out
}
