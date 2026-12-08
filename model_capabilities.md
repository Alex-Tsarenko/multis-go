# **Model Capabilities — спецификация возможностей моделей**

Как получать и разбирать сведения о возможностях модели у Ollama, OpenRouter, DeepSeek и Gemini и в какие структуры их складывать. Постановка задачи, проверки, API и порядок работы — в [model_capabilities_task.md](model_capabilities_task.md).

## **1. Получение информации о моделях**

### **1.1. Ollama**

Использовать два API:

- `POST /api/show` — подробная информация о модели.
- `GET /api/version` — версия сервера Ollama.

Запрограммировать извлечение:

**Идентификация и архитектура**

- Имя модели и тег.
- Семейство модели (`family`, `families`).
- Количество параметров.
- Тип квантизации.
- Архитектура.
- Размерность embedding (`<architecture>.embedding_length` из `model_info`) — нужна для `embedding`-сессий (`two_sessions.md`): проверка параметра `dimensions` и отображение.

**Возможности**

- `completion`.
- `tools`.
- `thinking`.
- `vision`.
- `embedding` — нужен для выбора модели `embedding`-сессии и для исключения embedding-моделей из выбора модели генеративных сессий.
- decision (модели, обученные для System One: `nimble`, `clef` и др.) — нужен для выбора модели `decision`-сессии: `/v1/systemone` принимает только такие модели. Определять по `capabilities`, если Ollama возвращает соответствующее значение, иначе по проверенной таблице (`documented`).
- Другие значения из `capabilities`, если они появятся.

Требуется Ollama ≥ v0.35.1: `/api/show` возвращает `capabilities` и объект `thinking`. Порядок определения для Ollama:

- Значение присутствует в поле `capabilities` ответа `/api/show` → `Supported`, источник `provider_api`; отсутствует в списке или поле отсутствует → `Unknown`.
- Проверенная таблица совместимости конкретной модели и версии → источник `documented`.
- Иначе — тестовый запрос (`probe`), если свойство нужно виду сессии (по результатам проверки становится `Supported` или `Unsupported`, при ошибке проверки остаётся `Unknown`), иначе `Unknown`.
- По `details.family`, `model_info` и `parameters` поддержку не выводить.

**Контекст**

- Архитектурный размер контекста из `model_info` (ключ вида `<architecture>.context_length`).
- Параметр `num_ctx` из Modelfile (поле `parameters` — текст, разбирать построчно).
- Различать максимальный контекст и установленный контекст.

**Параметры генерации**

- `temperature`.
- `top_p`.
- `top_k`.
- `repeat_penalty`.
- `num_predict`.
- `stop`.
- Другие параметры из `parameters`.

Примечание: список параметров в `parameters` — это параметры, **заданные в Modelfile**, а не исчерпывающая схема совместимости API. Не использовать его как полный перечень допустимых параметров; для схемы опираться на документацию Ollama API.

**Thinking**

- Наличие thinking — из `capabilities` (или `thinking` в `/api/show`).
- Поддерживаемые уровни и возможность включения/отключения: `/api/show` возвращает объект `thinking` с полями `values` (булевы `[false, true]`, `[false]` или строковые уровни вроде `["low", "medium", "high"]`) и `default` → `Supported`/`Unsupported`, источник `provider_api`. Если объект `thinking` отсутствует, уровни и способ отключения брать из проверенной таблицы совместимости (`documented`), иначе `Unknown`.

Сохранять исходные `template`, `parameters`, `model_info` в `RawMetadata` (§2.8) для последующего анализа и совместимости. Версию сервера (`/api/version`) извлекать обязательно — она нужна для сопоставления с таблицами совместимости.

Примечание: `OllamaClient` в проекте уже использует native `POST /api/chat` и передаёт `options.num_ctx` per-request.

Виды сессий (`two_sessions.md`) используют разные endpoint'ы Ollama: `contextual` — `/api/chat`, `oneshot` — `/api/generate`, `decision` — `/v1/systemone`, `embedding` — `/api/embed`.

Источник: [Ollama API](https://docs.ollama.com/api), [System One API](https://docs.ollama.com/api/systemone).

### **1.2. OpenRouter**

Использовать:

- `GET /api/v1/models`.
- `GET /api/v1/models/{author}/{slug}/endpoints` — подробная информация об endpoint-провайдерах. Вызывается только для конкретной модели.

Для общего списка моделей (`GET /models` / `ListModels`) в случае OpenRouter из-за большого размера каталога берутся **только** модели, явно перечисленные в `.providers`. При получении capabilities конкретной модели (`GetModelInfo`, создание профайла сессии) запрашиваются `GET /api/v1/models` и `GET /api/v1/models/{author}/{slug}/endpoints`.

**Идентификация**

- `id`.
- `name`.
- `canonical_slug`.
- `description`.
- `created`.
- `expiration_date`.

**Контекст и ограничения**

- `context_length`.
- `top_provider.context_length`.
- `top_provider.max_completion_tokens`.
- `per_request_limits`.

**Возможности**

- `supported_parameters`.
- `architecture.input_modalities`.
- `architecture.output_modalities`.
- `architecture.tokenizer`.
- `architecture.instruct_type`.

**Thinking**

Объект `reasoning` возвращается непосредственно в ответе `GET /api/v1/models` — отдельный запрос к `/endpoints` для этих полей не нужен. Извлекать:

- Поддержка reasoning.
- `reasoning.mandatory` — если `true`, отключить reasoning нельзя, и значение `effort: "none"` отправлять нельзя (модель его отвергает).
- `reasoning.default_enabled`.
- `reasoning.supported_efforts`.
- `reasoning.default_effort`.
- `reasoning.supports_max_tokens`.
- `include_reasoning` (из `supported_parameters`).

Поле `reasoning` у не-reasoning моделей и у динамических роутеров (`openrouter/auto`, `openrouter/free`) отсутствует. Как трактовать отсутствие — см. §3.

Также в `/models` доступны `knowledge_cutoff` и `expiration_date` — сохранять для актуальности метаданных.

**Инструменты**

- Function Calling (`tools`).
- `tool_choice`.
- Возможность управления выбором инструментов.

**Формат ответа**

- `response_format`.
- `structured_outputs`.
- JSON mode.
- JSON Schema.

**Параметры генерации**

- `temperature`.
- `top_p`.
- `top_k`.
- `max_tokens`.
- `seed`.
- `stop`.
- `frequency_penalty`.
- `presence_penalty`.

**Стоимость**

- Цена входных токенов.
- Цена выходных токенов.
- Цена кешированных токенов, если предоставляется (поля вида `input_cache_read` / `input_cache_write`, если присутствуют).
- Информация о тарифах endpoint-провайдеров.

Цены приходят **строками** (например, `"0.00003"`). Парсить в decimal (или хранить строку и масштаб), не в `float64`. Единицу тарификации и валюту фиксировать явно (§2.7).

**Endpoint-провайдеры**

- Название провайдера.
- Поддерживаемые протоколы.
- Контекстные ограничения.
- Максимальный output.
- Поддерживаемые параметры.
- Стоимость.
- Доступность endpoint.

Отдельно реализовать возможность ограничения маршрутизации через `provider.require_parameters`.

В `ModelInfo` попадают данные `top_provider` — дефолтного endpoint'а, на который роутит OpenRouter; остальные endpoint'ы сохраняются в `RawMetadata`.

Источник: [OpenRouter Models API](https://openrouter.ai/docs/api/api-reference/models/get-models).

### **1.3. DeepSeek**

Использовать:

`GET https://api.deepseek.com/models` (учесть, что в `DeepSeekClient` по умолчанию `baseURL = "https://api.deepseek.com/v1"` — при вызове `/models` корректно формировать URL без дублирования префикса; сейчас `DeepSeekClient.ListModels` API не вызывает и возвращает захардкоженный список).

**Идентификация**

- `id`.
- `name`.
- `owned_by`.

**Контекст**

- `context_window` — важно: у DeepSeek это **общий** размер контекста, включающий входные и выходные токены. Не трактовать его как чистый input-лимит. Поле необязательное: его отсутствие → `Unknown`.
- `max_output_tokens` — максимально допустимое значение `max_tokens`.
- Фактически доступный output вычисляется в момент запроса как `ModelLimits.EffectiveMaxOutput(promptTokens)` (§2.1): `max(0, min(max_output_tokens, context_window - promptTokens))`.

**Мультимодальность**

- `input_modalities`.
- `output_modalities`.

Модальности различаются между моделями одного провайдера (одна модель может принимать изображения, другая — только текст), поэтому vision выводится только из `input_modalities` конкретной модели, но не из названия или семейства.

**Thinking**

- `effort.supported_levels`.
- `effort.default_level`.
- Возможность отключения thinking через соответствующий параметр API — в `/models` не возвращается, брать из документации DeepSeek (`documented`).

**Стоимость**

Цены в `/models` не возвращаются. Источник — документированная таблица цен DeepSeek (`documented`), которую нужно сверять с актуальной документацией. Различать peak/off-peak тарифы, если они действуют: цена зависит от времени суток, см. `ModelPricing` (§2.7).

**API-протоколы**

- OpenAI Chat Completions — основной протокол DeepSeek для генерации.
- OpenAI Responses API — используется для structured outputs: схема передаётся через `text.format` с `{"type": "json_schema", "name": "...", "schema": {...}}`. Через Chat Completions доступен только JSON mode без схемы.
- Anthropic Messages API.

Примечание: генеративные запросы идут через `/chat/completions`, structured outputs — через `/responses`. Anthropic Messages описывается в модели данных как профиль протокола (`ModelInfo.Protocols`), но его реализация — отдельная задача. Перед включением в модель необходимо проверить фактическую поддержку каждого протокола в документации DeepSeek; неподтверждённые протоколы не считать доступными.

**Особенности протоколов**

- `api_capabilities.anthropic_messages.system_prompt_update`.
- `api_capabilities.anthropic_messages.tool_update`.

Нужно предусмотреть возможность добавления новых протоколов и новых полей capabilities без изменения общей архитектуры.

**Дополнительные возможности**

- Function Calling.
- Structured Output (JSON Schema — только через Responses API, `text.format`).
- JSON Output (JSON mode — через Chat Completions).
- Streaming.
- Vision (из `input_modalities`).

Важно: не все эти функции представлены отдельными полями в `/models`. Для них использовать официальные таблицы совместимости и спецификации соответствующих API, а не выдавать неподтверждённые значения за результаты discovery.

**Вне scope:** FIM и Chat Prefix Completion — агент их не использует.

**Embeddings:** у DeepSeek нет embedding API, поэтому capability `embedding` — `Unsupported`, а создание профайла сессии вида `embedding` для DeepSeek отклоняется (`two_sessions.md`).

Источник: [DeepSeek Models API](https://api-docs.deepseek.com/api/list-models/).

### **1.4. Gemini**

Использовать:

`GET https://generativelanguage.googleapis.com/v1beta/models/{model}` — данные одной модели, пагинация не нужна.

**Идентификация**

- `name` — приходит с префиксом `models/`. Для `ModelID` префикс нормализовать (отбросить), исходное значение сохранять.
- `displayName`.
- `description`.
- `version`.
- `baseModelId` — базовая модель, если имя является вариантом (fine-tune, alias).

**Контекст**

- `inputTokenLimit`.
- `outputTokenLimit`.

**Поддерживаемые методы**

- `supportedGenerationMethods`.
- `generateContent`.
- `countTokens`.
- `embedContent`.
- Другие методы, если они присутствуют.

Список методов явный: `generateContent` → `completion`, `embedContent` → `embedding`.

**Thinking**

Разделять три разные характеристики — не смешивать их:

1. **Модель поддерживает thinking** — поле `thinking` в ресурсе Model. Поле присутствует не у всех моделей и может отсутствовать в зависимости от версии API. Отсутствие поля → `Unknown`, не `Unsupported`.
2. **Модель фактически использовала thinking в конкретном запросе** — определяется по `usageMetadata.thoughtsTokenCount` в ответе `streamGenerateContent`. Поле может отсутствовать, даже если thinking включён, поэтому это индикатор, а не обязательное подтверждение.
3. **API вернул текстовое представление рассуждений** — `thought summaries` / thinking parts в ответе. Наличие потраченных reasoning-токенов не означает, что API вернул текст reasoning.

Дополнительно:

- Доступные уровни thinking и уровень по умолчанию.
- Различать поколения API: новые модели используют `thinking_level` (`thinkingConfig.thinkingLevel`), предыдущие — `thinkingBudget` (`thinkingConfig.thinkingBudget`). Не считать параметры взаимозаменяемыми.
- Поддержка `includeThoughts`, если применимо.
- Для Interactions API: `usage.total_thought_tokens`, шаги типа `thought`, `thinking_summaries`.

**Параметры генерации**

- `temperature`.
- `maxTemperature`.
- `topP`.
- `topK`.

**Мультимодальность**

- Обработка изображений.
- Обработка аудио.
- Обработка видео.
- Работа с документами.
- Генерация изображений и аудио, если поддерживается.

**Инструменты**

- Function Calling.
- Code Execution.
- Google Search.
- URL Context.
- Другие встроенные инструменты.

**Формат ответа**

- JSON Output.
- Structured Output.
- JSON Schema.

Важное ограничение: не все эти сведения возвращаются через `GET /models`. Для недостающих характеристик использовать отдельную таблицу возможностей моделей (`documented`) и документацию Google. Не определять поддержку исключительно по имени модели.

Источники: [Gemini Models API](https://ai.google.dev/api/models) и [Function Calling](https://ai.google.dev/gemini-api/docs/function-calling).

## **2. Общая система возможностей**

Создать единую структуру `ModelInfo` (§2.8), которая будет хранить нормализованные характеристики независимо от провайдера.

### **2.1. Лимиты контекста и генерации**

Разделять значения — провайдеры предоставляют их неодинаково:

- `ContextWindow` — общий размер контекста (может включать и вход, и выход; у DeepSeek `context_window` именно такой).
- `MaxInputTokens` — максимальный размер входа, если провайдер выделяет его отдельно.
- `MaxOutputTokens` — максимальный размер ответа.

Хранимые поля — только эти три. Четвёртое значение вычисляется и **не хранится**:

- `EffectiveMaxOutput(promptTokens int) int` — метод `ModelLimits`: фактически доступный output с учётом уже отправленных входных токенов. Если `MaxInputTokens > 0` и `promptTokens >= MaxInputTokens`, возвращает `0`. Иначе берёт `MaxOutputTokens` (если `> 0`) и ограничивает сверху величиной `max(0, ContextWindow - promptTokens)` (если `ContextWindow > 0`, т.к. `ContextWindow` — общий лимит input+output; у Gemini `inputTokenLimit` пишется в `MaxInputTokens`, а не в `ContextWindow`). Метод учитывает только известные (ненулевые) значения и никогда не возвращает отрицательное число. `promptTokens` — оценка: у Ollama и DeepSeek нет эндпоинта подсчёта токенов, поэтому используется оценочный счётчик; у Gemini есть `countTokens`. У Ollama `<architecture>.context_length` записывается в `ContextWindow` (общий лимит input+output); `MaxInputTokens` и `MaxOutputTokens` не заполняются, если провайдер их не отдаёт.

### **2.2. Основные характеристики**

| Категория         | Возможности                   |
| ----------------- | ----------------------------- |
| Context           | Максимальный размер контекста |
| Output            | Максимальный размер ответа    |
| Completion        | Обычная генерация текста      |
| Tools             | Function Calling              |
| Thinking          | Режим рассуждений             |
| Vision            | Входные изображения           |
| Audio             | Входное и выходное аудио      |
| Video             | Обработка видео               |
| Embeddings        | Создание embeddings           |
| Decision          | Ответы на вопросы `choice`/`noul`/`score` (Ollama `/v1/systemone`) |
| Structured Output | Генерация по JSON Schema      |
| JSON Mode         | Генерация JSON                |
| Streaming         | Потоковая генерация           |

### **2.3. Thinking**

Факт поддержки thinking хранится в `Capabilities["thinking"]` (§2.8). В `ThinkingCapabilities` описывать только детали:

- Возможность отключения. Признак `Mandatory` (отключить нельзя) хранится явно — у OpenRouter он приходит в `reasoning.mandatory`.
- Уровни — **строки, набор определяется провайдером**, жёсткий enum не вводить. Примеры: DeepSeek — `low`/`high`/`max`; OpenRouter — `high`/`medium`/`low`/`minimal`; Gemini — значения `thinkingLevel`.
- Уровень по умолчанию.
- Передача уровня в API.
- Получение reasoning в ответе.
- Получение reasoning отдельно от обычного текста.
- Подсчёт reasoning tokens, если доступно.

Важно разделять возможность модели рассуждать и возможность API возвращать reasoning пользователю.

### **2.4. Tools / Function Calling**

Факт поддержки Function Calling хранится в `Capabilities["tools"]` (§2.8). В `ToolCapabilities` предусмотреть детали:

- Параллельные вызовы инструментов (`parallel_calls`).
- Принудительный выбор инструмента (`forced_choice`).
- Запрет вызова инструментов (`no_tools`).
- Динамическую загрузку инструментов, если поддерживается (`dynamic_loading`).
- Поддержку JSON Schema для параметров инструментов (`parameters_schema`).

Остальные свойства (поддержка нескольких инструментов, автоматический выбор, изменение набора в ходе диалога) типизированными полями не описываются — при необходимости сохраняются в `RawMetadata`. Параллельные tool calls сервером не используются: вызовы исполняются последовательно.

### **2.5. Мультимодальность**

Разделить входные и выходные возможности.

**Вход:**

- Text.
- Image.
- Audio.
- Video.
- File / Document.

**Выход:**

- Text.
- Image.
- Audio.
- Video.

Не считать наличие `vision` доказательством поддержки аудио или видео.

### **2.6. Параметры генерации**

Хранить информацию о поддержке:

- `temperature`;
- `top_p`;
- `top_k`;
- `max_tokens`;
- `seed`;
- `stop`;
- `frequency_penalty`;
- `presence_penalty`;
- `repetition_penalty`.

Параметры, являющиеся capabilities (`structured_outputs`, `json_mode`, `logprobs`/`top_logprobs`, `tool_choice`, `reasoning_effort`/`think`), здесь не дублируются — их поддержка хранится только в `Capabilities` (§2.8).

Для каждого параметра предусмотреть:

- Поддерживается ли он (`Support` + `Source`).
- Допустимые значения, если известны.
- Значение по умолчанию.
- Ограничения.
- Название параметра в конкретном API.
- Статус `deprecated`, если провайдер объявил параметр устаревшим (например, `frequency_penalty`/`presence_penalty` у DeepSeek) — UI визуально помечает такие параметры как `deprecated` по флагу от бэкенда, чтобы пользователь видел это; сам бэкенд `deprecated`-параметры не блокирует.

### **2.7. Стоимость и ограничения**

Предусмотреть хранение:

- Стоимости входных токенов.
- Стоимости выходных токенов.
- Стоимости кешированных токенов.
- Лимита контекста.
- Лимита output.
- Ограничений запросов (rate limits).
- Информации о прекращении поддержки модели.

Параллелизм запросов отсутствует by design: все LLM-вызовы сериализуются, поэтому лимиты параллельных запросов не хранятся.

Для `ModelPricing` дополнительно:

- Валюта.
- Единица тарификации (за токен, за запрос и т.п.).
- Время действия тарифа.
- Возможность изменения цены по времени суток (peak/off-peak, например у DeepSeek).
- Статус доступности цены `Status`: `PriceUnknown` (нулевое значение), `PriceKnown`, `PriceFree`. Отсутствие цены не означает бесплатную модель: `PriceFree` ставится только при явном подтверждении.

Денежные значения хранятся как decimal с явной валютой и единицей измерения — не `float64`, и без смешения валют без нормализации.

### **2.8. Модель `ModelInfo` — единое представление**

`ModelInfo` — корневая структура, объединяющая всё описанное выше. Её возвращает `GetModelInfo`, она хранится в профайле сессии (`SessionProfile`) и отдаётся в API — единый формат, без разных представлений в разных слоях:

```go
type ModelCapabilities map[string]CapabilityInfo
type ModelParameters map[string]ParamSpec

type ModelInfo struct {
    // Идентификация экземпляра
    Provider    string // "ollama" | "openrouter" | "deepseek" | "gemini"
    InstanceID  string // (provider, base_url)
    ModelID     string // ID модели у провайдера (нормализованный)
    BaseModelID string // базовая модель (Gemini baseModelId и т.п.)
    BaseURL     string
    Protocols   []string // "openai_chat" | "openai_responses" | "ollama" | "gemini_generate" | "anthropic_messages" | ...

    // Описание и жизненный цикл
    Name, Description              string
    Family, Architecture           string
    Version                        string
    Deprecated                     bool

    // Лимиты (§2.1): три хранимых поля + метод EffectiveMaxOutput
    Limits ModelLimits

    // Размерность embedding-вектора (`embedding_length` и т.п.);
    // 0 — неизвестна. Только для embedding-моделей.
    EmbeddingDimensions int

    // Возможности (§2.2–§2.5, §3).
    // Capabilities — ЕДИНСТВЕННЫЙ источник истины для флагов
    // ("completion", "tools", "thinking", "vision", "structured_outputs", ...).
    // Источник конкретной записи (provider_api/documented/probe) хранится внутри CapabilityInfo.
    Capabilities ModelCapabilities

    // Детали. Читаются только если соответствующий флаг в Capabilities == Supported.
    // Флаги поддержки в них не дублируются.
    Thinking   ThinkingCapabilities
    Tools      ToolCapabilities
    Modalities ModalityCapabilities

    // Параметры генерации (§2.6)
    Params ModelParameters

    // Стоимость (§2.7). Нулевое значение: Status == PriceUnknown.
    Pricing ModelPricing

    // Сырые/неизвестные дополнительные метаданные (§1.1)
    RawMetadata map[string]any

    // Свежесть
    FetchedAt       time.Time // когда получено
    ProviderVersion string    // версия сервера/API, если доступна
}
```

`InstanceID` критичен: одна и та же модель может быть подключена через двух провайдеров или через два разных `base_url` (например, официальный API и прокси) — это разные экземпляры с разными capabilities и pricing.

## **3. Трактовка отсутствия поля**

Единое правило для всех провайдеров: **отсутствие поля или элемента в списке ответа провайдера всегда означает `Unknown`**, а не `Unsupported` (дальше — проверенная таблица `documented` и тестовый запрос `probe`, см. [model_capabilities_task.md](model_capabilities_task.md); если тестирование показывает, что свойство или параметр недоступны, они получают статус `Unsupported` с `Source = probe`).

`Unsupported` на этапе `provider_api` ставится **только при явном отрицании** со стороны API провайдера:

| Провайдер | Правило |
| --------- | ------- |
| Ollama | Требуется ≥ v0.35.1. Возможность есть в списке `capabilities` → `Supported`; отсутствует в списке или `capabilities` отсутствует → `Unknown`. Объект `thinking` в `/api/show`: `values` только `[false]` → `Unsupported`; `[false, true]` или массив уровней → `Supported`; объект `thinking` отсутствует → определять по `capabilities`/`documented`/`probe`/`Unknown`. |
| OpenRouter | Параметр есть в `supported_parameters`, `image` есть в `architecture.input_modalities` или объект `reasoning` присутствует → `Supported`. Отсутствие параметра/поля в списке или объекте (в том числе у роутеров `openrouter/auto`, `openrouter/free`) → `Unknown` (далее `documented`/`probe`). |
| DeepSeek | Отсутствие поля или значения в списке (включая `context_window`, `max_output_tokens`, отсутствие `image` в `input_modalities`) → `Unknown`. Недостающие свойства и недоступные возможности (например, `embedding`) уточняются по `documented` и `probe`. |
| Gemini | Метод есть в `supportedGenerationMethods` → `Supported`; отсутствует в списке или поле `thinking` отсутствует → `Unknown` (далее `documented`/`probe`, не по имени модели). |
