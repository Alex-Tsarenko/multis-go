# multis-go

Локальное однопользовательское веб-приложение для диалога с LLM и AI-агента (ReAct-цикл) с инструментами файлов и команд.

## Провайдеры

Ollama (локально), OpenRouter, Gemini, DeepSeek, OpenAI (+ mock для разработки).

## Сборка и запуск

```bash
# Backend + встроенный frontend (нужен Node.js для сборки SPA)
cd web && npm install && npm run build && cd ..
go build -o multis-go ./cmd/server
./multis-go            # http://127.0.0.1:8080
```

Данные хранятся в `~/.multis-go/` (профили, ключи, настройки, история — YAML).
Рабочая область агента настраивается в UI (Настройки → Рабочая область).

Флаги: `-addr` (по умолчанию `127.0.0.1:8080`), `-data` (каталог данных), `-static` (каталог SPA вместо встроенного).

## Разработка frontend

```bash
cd web && npm run dev   # vite dev-сервер с proxy на :8080
```

## Тесты

```bash
go test ./...
```
