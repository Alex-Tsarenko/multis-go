import "@typespec/http";
import "@typespec/rest";

using TypeSpec.Http;
using TypeSpec.Rest;

@service({
  title: "Multis.Agent API",
  version: "1.0.0",
})
@server("http://localhost:8080", "Локальный сервер")
namespace MultisAgent {
  #region Models

  enum SessionStatus {
    idle: "idle",
    running: "running",
    stopped: "stopped",
    error: "error",
  }

  /** Вид сессии; задаётся в профайле сессии (`SessionProfile`) и не меняется (two_sessions.md). */
  enum SessionType {
    /** С контекстом: агентная сессия (ReAct-цикл с инструментами). Ollama: /api/chat. */
    contextual: "contextual",
    /** Без контекста. Ollama: /api/generate. */
    oneshot: "oneshot",
    /** Без контекста, структурированные решения. Ollama: /v1/systemone. */
    decision: "decision",
    /** Векторные представления текста. Ollama: /api/embed. */
    embedding: "embedding",
  }

  enum FinishReason {
    stop: "stop",
    max_steps: "max_steps",
    loop_detected: "loop_detected",
    error: "error",
  }

  enum SecurityMode {
    default: "default",
    ask: "ask",
    auto: "auto",
  }

  model PromptHistoryItem {
    id: string;
    session_id?: string;
    prompt: string;
    created_at: utcDateTime;
  }

  model AppSettings {
    security_mode?: SecurityMode;
  }

  model UpdateAppSettingsRequest {
    security_mode?: SecurityMode;
  }

  model SessionMessage {
    role: string;
    content: string;
    time: utcDateTime;
  }

  /**
   * Параметры генерации. Передаются в запросе и сохраняются в сессии до следующего изменения;
   * `null` удаляет параметр из сессии. Значений по умолчанию у сервера нет: параметр,
   * не заданный в сессии, провайдеру не передаётся.
   * Для Ollama-сессии `decision` не принимаются (400).
   */
  model GenerationParams {
    temperature?: float64 | null;
    top_k?: int32 | null;
    top_p?: float64 | null;
    /** Ollama: `num_predict`. */
    max_tokens?: int32 | null;
    stop?: string[] | null;
    seed?: int32 | null;
    /** `"json"` или JSON-схема (для `contextual` и `oneshot`; для не-Ollama `decision` задаётся в каждом запросе отдельно в `TextDecisionRequest` и не сохраняется в сессии). */
    format?: "json" | Record<unknown> | null;
    /** `true`/`false` или уровень (`"low"`, `"medium"`, `"high"`) — по ThinkingCapabilities модели. Передаётся провайдеру как есть. */
    think?: boolean | string | null;
    logprobs?: boolean | null;
    top_logprobs?: int32 | null;
  }

  /** Параметры эмбеддинга; сохраняются в сессии так же, как GenerationParams. */
  model EmbeddingParams {
    dimensions?: int32 | null;
    truncate?: boolean | null;
  }

  enum CapabilitySupport {
    supported: "supported",
    unsupported: "unsupported",
    unknown: "unknown",
  }

  /** Откуда получено значение capability (model_capabilities_task.md). */
  enum CapabilitySource {
    /** Ответ API провайдера. */
    provider_api: "provider_api",
    /** Проверенная таблица совместимости. */
    documented: "documented",
    /** Тестовый запрос к модели. */
    probe: "probe",
  }

  model CapabilityInfo {
    support: CapabilitySupport;
    /** Метод, давший значение; отсутствует, если свойство вообще не оценивалось. */
    source?: CapabilitySource;
  }

  #region ModelInfo

  /** Лимиты контекста и генерации (model_capabilities.md §2.1). */
  model ModelLimits {
    /** Общий размер контекста (может включать input+output). */
    context_window?: int32;
    max_input_tokens?: int32;
    max_output_tokens?: int32;
  }

  /** Детали thinking; читаются только если `capabilities["thinking"]` — supported (model_capabilities.md §2.3). */
  model ThinkingCapabilities {
    /** Отключить reasoning нельзя. */
    mandatory?: boolean;
    /** Уровни — строки, набор определяется провайдером. */
    levels?: string[];
    default_level?: string;
    /** API возвращает reasoning в ответе. */
    returns_reasoning?: boolean;
  }

  /** Детали function calling; читаются только если `capabilities["tools"]` — supported (§2.4). */
  model ToolCapabilities {
    parallel_calls?: boolean;
    forced_choice?: boolean;
    no_tools?: boolean;
    dynamic_loading?: boolean;
    parameters_schema?: boolean;
  }

  /** Мультимодальность: вход и выход разделены (§2.5). */
  model ModalityCapabilities {
    input?: string[];
    output?: string[];
  }

  /** Параметр генерации (§2.6). */
  model ParamSpec {
    support: CapabilitySupport;
    source?: CapabilitySource;
    /** Имя параметра в конкретном API. */
    api_name?: string;
    default?: unknown;
    /** Допустимые значения и ограничения, если известны. */
    values?: unknown;
    constraints?: Record<unknown>;
    /** Устаревший параметр: визуализируется в UI как `deprecated`, бэкендом не блокируется. */
    deprecated?: boolean;
  }

  /** Стоимость и тарифы (§2.7). Цены — decimal строками. */
  model ModelPricing {
    status: "price_unknown" | "price_known" | "price_free";
    currency?: string;
    /** Единица тарификации: "per_token", "per_request" и т.п. */
    unit?: string;
    input?: string;
    output?: string;
    cache_read?: string;
    cache_write?: string;
    /** Peak/off-peak тарифы, если провайдер их различает. */
    peak_input?: string;
    peak_output?: string;
  }

  /**
   * Единое представление возможностей модели (model_capabilities.md §2.8).
   * `capabilities` — единственный источник истины для флагов поддержки.
   */
  model ModelInfo {
    /** Идентификация экземпляра: одна модель у разных провайдеров/base_url — разные экземпляры. */
    provider: string;
    instance_id: string;
    /** ID модели у провайдера (нормализованный). */
    model_id: string;
    base_model_id?: string;
    base_url?: string;
    /** Поддерживаемые профили протокола: "openai_chat", "openai_responses", "ollama", "gemini_generate", "anthropic_messages", ... */
    protocols?: string[];

    name?: string;
    description?: string;
    family?: string;
    architecture?: string;
    version?: string;
    deprecated?: boolean;

    limits?: ModelLimits;
    capabilities: Record<CapabilityInfo>;
    thinking?: ThinkingCapabilities;
    tools?: ToolCapabilities;
    modalities?: ModalityCapabilities;
    /** Размерность embedding-вектора (`embedding_length` и т.п.); только для embedding-моделей. */
    embedding_dimensions?: int32;
    params?: Record<ParamSpec>;
    pricing?: ModelPricing;
    raw_metadata?: Record<unknown>;

    /** Когда получены сведения. */
    fetched_at: utcDateTime;
    /** Версия сервера/API провайдера, если доступна. */
    provider_version?: string;
  }

  #endregion

  /** Профайл сессии: вид, модель и её возможности. После создания не меняется. */
  model SessionProfile {
    id: string;
    type: SessionType;
    /** `provider/model`. */
    model: string;
    /** Только для Ollama: максимальный `num_ctx` сессий этого типа. Нет — неизвестен. */
    max_ctx?: int32;
    /** Полные сведения о модели (model_capabilities.md §2.8). */
    model_info: ModelInfo;
    /** `false`, если провайдер профайла удалён из `.providers` или изменился его `base_url`. */
    valid: boolean;
    /** Причина невалидности (присутствует только если `valid == false`). */
    invalid_reason?: string;
    created_at: utcDateTime;
  }

  model CreateSessionProfileRequest {
    type: SessionType;
    /**
     * `provider/model`, обязателен; модели по умолчанию нет.
     * Разделитель — первый `/` (имена моделей сами могут содержать `/`).
     */
    model: string;
  }

  model Session {
    id: string;
    session_profile_id: string;
    /** Копия из профайла сессии. */
    type: SessionType;
    /** `provider/model`, копия из профайла сессии. */
    model: string;
    /** Только для Ollama. */
    num_ctx?: int32;
    /** Текущие сохранённые параметры. */
    params?: GenerationParams | EmbeddingParams;
    /** Только для `contextual`. */
    max_steps?: int32;
    /** Только для `contextual`. */
    workspace?: string;
    /** Только для `contextual`. */
    security_mode?: SecurityMode;
    status: SessionStatus;
    messages?: SessionMessage[];
    created_at: utcDateTime;
  }

  model CreateSessionRequest {
    /** Профайл сессии: вид, модель и capabilities берутся из него. */
    session_profile_id: string;
    /**
     * Только для Ollama, после создания не меняется. `contextual` — обязателен;
     * `oneshot`, `embedding` — необязателен; `decision` — не принимается.
     * Больше `max_ctx` профайла сессии — 400; если `max_ctx` нет, не проверяется.
     */
    @minValue(1)
    num_ctx?: int32;
    /** Только для `contextual` (по умолчанию `50`); для остальных видов не принимается (`400`). */
    @minValue(1)
    max_steps?: int32;
    /** Только для `contextual`, обязателен для него; для остальных видов не принимается (`400`). */
    workspace?: string;
    /** Только для `contextual` (по умолчанию `default`); для остальных видов не принимается (`400`). */
    security_mode?: SecurityMode;
  }

  /** Сообщение в сессию `contextual` или `oneshot`. Ответ — через SSE. */
  model SendMessageRequest {
    ...GenerationParams;
    content: string;
    /** Base64; требует capability `vision`. Не сохраняется в сессии. */
    images?: string[];
  }

  #region Decision

  enum DecisionQuestionType {
    choice: "choice",
    noul: "noul",
    score: "score",
  }

  model NoulCriteria {
    `false`?: string;
    `true`?: string;
  }

  model DecisionQuestion {
    type: DecisionQuestionType;
    /** Строка или JSON-значение. */
    instructions: unknown;
    /** choice — ключ → описание (или null); score — 2–10 строк по возрастанию; noul — необязателен. */
    criteria?: Record<string | null> | string[] | NoulCriteria;
  }

  /** Ollama: тело `/v1/systemone`. Параметры генерации не принимаются. */
  model SystemOneDecisionRequest {
    /** Непустая строка или JSON. */
    state: unknown;
    /** Именованные вопросы, 1–64. */
    questions: Record<DecisionQuestion>;
    /** Base64; только vision decision-модель (Clef). */
    images?: string[];
  }

  /** Не-Ollama провайдеры: как oneshot, но `format` (JSON-схема) обязателен в каждом запросе и в сессии не сохраняется. */
  model TextDecisionRequest {
    ...GenerationParams;
    /** Обязательная JSON-схема для данного запроса (в сессии не сохраняется). */
    format: Record<unknown>;
    content: string;
    images?: string[];
  }

  model DecisionAnswer {
    type: DecisionQuestionType;
    /** choice: выбранный ключ. */
    choice?: string;
    /** noul: вероятность `true`, 0–1. */
    noul?: float64;
    /** score: взвешенное среднее индексов. */
    score?: float64;
    legend?: Record<string>;
    probabilities?: Record<float64>;
    confidence?: float64;
  }

  /** Поля `input_tokens`/`output_tokens` соответствуют контракту `/v1/systemone` (Ollama) — намеренно отличаются от `UsageData`. */
  model DecisionUsage {
    input_tokens: int32;
    output_tokens: int32;
  }

  model SystemOneDecisionResponse {
    model: string;
    answers: Record<DecisionAnswer>;
    usage: DecisionUsage;
  }

  model TextDecisionResponse {
    /** JSON по схеме из `format`. */
    content: string;
    logprobs?: unknown[];
    usage: UsageData;
  }

  #endregion

  #region Embedding

  model EmbeddingRequest {
    ...EmbeddingParams;
    input: string | string[];
  }

  model EmbeddingResponse {
    /** По одному вектору на элемент `input`, в том же порядке. */
    embeddings: float64[][];
    usage: { prompt_tokens: int32 };
  }

  #endregion

  model ErrorResponse {
    error: string;
    message: string;
  }

  #region SSE Events

  enum ServerEventType {
    reasoning: "reasoning",
    message: "message",
    tool_call: "tool_call",
    tool_result: "tool_result",
    error: "error",
    done: "done",
    usage: "usage",
    logprobs: "logprobs",
  }

  model ReasoningData {
    content: string;
  }

  model MessageData {
    content: string;
  }

  model ToolCallData {
    id: string;
    name: string;
    arguments: Record<unknown>;
  }

  model ToolResultData {
    status: "success" | "error";
    output: string;
  }

  model ErrorData {
    message: string;
  }

  model DoneData {
    finish_reason: FinishReason;
  }

  model UsageData {
    prompt_tokens: int32;
    completion_tokens: int32;
    context_size?: int32;
  }

  model LogprobsData {
    logprobs: unknown[];
  }

  model ServerEvent {
    type: ServerEventType;
    data: ReasoningData | MessageData | ToolCallData | ToolResultData | ErrorData | DoneData | UsageData | LogprobsData;
  }

  #endregion

  #region Operations

  @route("/session-profiles")
  @post
  /**
   * Получает capabilities модели (API провайдера, таблица, тестовые запросы).
   * 400 — некорректный запрос/провайдер, дубль Ollama-модели или обязательное свойство `unsupported`.
   * 404 — модель не найдена у провайдера.
   * 502/504 — ошибка или таймаут API провайдера на этапе `provider_api`.
   */
  op createSessionProfile(@body body: CreateSessionProfileRequest): {
    @statusCode statusCode: 201;
    @body profile: SessionProfile;
  } | {
    @statusCode statusCode: 400;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 502;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 504;
    @body error: ErrorResponse;
  };

  @route("/session-profiles")
  @get
  op listSessionProfiles(): {
    @statusCode statusCode: 200;
    @body response: { profiles: SessionProfile[] };
  };

  @route("/session-profiles/{id}")
  @get
  op getSessionProfile(@path id: string): {
    @statusCode statusCode: 200;
    @body profile: SessionProfile;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  };

  /**
   * 204 — удалён.
   * 404 — профиль не найден.
   * 409 — по профилю есть открытые сессии.
   */
  @route("/session-profiles/{id}")
  @delete
  op deleteSessionProfile(@path id: string): {
    @statusCode statusCode: 204;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 409;
    @body error: ErrorResponse;
  };

  @route("/session")
  @post
  /**
   * 400 — недопустимые параметры создания (невалидный профайл, недопустимый `num_ctx` или отсутствует `workspace` для `contextual`).
   * 404 — профиль сессии не найден.
   * 409 — Ollama: сессия этого вида уже открыта.
   */
  op createSession(@body body: CreateSessionRequest): {
    @statusCode statusCode: 201;
    @body session: Session;
  } | {
    @statusCode statusCode: 400;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 409;
    @body error: ErrorResponse;
  };

  @route("/session")
  @get
  op listSessions(): {
    @statusCode statusCode: 200;
    @body response: { sessions: Session[] };
  };

  @route("/session/{id}")
  @get
  op getSession(@path id: string): {
    @statusCode statusCode: 200;
    @body session: Session;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  };

  /** Закрывает сессию; для Ollama отправляет `keep_alive: 0`. */
  @route("/session/{id}")
  @delete
  op deleteSession(@path id: string): {
    @statusCode statusCode: 204;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  };

  @route("/session/{id}/message")
  @post
  /** Только `contextual` и `oneshot`; ответ — через `/session/{id}/stream`. 409 — предыдущий запрос ещё выполняется. */
  op sendMessage(@path id: string, @body body: SendMessageRequest): {
    @statusCode statusCode: 200;
    @body status: { status: "accepted" };
  } | {
    @statusCode statusCode: 400;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 409;
    @body error: ErrorResponse;
  };

  /**
   * Только `decision`, без потока. Ollama — SystemOne-запрос и ответ,
   * остальные провайдеры — Text-запрос и ответ; чужой формат — 400.
   * 502/504 — ошибка или таймаут провайдера.
   */
  @route("/session/{id}/decision")
  @post
  op decide(
    @path id: string,
    @body body: SystemOneDecisionRequest | TextDecisionRequest,
  ): {
    @statusCode statusCode: 200;
    @body response: SystemOneDecisionResponse | TextDecisionResponse;
  } | {
    @statusCode statusCode: 400;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 409;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 502;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 504;
    @body error: ErrorResponse;
  };

  /** Только `embedding`, без потока. 502/504 — ошибка или таймаут провайдера. */
  @route("/session/{id}/embedding")
  @post
  op embed(@path id: string, @body body: EmbeddingRequest): {
    @statusCode statusCode: 200;
    @body response: EmbeddingResponse;
  } | {
    @statusCode statusCode: 400;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 409;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 502;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 504;
    @body error: ErrorResponse;
  };

  /** Только `contextual` и `oneshot`; для `decision` и `embedding` — `400`. */
  @route("/session/{id}/stream")
  @get
  op streamSession(@path id: string): {
    @statusCode statusCode: 200;
    @header("Content-Type") contentType: "text/event-stream";
    @body stream: string;
  } | {
    @statusCode statusCode: 400;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  };

  /**
   * Только `contextual` и `oneshot`; для `decision` и `embedding` — `400`.
   * Прерывает только текущий запрос, не закрывая сессию (не выгружает модель и не освобождает слот).
   */
  @route("/session/{id}/stop")
  @post
  op stopSession(@path id: string): {
    @statusCode statusCode: 200;
    @body status: { status: "stopped" };
  } | {
    @statusCode statusCode: 400;
    @body error: ErrorResponse;
  } | {
    @statusCode statusCode: 404;
    @body error: ErrorResponse;
  };

  @route("/prompts/history")
  @get
  op getPromptHistory(@query limit?: int32 = 50): {
    @statusCode statusCode: 200;
    @body history: PromptHistoryItem[];
  };

  @route("/prompts/history")
  @delete
  op clearPromptHistory(): {
    @statusCode statusCode: 204;
  };

  @route("/settings")
  @get
  op getSettings(): {
    @statusCode statusCode: 200;
    @body settings: AppSettings;
  };

  @route("/settings")
  @put
  op updateSettings(@body body: UpdateAppSettingsRequest): {
    @statusCode statusCode: 200;
    @body settings: AppSettings;
  } | {
    @statusCode statusCode: 400;
    @body error: ErrorResponse;
  };

  /**
   * Список доступных `provider/model` для выбора при создании профайла.
   * Ollama, Gemini, DeepSeek — актуальный список из API провайдера; OpenRouter — только модели из `.providers`.
   */
  @route("/models")
  @get
  op listModels(): {
    @statusCode statusCode: 200;
    @body response: { models: string[] };
  };

  #endregion
}
