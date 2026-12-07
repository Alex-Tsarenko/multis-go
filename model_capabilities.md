# **Подробный план реализации Model Capabilities**

**Цель:** реализовать автоматическое получение, хранение и использование информации о возможностях моделей для четырёх провайдеров: Ollama, OpenRouter, DeepSeek и Gemini.

План ориентирован на существующий Go-проект: нужно расширить текущие реализации `ollama.go`, `openrouter.go` и добавить аналогичные механизмы для остальных провайдеров.

## **1. Получение информации о моделях**

### **1.1. Ollama**

Использовать три API:

- `GET /api/tags` — список локальных моделей (в том числе `digest`).
- `POST /api/show` — подробная информация о каждой модели. Вызывается по одной модели, поэтому результат обязательно кешируется (§6) по ключу `digest`.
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

Важно: поле `capabilities` возвращается только свежими версиями Ollama. Правила достоверности для Ollama:

- Явное поле `capabilities` в ответе `/api/show` → `Supported`/`Unsupported` с `Confirmed`, источник `provider_api`.
- Проверенная таблица совместимости конкретной модели и версии → `Confirmed`, источник `documented`.
- Определение по `details.family`, `model_info` и `parameters` → только `Inferred`.
- Отсутствие достоверной информации → `Unknown`.

`Inferred` нельзя использовать для жёсткого запрета возможности — только для предупреждений и сортировки.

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
- Поддерживаемые уровни и возможность включения/отключения: актуальный `/api/show` возвращает объект `thinking` с полями `values` (булевы `[false, true]`, `[false]` или строковые уровни вроде `["low", "medium", "high"]`) и `default` → `Confirmed`, источник `provider_api`. Если объект `thinking` отсутствует (старая версия Ollama), уровни и способ отключения брать из проверенной таблицы совместимости (`documented`), иначе `Unknown`.

Сохранять исходные `template`, `parameters`, `model_info` в `RawMetadata` (§2.8) для последующего анализа и совместимости. Версию сервера (`/api/version`) и `digest` модели (`/api/tags`) извлекать обязательно — они нужны для инвалидации кеша и сопоставления с таблицами совместимости.

Примечание: `OllamaClient` в проекте уже использует native `POST /api/chat` и передаёт `options.num_ctx` per-request.

Типы сессий (`two_sessions.md`) используют разные endpoint'ы Ollama: `contextual` — `/api/chat`, `oneshot` — `/api/generate`, `decision` — `/v1/systemone`, `embedding` — `/api/embed`. `/v1/systemone` требует Ollama ≥ v0.35.0 (изображения для Clef — ≥ v0.35.1): версию из `/api/version` проверять при создании `decision`-сессии.

Источник: [Ollama API](https://docs.ollama.com/api), [System One API](https://docs.ollama.com/api/systemone).

### **1.2. OpenRouter**

Использовать:

- `GET /api/v1/models`.
- `GET /api/v1/models/{author}/{slug}/endpoints` — подробная информация об endpoint-провайдерах. Вызывается по запросу для конкретной модели (Фаза 4), а не при построении списка.

Переработать существующий `OpenRouterClient.ListModels`: сейчас при наличии `models` в `.providers` (`fallbackModels`) он делает ранний `return` без обращения к `/models`. Discovery должен запрашивать `/api/v1/models`, а список из `.providers` использовать как фильтр (белый список) и fallback при недоступности API (§7.3).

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

Поле `reasoning` у не-reasoning моделей и у динамических роутеров (`openrouter/auto`, `openrouter/free`) отсутствует. Как трактовать отсутствие — см. §3.3.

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

- OpenAI Chat Completions — единственный протокол DeepSeek, используемый проектом сейчас.
- OpenAI Responses API.
- Anthropic Messages API.

Примечание: проект работает только через `/chat/completions`. Responses и Anthropic Messages описываются в модели данных как профили протоколов (§4), но их реализация — отдельная задача. Перед включением в модель необходимо проверить фактическую поддержку каждого протокола в документации DeepSeek; неподтверждённые протоколы не считать доступными.

**Особенности протоколов**

- `api_capabilities.anthropic_messages.system_prompt_update`.
- `api_capabilities.anthropic_messages.tool_update`.

Нужно предусмотреть возможность добавления новых протоколов и новых полей capabilities без изменения общей архитектуры.

**Дополнительные возможности**

- Function Calling.
- Structured Output.
- JSON Output.
- Streaming.
- Vision (из `input_modalities`).

Важно: не все эти функции представлены отдельными полями в `/models`. Для них использовать официальные таблицы совместимости и спецификации соответствующих API, а не выдавать неподтверждённые значения за результаты discovery.

**Вне scope:** FIM и Chat Prefix Completion — агент их не использует.

**Embeddings:** у DeepSeek нет embedding API, поэтому capability `embedding` — `Unsupported`, а создание `embedding`-сессии для DeepSeek отклоняется (`two_sessions.md`).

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

- `EffectiveMaxOutput(promptTokens int) int` — метод `ModelLimits`: фактически доступный output с учётом уже отправленных входных токенов. Если `MaxInputTokens > 0` и `promptTokens >= MaxInputTokens`, возвращает `0`. Иначе берёт `MaxOutputTokens` (если `> 0`) и ограничивает сверху величиной `max(0, ContextWindow - promptTokens)` (если `ContextWindow > 0`, т.к. `ContextWindow` — общий лимит input+output; у Gemini `inputTokenLimit` пишется в `MaxInputTokens`, а не в `ContextWindow`). Метод учитывает только известные (ненулевые) значения и никогда не возвращает отрицательное число. `promptTokens` — оценка: у Ollama и DeepSeek нет эндпоинта подсчёта токенов, поэтому используется оценочный счётчик; у Gemini есть `countTokens`.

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
- Числовой бюджет (Gemini `thinkingBudget`): минимум, максимум, значение по умолчанию и специальные значения («выключено», «динамический»), если они есть. Уровни и бюджет — разные механизмы, хранятся раздельно.
- Уровень по умолчанию.
- Передача уровня в API.
- Получение reasoning в ответе.
- Получение reasoning отдельно от обычного текста.
- Подсчёт reasoning tokens, если доступно.

Важно разделять возможность модели рассуждать и возможность API возвращать reasoning пользователю.

### **2.4. Tools / Function Calling**

Факт поддержки Function Calling хранится в `Capabilities["tools"]` (§2.8). В `ToolCapabilities` предусмотреть детали:

- Поддержку нескольких инструментов.
- Автоматический выбор инструмента.
- Принудительный выбор инструмента.
- Запрет вызова инструментов.
- Параллельные вызовы инструментов.
- Изменение набора инструментов в ходе диалога.
- Динамическую загрузку инструментов, если поддерживается.
- Поддержку JSON Schema для параметров инструментов.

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
- `repetition_penalty`;
- `response_format`;
- `structured_outputs`;
- `tool_choice`;
- `reasoning_effort`.

Для каждого параметра предусмотреть:

- Поддерживается ли он (`Support` + `Confidence`).
- Допустимые значения, если известны.
- Значение по умолчанию.
- Ограничения.
- Название параметра в конкретном API.
- Статус `deprecated`, если провайдер объявил параметр устаревшим (например, `frequency_penalty`/`presence_penalty` у DeepSeek) — такие параметры не предлагать в UI.

### **2.7. Стоимость и ограничения**

Предусмотреть хранение:

- Стоимости входных токенов.
- Стоимости выходных токенов.
- Стоимости кешированных токенов.
- Лимита контекста.
- Лимита output.
- Ограничений запросов.
- Ограничений параллельных запросов, если доступны.
- Информации о прекращении поддержки модели.

Для `ModelPricing` дополнительно:

- Валюта.
- Единица тарификации (за токен, за запрос и т.п.).
- Время действия тарифа.
- Возможность изменения цены по времени суток (peak/off-peak, например у DeepSeek).
- Статус доступности цены `Status`: `PriceUnknown` (нулевое значение), `PriceKnown`, `PriceFree`. Отсутствие цены не означает бесплатную модель: `PriceFree` ставится только при явном подтверждении.

Денежные значения хранятся как decimal с явной валютой и единицей измерения — не `float64`, и без смешения валют без нормализации.

### **2.8. Модель `ModelInfo` — единое представление**

`ModelInfo` — корневая структура, объединяющая всё описанное выше. Её возвращают `GetModelInfo`, REST-эндпоинт и `MultiProviderClient` — единый формат, без разных представлений в разных слоях:

```go
type ModelCapabilities map[string]CapabilityInfo
type ModelParameters map[string]ParamSpec

type ModelInfo struct {
    // Идентификация экземпляра
    Provider    string // "ollama" | "openrouter" | "deepseek" | "gemini"
    InstanceID  string // (provider, base_url) — см. §7.3
    ModelID     string // ID модели у провайдера (нормализованный)
    BaseModelID string // базовая модель (Gemini baseModelId и т.п.)
    BaseURL     string
    Protocol    string // "openai_chat" | "ollama" | "gemini_generate" | ...

    // Описание и жизненный цикл
    Name, Description                         string
    Family, Architecture, ParameterSize, Quantization string
    Version                                   string
    KnowledgeCutoff                           string
    ExpirationDate                            string
    Deprecated                                bool

    // Лимиты (§2.1): три хранимых поля + метод EffectiveMaxOutput
    Limits ModelLimits

    // Возможности (§2.2–§2.5, §3).
    // Capabilities — ЕДИНСТВЕННЫЙ источник истины для флагов
    // ("completion", "tools", "thinking", "vision", "structured_outputs", ...).
    // Источник конкретной записи (provider_api/documented/config) хранится внутри CapabilityInfo.
    Capabilities ModelCapabilities

    // Детали. Читаются только если соответствующий флаг в Capabilities == Supported.
    // Флаги поддержки в них не дублируются.
    Thinking   ThinkingCapabilities
    Tools      ToolCapabilities
    Modalities ModalityCapabilities

    // Параметры генерации (§2.6)
    Params ModelParameters

    // Протоколы (§4)
    Protocols map[string]ProtocolCapabilities

    // Стоимость (§2.7). Нулевое значение: Status == PriceUnknown.
    Pricing ModelPricing

    // Сырые/неизвестные дополнительные метаданные (§1.1, §8)
    RawMetadata map[string]any

    // Свежесть (§6)
    FetchedAt            time.Time // когда получено из API
    LastSuccessfulUpdate time.Time
    ProviderVersion      string    // версия сервера/API, если доступна
    ModelDigest          string    // digest модели, если доступен (Ollama)
}
```

`InstanceID` критичен: одна и та же модель может быть подключена через двух провайдеров или через два разных `base_url` (например, официальный API и прокси) — это разные экземпляры с разными capabilities и pricing.

## **3. Система определения достоверности**

### **3.1. Два измерения**

«Поддерживается ли возможность» и «насколько мы уверены» — **два разных измерения**. Хранить их раздельно:

```go
type Support int

const (
    Unknown Support = iota
    Unsupported
    Supported
)

type Confidence int

const (
    Unverified Confidence = iota
    Inferred
    Confirmed
)

type CapabilityInfo struct {
    Support    Support
    Confidence Confidence
    Source     string // "provider_api" | "documented" | "config" | "runtime"
}
```

Правила `Support`:

- `Supported` — возможность есть.
- `Unsupported` — провайдер или документация явно сообщили об отсутствии.
- `Unknown` — информации недостаточно.

Правила `Confidence`:

- `Confirmed` — провайдер явно подтвердил через API или документированную таблицу совместимости.
- `Inferred` — предположение по косвенным признакам (имя модели, семейство, шаблон, поведение API).
- `Unverified` — данных нет или они частичные.

Примеры комбинаций: `Supported+Confirmed` (API сказал «умеет»), `Supported+Inferred` (предполагаем), `Unsupported+Confirmed` (API сказал «не умеет»), `Unknown+Unverified` (нет данных).

Значение `Unsupported+Inferred` допустимо как «мягкий минус»: оно порождает предупреждение и влияет на сортировку, но **никогда не блокирует запрос**. Блокирующие проверки (§5) срабатывают только при `Unsupported+Confirmed`.

### **3.2. Источники информации**

- `provider_api` — ответ API провайдера.
- `documented` — официальная документация и проверенная таблица совместимости.
- `config` — конфигурация модели (`.providers`).
- `runtime` — результаты runtime validation (§9).

Это позволяет отличать официальные сведения от предположений и результатов практической проверки.

### **3.3. Правила трактовки отсутствия поля**

По умолчанию отсутствие поля → `Unknown+Unverified`. Исключения — только там, где провайдер явно задаёт семантику отсутствия или где список заведомо исчерпывающий:

| Провайдер | Правило |
| --------- | ------- |
| Ollama | Поле `capabilities` отсутствует (старая версия) → `Unknown`. Возможность в списке → `Supported+Confirmed`; список есть, возможности в нём нет → `Unsupported+Confirmed`. Объект `thinking` в `/api/show`: `values` только `[false]` → `Unsupported+Confirmed`; `[false, true]` или массив уровней → `Supported+Confirmed`; объект `thinking` отсутствует → определять по `capabilities`/`documented`/`Unknown`. |
| OpenRouter, параметры | Параметр есть в `supported_parameters` → `Supported+Confirmed`. Список непустой, параметра в нём нет → `Unsupported+Confirmed`. Список отсутствует или пуст → `Unknown`. |
| OpenRouter, reasoning | Объект `reasoning` есть → `Supported+Confirmed`. Объекта нет у обычной модели, при этом `supported_parameters` непустой и не содержит `reasoning`/`include_reasoning` → `Unsupported+Confirmed`. Объекта нет у роутера (`openrouter/auto`, `openrouter/free`) → `Unknown`. |
| DeepSeek | Необязательные поля (`context_window`, `max_output_tokens` и др.) отсутствуют → `Unknown`. Если `input_modalities` присутствует, отсутствие в нём `image` → `Unsupported+Confirmed`. Возможности, которых нет в `/models`, берутся из `documented`. |
| Gemini | Поле `thinking` отсутствует → `Unknown`. Метод есть в `supportedGenerationMethods` → `Supported+Confirmed`; список есть, метода в нём нет → `Unsupported+Confirmed`. Остальное — из `documented`, не по имени модели. |

### **3.4. Слияние источников и конфликты**

Когда по одной возможности есть данные из нескольких источников:

1. Приоритет источников: `provider_api` > `documented` > `config`. Внутри одного источника выше `Confirmed`, затем `Inferred`, затем `Unverified`.
2. `runtime` не перезаписывает остальные источники. Расхождение между заявленным и фактическим поведением фиксируется отдельно и показывается как предупреждение.
3. Автоматически `Support` меняется только на `Unknown` и только после повторяемого воспроизведения расхождения (порог настраивается). Одна ошибка ничего не меняет (§9). В `Unsupported+Confirmed` значение может перейти только из `provider_api` или `documented`.
4. `config` (`.providers`) не переопределяет capabilities (§7.3).

## **4. Привязка возможностей к API-протоколам**

Одна модель может иметь разные возможности в зависимости от способа обращения.

Поэтому предусмотреть отдельные профили:

- OpenAI Chat Completions.
- OpenAI Responses API.
- Anthropic Messages API.
- Native Ollama API (`/api/chat`, `/api/generate`, `/api/embed`).
- Ollama System One API (`/v1/systemone`): без потока, без параметров генерации и `num_ctx`.
- Gemini GenerateContent API.
- Embedding API провайдеров (Gemini `embedContent`, OpenAI-совместимый `/embeddings` — где поддерживается).
- Gemini Interactions API.

Для каждого профиля хранить:

1. Поддерживаемые функции.
2. Названия параметров.
3. Допустимые значения.
4. Ограничения.
5. Особенности передачи истории диалога.
6. Особенности передачи и получения tool calls.
7. Формат reasoning.
8. Особенности streaming.

**Важно:** capabilities модели и capabilities протокола должны храниться раздельно.

Для Ollama профили Native и OpenAI-compatible различаются возможностями (например, способ задания `num_ctx`). Текущий `OllamaClient` использует native `POST /api/chat` и уже передаёт `options.num_ctx` в запросе.

## **5. Использование возможностей при формировании запросов**

Полученные сведения должны реально влиять на работу приложения.

Запрограммировать:

1. Автоматический выбор поддерживаемого режима thinking.
2. Автоматическую передачу допустимого `reasoning_effort`.
3. Отключение thinking, если это требуется пользователем и поддерживается. Если reasoning обязателен (`mandatory`), не отправлять значение «выключено» и вернуть понятное сообщение.
4. Проверку поддержки tools перед передачей инструментов.
5. Проверку поддержки `tool_choice`.
6. Проверку поддержки JSON и Structured Output.
7. Проверку мультимодальных входных данных.
8. Проверку максимального контекста.
9. Проверку максимального output (`EffectiveMaxOutput`).
10. Проверку параметров генерации.
11. Выбор подходящего API-протокола.
12. Исключение неподдерживаемых параметров из запросов.
13. Проверку соответствия модели типу сессии при её создании (`two_sessions.md`): `embedding` — capability `embedding`, `decision` в Ollama — decision-модель, `contextual`/`oneshot` — `completion`.

Блокирующее поведение (отказ, исключение параметра) допустимо только при `Unsupported+Confirmed`. При `Unsupported+Inferred`, `Unknown` и `Unverified` — предупреждение и безопасная обработка: не делать автоматический вывод об отсутствии возможности и возвращать понятную ошибку только при реальной несовместимости.

## **6. Обновление и хранение информации**

Данные запрашиваются **только по требованию и всегда для одной модели**: при первом обращении, которому они нужны (`GET /models/info?model=<id>`, выбор модели, создание сессии). Массового получения характеристик всех моделей, опроса при старте сервера, при подключении провайдера и фонового обновления нет.

Если API провайдера не умеет отдавать одну модель (OpenRouter `/api/v1/models`, DeepSeek `/models`), каталог запрашивается одним запросом и из него берётся нужная модель. Ollama: `/api/show` для этой модели и `/api/tags` (один запрос) для её `digest`. Gemini: `/v1beta/models/{model}`.

Реализовать:

- Получение списка моделей и подробных характеристик по запросу.
- Кеширование capabilities в памяти с TTL. Без кеша каждый `GET /models/info` и каждое создание сессии будут заново вызывать API провайдера. Ключ: `InstanceID` + `ModelID`, для Ollama дополнительно `ModelDigest` и версия сервера. Персистентный кеш не нужен: после перезапуска данные снова запрашиваются при первом обращении.
- Повторный запрос после истечения TTL или при смене `digest`/версии сервера Ollama. Изменения характеристик и удаление модели обнаруживаются при таком повторном запросе.
- Обработку недоступности API (при ошибке отдавать последнее успешное значение из кеша с пометкой устаревания).
- Обработку частично заполненных ответов.
- Логирование ошибок получения метаданных.
- Хранение метаданных свежести: `FetchedAt`, `LastSuccessfulUpdate`, `ProviderVersion`, `ModelDigest` — для корректной работы с устаревшим кешем и инвалидации при смене версии сервера/модели.

## **7. Архитектурная привязка к проекту**

### **7.1. Размещение кода и зависимости**

По правилам проекта `Multis.Agent.Runtime` не зависит от `Multis.Agent.Providers`. Поэтому:

- Общие структуры (`ModelInfo`, `ModelCapabilities`, `ModelLimits`, `ModelParameters`, `ParamSpec`, `ThinkingCapabilities`, `ToolCapabilities`, `ModalityCapabilities`, `ProtocolCapabilities`, `ModelPricing`, `CapabilityInfo`, `Support`, `Confidence`) размещаются в `models/` — это общий слой данных без зависимостей.
- Интерфейс `CapabilitiesProvider` (единственный метод `GetModelInfo(ctx, model)` — данные одной модели) определяется **строго в `runtime/`** — именно Runtime его потребляет (по аналогии с тем, как `providers/client.go` зеркалит `AIClient` и опциональные интерфейсы вроде `ModelLister`). В `models/` — только структуры данных, без интерфейсов.
- Реализации адаптеров — в `providers/` (`ollama.go`, `openrouter.go`, `deepseek.go`, `gemini.go`), каждый реализует интерфейс.
- `MultiProviderClient` маршрутизирует `GetModelInfo` через `modelToClient`.
- Runtime при формировании запросов обращается к capabilities только через интерфейс, переданный в `Agent`, — без прямых импортов `providers`. Важно: сейчас `Agent` (`runtime/agent.go`) не хранит имя текущей модели (в `app/handlers.go` вызывается `WithModel`, а `MultiProviderClient.WithModel` возвращает клиент конкретного провайдера), поэтому до Фазы 3 нужно либо передавать `model` в `Agent` (или `Run`), либо предусмотреть метод получения `ModelInfo` для привязанной к клиенту модели без аргумента `model`.

### **7.2. API и UI контракт**

- REST-эндпоинт `GET /models/info` (в стиле существующих `/models`, `/models/unload` в `app/server.go`, без префикса `/api`) принимает параметр `model` (`GET /models/info?model=<id>`) и возвращает `ModelInfo` одной модели. Схемы запросов/ответов добавляются в `typespec.tsp`, описание — в `specs.md`.
- UI (`cmd/ui/*`): при выборе модели UI запрашивает её `ModelInfo` и показывает бейджи/тултипы — контекстное окно, thinking, tools, источник и достоверность (`Support`/`Confidence` из §3).
- SSE-событие для capabilities не требуется — это данные конфигурации, а не поток.

### **7.3. Слияние с `.providers`**

Конфиг `.providers` и API-discovery имеют разные роли:

- `models` в `.providers` — белый список: фильтрует, какие модели показывать, но не переопределяет их характеристики (при этом discovery всё равно обращается к API провайдера, а список из `.providers` служит фильтром и fallback при ошибке API).
- `base_url`, `api_key` — параметры подключения, не capabilities. Уникальная пара `(provider, base_url)` формирует `InstanceID` в `ModelInfo` — одна модель через два endpoint'а это два разных экземпляра. Ключ API в идентификатор не входит (это секрет). Ограничение текущей кодовой базы: `ProvidersConfig.Providers`, `MultiProviderClient.clients`/`modelToClient`, дедупликация в `ListModels` и `CreateSessionRequest.Model` сейчас адресуют модели только строкой `ModelID` и одним именем провайдера; поддержка нескольких экземпляров одной модели требует расширения адресации (см. §12).
- `num_ctx` в `.providers` не задаётся: он передаётся в запросе создания сессии (`two_sessions.md`) и уходит в native Ollama-запросы как `options.num_ctx`. Capabilities (`context_length` из discovery) используются для валидации (предупреждение, если `num_ctx` превышает максимум модели) и отображения.
- Модель из `.providers`, отсутствующая в каталоге API провайдера, не отсекается: её capabilities помечаются `Unknown`/`Unverified`, UI показывает их без бейджей.
- Кастомный `base_url` (прокси, локальный endpoint) может не поддерживать discovery-endpoint — в этом случае capabilities = `Unknown`, без ошибок.

### **7.4. Поэтапность реализации**

Полный объём документа — это целевая архитектура, а не один инкремент. Фазы:

- **Фаза 1 (MVP):** общие структуры + достоверность; `GetModelInfo` для Ollama и OpenRouter; минимальный in-memory кеш (§6); цены OpenRouter из `/models` (приходят бесплатно); эндпоинт `GET /models/info`; бейджи выбранной модели в UI (context, thinking, tools). Только эти два провайдера — чёткая граница MVP.
- **Фаза 2:** DeepSeek (включая `effort.supported_levels` и документированные цены с peak/off-peak), Gemini (включая различие `thinkingBudget`/`thinkingLevel`).
- **Фаза 3:** использование capabilities при формировании запросов (клампинг параметров, отключение неподдерживаемых).
- **Фаза 4:** protocol profiles (§4), OpenRouter endpoints-роутинг и тарифы endpoint-провайдеров, расчёт стоимости, runtime validation, полная тест-матрица.

## **8. Организация Go-кода**

Предусмотреть следующие компоненты.

### **Общие структуры**

Размещаются в `models/` (§7.1), включая определённые в §2–§3:

- `ModelInfo` — единое представление модели (§2.8): идентификация экземпляра, лимиты, capabilities, параметры, протоколы, pricing, метаданные свежести.
- `ModelCapabilities` — `map[string]CapabilityInfo`, единственный источник истины о поддержке возможностей.
- `ModelLimits` — поля `ContextWindow`, `MaxInputTokens`, `MaxOutputTokens` и метод `EffectiveMaxOutput(promptTokens)` (§2.1).
- `ModelParameters` (`map[string]ParamSpec`) / `ParamSpec` — поддерживаемые параметры генерации (§2.6), включая статус `deprecated`.
- `ThinkingCapabilities` — детали thinking (§2.3): уровни как строки, числовой бюджет, `Mandatory`.
- `ToolCapabilities` — детали Function Calling (§2.4).
- `ModalityCapabilities` — мультимодальность (§2.5).
- `ProtocolCapabilities` — возможности конкретного API-протокола (§4).
- `ModelPricing` — стоимость с валютой, единицей тарификации, статусом цены и time-of-day тарифами (§2.7).
- `CapabilityInfo` — `Support` + `Confidence` + `Source` (§3).
- `Support`, `Confidence` — перечисления достоверности (§3).

### **Адаптеры провайдеров**

- `OllamaCapabilities`.
- `OpenRouterCapabilities`.
- `DeepSeekCapabilities`.
- `GeminiCapabilities`.

Каждый адаптер должен:

1. Получать данные через API.
2. Разбирать JSON.
3. Проверять наличие полей и применять правила §3.3.
4. Преобразовывать данные в общую структуру.
5. Сохранять неизвестные дополнительные характеристики.
6. Обрабатывать ошибки и несовместимость версий API.

## **9. Runtime validation**

Предусмотреть проверку возможностей непосредственно при работе с моделями:

- Проверять ошибки неподдерживаемых параметров.
- Обнаруживать несовместимость форматов запросов.
- Обрабатывать ошибки Function Calling.
- Проверять ошибки Structured Output.
- Обрабатывать ограничения контекста.
- Фиксировать расхождения между заявленными и фактическими возможностями (правила — §3.4).
- Не изменять автоматически capabilities на основании одной случайной ошибки.

## **10. Тестирование**

Для каждого провайдера реализовать:

- Тесты разбора JSON.
- Тесты заполненных и отсутствующих полей (по таблице §3.3).
- Тесты неизвестных значений.
- Тесты нормализации возможностей (в том числе `ModelID` Gemini без префикса `models/`, цен OpenRouter как decimal).
- Тесты ограничений контекста и `EffectiveMaxOutput`.
- Тесты thinking (уровни, бюджет, `Mandatory`).
- Тесты Function Calling.
- Тесты мультимодальности.
- Тесты параметров генерации.
- Тесты ошибок API.

Общие тесты:

- Слияние источников и конфликты (§3.4).
- Слияние с `.providers` (§7.3): белый список, модель вне каталога, кастомный `base_url`.
- Роутинг `GetModelInfo` в `MultiProviderClient`.
- REST-эндпоинт `GET /models/info`.
- Инвалидация кеша при смене версии сервера и `digest`.

Дополнительно проверить реальные запросы к каждому провайдеру. Такие тесты выносятся за build-tag или env-флаг и не запускаются в обычном прогоне без ключей.

## **11. Критерии завершения**

Критерии разделены по фазам (§7.4).

**Фаза 1 (MVP):**

- Структуры `ModelInfo`, `CapabilityInfo` и перечисления `Support`/`Confidence` реализованы в `models/`; интерфейс `CapabilitiesProvider` — в `runtime/`.
- Ollama и OpenRouter возвращают `ModelInfo` через `GetModelInfo`; `MultiProviderClient` маршрутизирует вызовы.
- Работает минимальный in-memory кеш; повторный `GET /models/info` для той же модели не вызывает `/api/show` заново.
- `GET /models/info` описан в `typespec.tsp` и `specs.md`, отдаёт capabilities одной указанной модели.
- UI отображает бейджи capabilities выбранной модели.
- Модели из `.providers` без данных в API помечаются `Unknown` и не ломают UI.
- Неизвестные возможности не трактуются как неподдерживаемые.

**Фазы 2–4 (полный объём):**

- Все четыре провайдера автоматически получают capabilities.
- Список моделей содержит подробные характеристики.
- Возможности нормализованы в единую структуру.
- Thinking работает с учётом возможностей конкретной модели.
- Tools работают с учётом возможностей модели и протокола.
- Поддерживается мультимодальность.
- Учитываются ограничения контекста и output.
- Учитываются параметры генерации.
- Учитываются Structured Output и JSON Mode.
- Учитывается стоимость моделей.
- Метаданные запрашиваются по требованию и обновляются по TTL.
- Добавлены автоматические тесты.

**Рекомендуемый порядок разработки:**

1. Общие структуры и механизм нормализации (§2–§3) — размещение в `models/`.
2. Интерфейс `CapabilitiesProvider` и роутинг в `MultiProviderClient` (§7.1).
3. Ollama → OpenRouter → кеш + эндпоинт + UI (Фаза 1).
4. DeepSeek → Gemini (Фаза 2).
5. Использование capabilities в запросах (Фаза 3).
6. Protocol profiles, endpoint-тарифы, runtime validation, тесты (Фаза 4).

*Примечание:* DeepSeek `/models` возвращает `context_window`, `max_output_tokens`, модальности, уровни thinking и некоторые протокольные возможности, но не все перечисленные функции генерации. Их нельзя автоматически считать обнаруженными через этот endpoint.

## **12. Открытые вопросы**

1. **Адресация экземпляров при одинаковом `ModelID` и разных ключах / `base_url`.** Для OpenRouter и подобных сервисов набор доступных моделей зависит от ключа, а одна модель может быть доступна через разные `base_url` или провайдеры. Сейчас `.providers`, `MultiProviderClient.modelToClient` и `CreateSessionRequest.Model` используют только голый `ModelID`. Нужно решить до поддержки нескольких инстансов (§7.3), вводить ли явное имя подключения в `.providers` и составной идентификатор в API/UI.
