# multis-go

Локальное однопользовательское веб-приложение для работы с AI-агентами (ReAct-цикл с инструментами файлов и команд).

## Модель предметной области

- **Агент** — агентская сессия: экземпляр работы с историей, рабочей областью и runtime-статусом. В коде — `Session` (`/api/sessions`, `history/<id>.json`).
- **Профиль агента (AgentProfile)** — конфигурация агента: провайдер, модель, параметры LLM, system prompt, инструменты. В коде сейчас — `Profile` (`/api/profiles`, `profiles.json`); целевое имя — `AgentProfile` (`/api/agent_profiles`).
- **Запуск** — один ReAct-цикл внутри сессии агента.
- **Событие** — атомарное событие запуска (`text`, `tool_call`, `tool_result`, `confirmation`, `final`, `error`, `status`).

## Провайдеры

Ollama (локально), OpenRouter, Gemini, DeepSeek, OpenAI (+ mock для разработки).

## Сборка и запуск

```bash
# Backend + встроенный frontend (нужен Node.js для сборки SPA)
cd web && npm install && npm run build && cd ..
go build -o multis-go ./cmd/server
./multis-go            # http://127.0.0.1:8080
```

Файлы приложения хранятся в `~/.multis/` (профили агентов, ключи, настройки, история сессий — JSON; legacy `.yaml` читается для миграции).
Папка проекта выбирается в UI (Настройки → Папка проекта) — агент работает с файлами только внутри неё.

Флаги: `-addr` (по умолчанию `127.0.0.1:8080`), `-static` (каталог SPA вместо встроенного).

## Разработка frontend

```bash
cd web && npm run dev   # vite dev-сервер с proxy на :8080
```

## Тесты

```bash
go test ./...
```
