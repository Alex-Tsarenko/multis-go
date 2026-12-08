# Model Capabilities — постановка задачи

Спецификация возможностей моделей и структур: [model_capabilities.md](model_capabilities.md).

## Цель

Нужно поддерживать разные виды сессий.
Сессии будут работать одновременно и не будут мешать друг другу [two_sessions.md].

### Создание `профайла сессии`
Профайлы сессий создаются и удаляются только пользователем вручную (автоматического создания сервером или значений по умолчанию нет; файл `.providers` не содержит профайлов сессий).
При создании `профайла сессии` нужно извлечь capabilities для заданного `provider/model`.
Если провайдер не может ответить по поводу конкретного свойства, нужно его протестировать коротким запросом. Если какое-то свойство нельзя определить, нужно оставить его в состоянии `unknown`.

### Создание `сессии`
При создании сессии выбирается один из ранее созданных профайлов сессий.
Некоторые параметры сессии меняются на ходу в соответствии с [two_sessions.md].

### Функциональность
По требованию получать, хранить и использовать сведения о возможностях выбранной модели у разных провайдеров.

## Технические детали

### Профайл сессии

- Поля: `id`, вид (`contextual` / `oneshot` / `decision` / `embedding`), `provider/model`, `max_ctx` (только Ollama; если неизвестен — поле отсутствует), `model_info` (полный `ModelInfo`, включая `capabilities` и `fetched_at`), `valid` (булево: совпадают ли настройки с `.providers`), `invalid_reason` (только если `valid == false`), `created_at`.
- `provider/model` разделяется по **первому** `/`: provider — часть до первого слэша, model — всё остальное (имена моделей сами содержат `/`, например `author/slug` у OpenRouter). `base_url` в запросе не передаётся — берётся из конфигурации провайдера (один `base_url` на провайдера).
- Профайл сессии после создания не меняется. Чтобы обновить capabilities, нужно создать профайл заново.
- Профайлы сессий сохраняются между перезапусками сервера в YAML-файле `~/.multis-go/profiles`. Конфигурация `.providers` содержит только настройки провайдеров и не содержит профайлов сессий. Если после перезапуска в `.providers` удалён провайдер профайла или изменился его `base_url`, профайл не удаляется, но становится невалидным (`valid = false`, с указанием причины в `invalid_reason`).
- Отдельный кеш capabilities не нужен: они хранятся в профайле сессии.

### Получение capabilities

Выполняется один раз, при создании профайла сессии, и только для его модели. Порядок:

1. **API провайдера** (`Source = provider_api`):
   - Ollama: `/api/show` для модели, `/api/version`;
   - OpenRouter: `/api/v1/models` (каталог одним запросом, из него берётся нужная модель) и `/api/v1/models/{author}/{slug}/endpoints` (детали по endpoint-провайдерам: цены, лимиты, `supported_parameters`; в `ModelInfo` — данные `top_provider`, остальные endpoint'ы — в `raw_metadata`);
   - DeepSeek: `GET https://api.deepseek.com/models` (без `/v1`, хотя `baseURL` клиента — `https://api.deepseek.com/v1`);
   - Gemini: `/v1beta/models/{model}`.
2. **Проверенная таблица** (`Source = documented`): для свойств, которых нет в API, например цены DeepSeek. По имени модели ничего не выводится.
3. **Тестовый запрос** (`Source = probe`): для свойств, которые после шагов 1–2 остались `unknown`.

Каждое свойство хранит два поля: `Support` (`supported` / `unsupported` / `unknown`) и `Source` — метод, давший значение (`provider_api` / `documented` / `probe`); `Source` отсутствует, только если свойство вообще не оценивалось.

### Тестовые запросы

- Проверяются все свойства, которые вид сессии может передать в запросе:
  - `contextual`: `completion`, `tools`, `thinking`, `vision`, `structured_outputs`, `json_mode`, `logprobs`;
  - `oneshot`: `completion`, `thinking`, `vision`, `structured_outputs`, `json_mode`, `logprobs`;
  - `decision` в Ollama: `decision`, `vision`;
  - `decision` у остальных провайдеров: `structured_outputs`, `logprobs`, `thinking`, `vision`;
  - `embedding`: `embedding`.
- Запрос минимальный: короткий промпт, без истории, с маленьким лимитом выходных токенов (для `thinking` и `tools` лимит больше — рассуждения и JSON вызова инструмента в малом лимите не укладываются).

| Свойство | Тестовый запрос | `supported`, если |
| -------- | --------------- | ----------------- |
| `completion` | «Ответь `ok`» | пришёл текст |
| `tools` | один фиктивный инструмент, просьба его вызвать; `tool_choice` — только если поддерживается (в Ollama его нет) | в ответе есть tool call; нет tool call → `unsupported` — такая модель не используется для `contextual` |
| `thinking` | `think: true` | в ответе есть reasoning или reasoning-токены в `usage` |
| `vision` | одноцветная картинка 8×8 px (красная) и вопрос о её цвете | в ответе назван цвет; иначе → `unsupported` |
| `structured_outputs` | `format` с JSON Schema из одного поля | ответ проходит схему; иначе → `unsupported` |
| `json_mode` | `format: "json"` | ответ — валидный JSON |
| `logprobs` | `logprobs: true` | в ответе есть logprobs |
| `decision` (Ollama) | `/v1/systemone` с одним вопросом `noul` | пришёл `answers` |
| `embedding` | `input: "a"` | пришёл вектор (заодно известна размерность) |

- Имена параметров в таблице даны в терминах Ollama; для остальных провайдеров — маппинг на их API (`reasoning`/`effort` у OpenRouter, `thinkingConfig` у Gemini и т.д.).
- `completion` для `decision` у не-Ollama провайдеров отдельно не проверяется: валидный ответ по `structured_outputs` его покрывает.
- У DeepSeek `structured_outputs` проверяется через Responses API (`text.format` с `json_schema`), `json_mode` — через Chat Completions (`response_format`).

- Трактовка результата:
  - успех → `supported`;
  - ответ `200 OK`, но условие `supported` не выполнено → `unsupported`;
  - ошибка `400`, которая явно указывает на неподдерживаемый параметр или вход → `unsupported`;
  - таймаут, `429`, `5xx`, сетевая ошибка, ответ не поддаётся разбору → `unknown`.
- Тестовые запросы выполняются последовательно. Для Ollama после них отправляется `keep_alive: 0`: сессию по профилю могут не создать, а у сессии будет свой `num_ctx`, и модель всё равно перезагрузится. Модель уникальна для профиля (см. проверки при создании), поэтому unload не задевает чужие сессии.

### Проверки при создании профайла сессии

- Предварительные проверки (до обращения к провайдеру и тестовых запросов):
  - неверный `type`, некорректный формат `provider/model` (нет `/`, пустой `provider` или `model`) или провайдер не настроен в `.providers` → `400`;
  - два профиля не могут использовать одну и ту же Ollama-модель (`400`, проверяется по всем сохранённым в `~/.multis-go/profiles` профайлам; сравнение имени модели точное, отсутствие тега к `:latest` не нормализуется): `num_ctx` у сессий разных видов разный, а модель в Ollama грузится под конкретный `num_ctx`.
- Ошибки на шаге `provider_api` (шаг 1):
  - модель не найдена у провайдера (`404` от API провайдера или модель отсутствует в каталоге провайдера) → `404`;
  - ошибка API провайдера / сетевая ошибка → `502`, таймаут → `504` (тестовые запросы при этом не запускаются; при тех же ошибках на шаге `probe` свойство остаётся `unknown`, см. выше).
- Обязательное свойство вида равно `unsupported` → `400` с перечнем причин. Обязательные свойства:
  - `contextual` — `completion` и `tools`;
  - `oneshot` — `completion`;
  - `decision` в Ollama — `decision`;
  - `decision` у остальных провайдеров — `structured_outputs`;
  - `embedding` — `embedding`.
- Для Ollama определяется `max_ctx`, то есть насколько большим может быть `num_ctx` сессий этого профайла: `<architecture>.context_length` из `/api/show`. Тестовым запросом `max_ctx` не определяется (он потребовал бы огромного промпта): если API его не дал, поле `max_ctx` отсутствует. У остальных провайдеров `num_ctx` не передаётся, `max_ctx` не нужен.
- Остальные `unsupported` и `unknown` не мешают созданию: ответ содержит полный список capabilities, и UI показывает его пользователю.

### Создание сессии

- `POST /session` принимает `session_profile_id` вместо `provider/model`. Если профайл невалиден (`valid == false`), создание сессии отклоняется с `400`.
- `num_ctx` задаётся при создании сессии по правилам [two_sessions.md] и для Ollama проверяется по профайлу: больше `max_ctx` → `400`; если `max_ctx` отсутствует, проверка не выполняется.
- Capabilities берутся из профайла, повторно не запрашиваются.
- Поля сообщения проверяются по capabilities профайла: `images` — `vision`, `format` — `structured_outputs` (JSON-схема) или `json_mode` (`"json"`), `think` — `thinking`, `logprobs` / `top_logprobs` — `logprobs`, `dimensions` / `truncate` — `embedding`. `400` только при `unsupported`, при `unknown` поле передаётся провайдеру как есть.
- Параметры сэмплирования меняются на ходу по [two_sessions.md].

### Код

- `models/`: `ModelInfo`, `CapabilityInfo` (`Support`, `Source`), `SessionProfile`.
- `runtime/`: интерфейс `CapabilitiesProvider` с методом `GetModelInfo(ctx, model, kind)`. Runtime не импортирует `providers`.
- `providers/`: реализация для каждого провайдера: запрос к API (у DeepSeek — Chat Completions и Responses API), таблица `documented`, тестовые запросы. `MultiProviderClient` направляет вызов к провайдеру модели.

### API

Описывается в `typespec.tsp` и `specs.md` (поля в `snake_case`, как `num_ctx`):

- `POST /session-profiles` — создать профиль, ответ содержит capabilities;
- `GET /session-profiles`, `GET /session-profiles/{id}`, `DELETE /session-profiles/{id}` (`DELETE` → `409`, если по профилю есть открытые сессии);
- `POST /session` — с полем `session_profile_id`;
- `GET /session` — список открытых сессий;
- `GET /models` — список доступных `provider/model` (без сбора capabilities): для Ollama, Gemini и DeepSeek запрашивается актуальный список моделей у API провайдера (с fallback на `.providers` при недоступности); для OpenRouter из-за большого каталога берутся только модели, явно указанные в `.providers`.

### Открытые вопросы

1. Тестовые запросы к платным провайдерам стоят денег: делать ли их всегда или только по явному флагу.
2. Создание профиля может занимать десятки секунд (последовательные тестовые запросы, загрузка модели в Ollama): нужен ли увеличенный таймаут, асинхронное создание или статус «проверяется».
