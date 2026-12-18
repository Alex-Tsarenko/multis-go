package tools

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Классификатор команд: консервативно определяет, требует ли команда
// подтверждения пользователя. Команды без подозрительных паттернов
// считаются безопасными и выполняются автоматически внутри рабочей области.

var dangerousPatterns = []*regexp.Regexp{
	// Переходы на уровень выше или в корень («..» как отдельный сегмент пути;
	// «./...» и «1..2» не считаются).
	regexp.MustCompile(`(^|[\s/"'=])\.\.([\s/"']|$)`),
	// Абсолютные пути (потенциальный выход за область).
	regexp.MustCompile(`(^|\s|"|')/(etc|usr|var|tmp|bin|sbin|opt|root|home|Users|System|Library|private|dev|proc)\b`),
	// cd в абсолютный путь или с "..".
	regexp.MustCompile(`\bcd\s+(/|\.\.)`),
	// sudo / su / doas.
	regexp.MustCompile(`\b(sudo|su|doas)\b`),
	// Деструктивные операции: rm с флагами -r/-f (в любых комбинациях и позициях),
	// git clean -f, find -delete.
	regexp.MustCompile(`\brm\s+(?:-{1,2}[\w-]*[rf][\w-]*(?:\s+|$))+`),
	regexp.MustCompile(`\bgit\s+clean\s+-{1,2}[\w-]*f`),
	regexp.MustCompile(`\bfind\b[^|;&]*-delete\b`),
	regexp.MustCompile(`\bmkfs\b|\bdd\s+if=|\b(shutdown|reboot|halt|poweroff)\b`),
	// Запись за пределы через редирект в абсолютный путь или ~.
	regexp.MustCompile(`>\s*(/|~|\.\.)`),
	// Фоновые демоны и network-инструменты (сеть в v1 не поддерживается).
	regexp.MustCompile(`\b(nc|ncat|netcat|curl|wget|ssh|scp|rsync|ftp)\b`),
}

// ClassifyCommand определяет класс команды: Safe — авто-выполнение,
// Dangerous — требуется подтверждение пользователя.
func ClassifyCommand(command string) Safety {
	for _, re := range dangerousPatterns {
		if re.MatchString(command) {
			return Dangerous
		}
	}
	return Safe
}

// ClassifyToolCall классифицирует вызов инструмента по имени и аргументам JSON.
func ClassifyToolCall(name, argsJSON string) Safety {
	if name != "run_command" {
		return Safe // файловые инструменты ограничены jail'ом области
	}
	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || strings.TrimSpace(args.Command) == "" {
		return Dangerous // не смогли распарсить — на всякий случай подтверждение
	}
	return ClassifyCommand(args.Command)
}
