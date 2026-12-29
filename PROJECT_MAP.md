# PROJECT_MAP.md

Карта проекта для AI-агентов. Требования: `docs/reqs.md`, `docs/specs.md`; правила: `AGENTS.md`.

## 1. Структура проекта

```text
multis-go/
├── cmd/server/main.go                     # entrypoint: flags, ~/.multis, HTTP server, embedded SPA
├── docs/
│   ├── reqs.md                            # требования
│   ├── specs.md                           # спецификация и архитектура
│   └── current_task/notes.txt             # рабочие заметки
├── internal/
│   ├── api/api.go                         # REST + SSE API, static SPA fallback
│   ├── params/
│   │   ├── params.go                      # каталог параметров моделей
│   │   └── params_test.go                 # тесты params
│   ├── providers/
│   │   ├── provider.go                    # Provider/DecisionProvider и общие типы
│   │   ├── factory/factory.go             # создание провайдера по ID
│   │   ├── openaicompat/client.go         # общий OpenAI-compatible client
│   │   ├── ollama/ollama.go               # Ollama adapter
│   │   ├── openrouter/openrouter.go       # OpenRouter adapter
│   │   ├── gemini/gemini.go               # Gemini adapter
│   │   ├── deepseek/deepseek.go           # DeepSeek adapter
│   │   ├── openai/openai.go               # OpenAI adapter
│   │   └── mock/mock.go                   # mock provider
│   ├── run/
│   │   ├── run.go                         # ReAct loop, состояния, события, подтверждения
│   │   ├── prompt_commands.go             # slash-команды, prompt analyzer, прямой запуск команд
│   │   ├── prompt_analyzer_test.go        # тесты prompt analyzer
│   │   └── run_test.go                    # тесты JSON tool_calls
│   ├── serverlog/serverlog.go             # лог сервера в ~/.multis/server.log
│   ├── store/
│   │   ├── store.go                       # JSON-хранилище ~/.multis
│   │   └── store_test.go                  # тесты store
│   ├── terminal/terminal.go               # shell-сеанс сессии для /1, pending-команды
│   ├── plugins/plugins.go                 # запуск плагинов plugins/<name> (JSON risk/reason)
│   ├── tools/
│   │   ├── tools.go                       # Tool interface и Registry
│   │   ├── files.go                       # read_file
│   │   ├── write.go                       # write_file, edit
│   │   ├── run.go                         # run_command
│   │   ├── classify.go                    # классификация safe/dangerous команд
│   │   ├── classify_test.go               # тесты классификатора
│   │   └── tools_test.go                  # тесты инструментов
│   ├── webui/
│   │   ├── webui.go                       # embed.FS для dist
│   │   └── dist/                          # собранная SPA для embed
│   └── workspace/
│       ├── workspace.go                   # jail рабочей области
│       └── workspace_test.go              # тесты workspace
├── web/
│   ├── index.html                         # HTML entrypoint
│   ├── package.json                       # frontend dependencies/scripts
│   ├── package-lock.json                  # npm lockfile
│   ├── tsconfig.json                      # TypeScript config
│   ├── vite.config.ts                     # Vite config, build -> internal/webui/dist
│   └── src/
│       ├── main.tsx                       # React entrypoint
│       ├── App.tsx                        # views, sessions, builtin commands
│       ├── ChatView.tsx                   # chat, events, confirmations, terminal mode
│       ├── SessionTemplatesView.tsx       # CRUD шаблонов сессий
│       ├── SettingsView.tsx               # настройки и API keys
│       ├── api.ts                         # HTTP client + SSE subscriptions
│       ├── types.ts                       # TS types
│       ├── log.ts                         # client logging -> /api/client-log
│       └── styles.css                     # styles
├── plugins/
│   ├── check_cmd/                         # анализатор команд терминала (manifest.yaml + check_cmd.py)
│   └── check_cmd2/                        # экспериментальный анализатор
├── .gitignore                             # ignored files
├── .gitmodules                            # submodule metadata
├── AGENTS.md                              # правила проекта
├── README.md                              # сборка и запуск
├── go.mod                                 # Go module
├── go.sum                                 # Go dependency checksums
├── notes.txt                              # исходные заметки
└── PROJECT_MAP.md                         # этот файл
```

## 2. Архитектура и зависимости

- `cmd/server/main.go` — entrypoint: store, serverlog, api server, embedded SPA, `127.0.0.1:8080`.
- `internal/api` — HTTP/SSE boundary: sessions, templates, keys, settings, terminal, static SPA.
- `internal/run` — ReAct engine и команды: `Submit` → `runLoop` → provider/tools → события → `store`.
- `internal/providers` — контракт LLM: `Provider`, `DecisionProvider`, `Chat`, `ListModels`, `SupportedParams`; адаптеры через `factory`.
- `internal/tools` + `internal/workspace` — инструменты агента внутри jail рабочей области; опасные команды требуют confirm.
- `internal/terminal` — постоянный `/bin/sh` на сессию, отдельный SSE-поток.
- `internal/store` — данные в `~/.multis/`: `session_templates.json`, `keys.json`, `settings.json`, `history/<id>.json`, `server.log`.
- `internal/params`, `internal/serverlog`, `internal/webui` — параметры моделей, лог-файл, embedded frontend.
- `web/` — React SPA; общается с backend только через `/api/*` и SSE.

Направление зависимостей:

```text
web -> /api/* -> internal/api
                   -> internal/store
                   -> internal/run -> providers/tools/workspace/store/serverlog
                   -> internal/terminal
                   -> providers/factory -> provider adapters
                   -> params
cmd/server -> api + store + serverlog + webui
```

Основной поток:

1. UI отправляет сообщение → `POST /api/sessions/{id}/messages`.
2. `run.Manager.Submit` сохраняет prompt и выбирает маршрут: slash-команда, прямая shell-команда или ReAct.
3. ReAct вызывает `Provider.Chat`, выполняет tool calls через `tools.Registry`, сохраняет историю.
4. События уходят в UI через `GET /api/sessions/{id}/events` SSE.
5. `/1` открывает отдельный terminal stream через `internal/terminal`.

Команды:

```bash
go test ./...
go run ./cmd/server
cd web && npm run dev
cd web && npm run build
```
