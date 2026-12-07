# Model Capabilities — постановка задачи

Справочник по API провайдеров и структурам: [model_capabilities.md](model_capabilities.md).

## Цель

Нужно поддерживать разные виды сессий.
Сессии будут работать одновременно и не будут мешать друг другу [two_sessions.md].

### Создание `типа сессии`
При создании `типа сессии` нужно извлечь capabilities для заданного `provider/model`.
Если провайдер не может ответить по поводу конкретного свойства, нужно его протестировать коротким запросом. Если какое-то свойство нельзя определить, нужно оставить его в состоянии `unknown`.

### Создание `сессии`
При создании сессии выбирается один из ранее созданных типов сессий.
Некоторые параметры сессии меняются на ходу в соответствии с [two_sessions.md].

### Функциональность
По требованию получать, хранить и использовать сведения о возможностях выбранной модели у разных провайдеров.

## Технические детали

### Тип сессии

- В коде и API называется `SessionProfile`: имя `SessionType` уже занято видом сессии (`type` в `CreateSessionRequest`, `typespec.tsp`).
- Поля: `id`, вид (`contextual` / `oneshot` / `decision` / `embedding`), `provider/model`, `max_ctx` (только Ollama), capabilities модели (`ModelInfo`), время получения capabilities.
- Тип сессии после создания не меняется. Чтобы обновить capabilities, нужно создать тип заново.
- Отдельный кеш capabilities не нужен: они хранятся в типе сессии.

### Получение capabilities

Выполняется один раз, при создании типа сессии, и только для его модели. Порядок:

1. **API провайдера** (`Source = provider_api`):
   - Ollama: `/api/show` для модели, `/api/version`;
   - OpenRouter: `/api/v1/models` (каталог одним запросом, из него берётся нужная модель);
   - DeepSeek: `/models` (так же);
   - Gemini: `/v1beta/models/{model}`.
2. **Проверенная таблица** (`Source = documented`): для свойств, которых нет в API, например цены DeepSeek. По имени модели ничего не выводится.
3. **Тестовый запрос** (`Source = probe`): для свойств, которые после шагов 1–2 остались `unknown`.

Каждое свойство хранит два поля: `Support` (`supported` / `unsupported` / `unknown`) и `Source`.

### Тестовые запросы

- Проверяются только свойства, нужные виду сессии:
  - `contextual`: `completion`, `tools`, `thinking`, `vision`;
  - `oneshot`: `completion`, `thinking`, `vision`, `structured_outputs`;
  - `decision` в Ollama: `decision`;
  - `decision` у остальных провайдеров: `structured_outputs`, `logprobs`;
  - `embedding`: `embedding`.
- Запрос минимальный: короткий промпт, без истории. `max_tokens`: 16, для `thinking` и `tools` — 256 (рассуждения и JSON вызова инструмента в 16 токенов не укладываются).

| Свойство | Тестовый запрос | `supported`, если |
| -------- | --------------- | ----------------- |
| `completion` | «Ответь `ok`» | пришёл текст |
| `tools` | один фиктивный инструмент, просьба его вызвать; `tool_choice` — только если поддерживается (в Ollama его нет) | в ответе есть tool call; нет tool call → `unknown` |
| `thinking` | `think: true` | в ответе есть reasoning или reasoning-токены в `usage` |
| `vision` | одноцветная картинка 8×8 px (красная) и вопрос о её цвете | в ответе назван цвет; запрос принят, но цвет не назван → `unknown` |
| `structured_outputs` | `format` с JSON Schema из одного поля | ответ проходит схему |
| `logprobs` | `logprobs: true` | в ответе есть logprobs |
| `decision` (Ollama) | `/v1/systemone` с одним вопросом `noul` | пришёл `answers` |
| `embedding` | `input: "a"` | пришёл вектор (заодно известна размерность) |

- Трактовка результата:
  - успех → `supported`;
  - ошибка `400`, которая явно указывает на неподдерживаемый параметр или вход → `unsupported`;
  - таймаут, `429`, `5xx`, сетевая ошибка, неоднозначный ответ → `unknown`.
- Тестовые запросы выполняются последовательно. Для Ollama после них отправляется `keep_alive: 0`: сессию по типу могут не создать, а у сессии будет свой `num_ctx`, и модель всё равно перезагрузится.

### Проверки при создании типа сессии

- Обязательное свойство вида равно `unsupported` → `400` с перечнем причин. Обязательные свойства:
  - `contextual` / `oneshot` — `completion`;
  - `decision` в Ollama — `decision` и версия Ollama ≥ v0.35.1 (`/api/version`);
  - `decision` у остальных провайдеров — `structured_outputs`;
  - `embedding` — `embedding`.
- Для Ollama определяется `max_ctx`, то есть насколько большим может быть `num_ctx` сессий этого типа: `<architecture>.context_length` из `/api/show`. Тестовым запросом `max_ctx` не определяется (он потребовал бы огромного промпта): если API его не дал, остаётся `unknown`. У остальных провайдеров `num_ctx` не передаётся, `max_ctx` не нужен.
- Остальные `unsupported` и `unknown` не мешают созданию: ответ содержит полный список capabilities, и UI показывает его пользователю.

### Создание сессии

- `POST /session` принимает `session_profile_id` вместо `provider/model`.
- `num_ctx` задаётся при создании сессии по правилам [two_sessions.md] и для Ollama проверяется по типу: больше `max_ctx` → `400`; если `max_ctx` равен `unknown`, проверка не выполняется.
- Capabilities берутся из типа, повторно не запрашиваются.
- Поля сообщения проверяются по capabilities типа: `images` — `vision`, `format` — `structured_outputs`, `think` — `thinking`, `logprobs` / `top_logprobs` — `logprobs`, `dimensions` / `truncate` — `embedding`. `400` только при `unsupported`, при `unknown` поле передаётся провайдеру как есть.
- Параметры сэмплирования меняются на ходу по [two_sessions.md].

### Код

- `models/`: `ModelInfo`, `CapabilityInfo` (`Support`, `Source`), `SessionProfile`.
- `runtime/`: интерфейс `CapabilitiesProvider` с методом `GetModelInfo(ctx, model, kind)`. Runtime не импортирует `providers`.
- `providers/`: реализация для каждого провайдера: запрос к API, таблица `documented`, тестовые запросы. `MultiProviderClient` направляет вызов к провайдеру модели.

### API

Описывается в `typespec.tsp` и `specs.md` (поля в `snake_case`, как `num_ctx`):

- `POST /session-profiles` — создать тип, ответ содержит capabilities;
- `GET /session-profiles`, `GET /session-profiles/{id}`, `DELETE /session-profiles/{id}`;
- `POST /session` — с полем `session_profile_id`.

### Открытые вопросы

1. Сохраняются ли типы сессий после перезапуска сервера (файл или только память).
2. Можно ли удалить тип, пока по нему открыты сессии.
3. Тестовые запросы к платным провайдерам стоят денег: делать ли их всегда или только по явному флагу.
4. Создание типа может занимать десятки секунд (последовательные тестовые запросы, загрузка модели в Ollama): нужен ли увеличенный таймаут, асинхронное создание или статус «проверяется».
