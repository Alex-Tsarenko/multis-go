# Model Capabilities — постановка задачи

Подробный план: [model_capabilities.md](model_capabilities.md).

## Цель

По требованию получать, хранить и использовать сведения о возможностях одной выбранной модели у провайдеров Ollama, OpenRouter, DeepSeek и Gemini, чтобы:

- показывать характеристики моделей в UI;
- проверять совместимость модели с типом сессии (`two_sessions.md`);
- формировать запросы только с поддерживаемыми параметрами.

## Что нужно сделать

1. **Получение данных о модели.** Всегда для одной модели, через API её провайдера:
   - Ollama: `/api/show` для модели, `/api/tags` для её `digest`, `/api/version`;
   - OpenRouter: `/api/v1/models` (каталог одним запросом, из него берётся нужная модель);
   - DeepSeek: `/models` (так же);
   - Gemini: `/v1beta/models/{model}`.

   Сведения, которых нет в API, берутся из проверенной таблицы (`documented`). Поддержку возможности нельзя выводить из имени модели.
2. **Единая модель `ModelInfo`** (в `models/`). В ней хранятся:
   - экземпляр (`provider` + `base_url`);
   - лимиты: `ContextWindow`, `MaxInputTokens`, `MaxOutputTokens`, а также метод `EffectiveMaxOutput`;
   - capabilities: completion, tools, thinking, vision, embedding, decision, structured output и др.;
   - детали thinking, tools и модальностей;
   - параметры генерации;
   - профили протоколов;
   - цена: decimal, с валютой и статусом;
   - сырые метаданные и свежесть данных.
3. **Достоверность.** Каждая возможность описывается тремя полями:
   - `Support`: `Supported` / `Unsupported` / `Unknown`;
   - `Confidence`: `Confirmed` / `Inferred` / `Unverified`;
   - `Source`: `provider_api` / `documented` / `config` / `runtime`.

   Если поля нет в ответе API, возможность считается `Unknown`, а не `Unsupported`. Блокировать запрос можно только при `Unsupported+Confirmed`.
4. **Архитектура.**
   - Интерфейс `CapabilitiesProvider` (единственный метод `GetModelInfo(ctx, model)`) определяется в `runtime/`, реализации находятся в `providers/`.
   - `MultiProviderClient` маршрутизирует вызов к провайдеру модели.
   - Runtime не импортирует `providers`.
5. **`.providers`.** Список `models` служит белым списком и fallback, но характеристики моделей не переопределяет. Если модели нет в каталоге или `base_url` нестандартный, возможности считаются `Unknown`, без ошибок.
6. **Получение по требованию и кеш.**
   - Данные запрашиваются только когда нужны (`GET /models/info?model=<id>`, выбор модели, создание сессии) и всегда для одной модели. Массового получения, опроса при старте и фонового обновления нет.
   - Кеш в памяти с TTL. Ключ: `InstanceID` + `ModelID`; для Ollama к нему добавляются `digest` и версия сервера. Персистентный кеш не нужен.
   - Если API недоступен, отдаётся последнее успешное значение из кеша с пометкой об устаревании.
7. **API и UI.**
   - Эндпоинт `GET /models/info?model=<id>` возвращает `ModelInfo` одной модели; описывается в `typespec.tsp` и `specs.md`.
   - При выборе модели UI запрашивает её `ModelInfo` и показывает бейджи: контекст, thinking, tools, достоверность.
8. **Использование в запросах.** Перед отправкой запроса проверяются tools, thinking и effort, формат ответа, модальности, контекст и output, параметры генерации. Неподдерживаемые параметры из запроса исключаются.

## Фазы

| Фаза | Объём |
| ---- | ----- |
| 1 (MVP) | Структуры и достоверность; Ollama и OpenRouter; in-memory кеш; `GET /models/info?model=<id>`; бейджи выбранной модели в UI |
| 2 | DeepSeek и Gemini |
| 3 | Применение capabilities в запросах |
| 4 | Профили протоколов, endpoint'ы и тарифы OpenRouter, расчёт стоимости, runtime validation, полная тест-матрица |

## Критерии готовности MVP

- `ModelInfo`, `CapabilityInfo`, `Support`/`Confidence` находятся в `models/`, `CapabilitiesProvider` — в `runtime/`.
- Ollama и OpenRouter отдают `ModelInfo`, `MultiProviderClient` маршрутизирует вызовы.
- Повторный `GET /models/info` для той же модели не вызывает `/api/show` заново.
- Эндпоинт описан в `typespec.tsp` и `specs.md`.
- UI показывает бейджи выбранной модели.
- Модели без данных помечаются `Unknown` и не ломают UI.
- Есть тесты разбора JSON, правил трактовки отсутствующих полей, `EffectiveMaxOutput`, маршрутизации и эндпоинта.

## Открытый вопрос

Сейчас модель адресуется только по `ModelID`. Поэтому одна и та же модель, подключённая через разные `base_url` или ключи, не различается. Нужно решить, вводить ли имя подключения в `.providers` и составной идентификатор в API и UI.
