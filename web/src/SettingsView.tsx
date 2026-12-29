import { useEffect, useState } from 'react'
import { api } from './api'
import { log } from './log'
import type { HelperModel, ModelInfo, ProviderInfo, Settings } from './types'

interface Props {
  settings: Settings
  onSaved: (s: Settings) => void
  onExit: () => void
}

const emptyHelperModel: HelperModel = { provider: '', model: '', temperature: null, max_tokens: null }

export function SettingsView({ settings, onSaved, onExit }: Props) {
  const [form, setForm] = useState<Settings>(settings)
  const [providers, setProviders] = useState<ProviderInfo[]>([])
  // provider → список моделей (из /api/providers/{id}/models)
  const [modelsByProvider, setModelsByProvider] = useState<Record<string, ModelInfo[]>>({})
  const [modelErrors, setModelErrors] = useState<Record<string, string>>({})
  const [keys, setKeys] = useState<Record<string, { key_set: boolean; key_preview: string }>>({})
  const [keyInputs, setKeyInputs] = useState<Record<string, string>>({})
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    setForm(settings)
  }, [settings])

  const loadModels = (provider: string) => {
    if (!provider || modelsByProvider[provider] !== undefined) return
    api.models(provider)
      .then((ms) => {
        setModelsByProvider((prev) => ({ ...prev, [provider]: ms }))
        setModelErrors((prev) => {
          const next = { ...prev }
          delete next[provider]
          return next
        })
      })
      .catch((e: Error) => {
        setModelsByProvider((prev) => ({ ...prev, [provider]: [] }))
        setModelErrors((prev) => ({ ...prev, [provider]: e.message }))
      })
  }

  useEffect(() => {
    api.providers().then(async (ps) => {
      setProviders(ps)
      const entries = await Promise.all(
        ps.filter((p) => p.needs_key).map(async (p) => [p.id, await api.getKey(p.id)] as const),
      )
      setKeys(Object.fromEntries(entries))
    }).catch(() => {})
  }, [])

  useEffect(() => {
    const hm = form.helper_models
    if (hm?.decision?.provider) loadModels(hm.decision.provider)
    if (hm?.text?.provider) loadModels(hm.text.provider)
  }, [form.helper_models?.decision?.provider, form.helper_models?.text?.provider])

  const save = async () => {
    log('ui', 'saveSettings', { workspace: form.workspace, max_run_steps: form.max_run_steps })
    try {
      const s = await api.saveSettings(form)
      onSaved(s)
      setSaved(true)
      setTimeout(() => setSaved(false), 1500)
      setError('')
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const cancel = () => {
    log('ui', 'cancelSettings')
    setForm(JSON.parse(JSON.stringify(settings)))
    setError('')
    onExit()
  }

  const saveKey = async (provider: string) => {
    const key = keyInputs[provider]
    if (!key) return
    log('ui', 'setKey', { provider, keyLen: key.length })
    try {
      await api.setKey(provider, key)
      setKeys({ ...keys, [provider]: { key_set: true, key_preview: key.slice(0, 4) + '...' } })
      setKeyInputs({ ...keyInputs, [provider]: '' })
      setSaved(true)
      setTimeout(() => setSaved(false), 1500)
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const f = form.display_filters
  const setFilter = (k: keyof typeof f, v: boolean) =>
    setForm({ ...form, display_filters: { ...f, [k]: v } })

  const hm = {
    decision: form.helper_models?.decision ?? emptyHelperModel,
    text: form.helper_models?.text ?? emptyHelperModel,
  }
  const setHelperModel = (slot: 'decision' | 'text', patch: Partial<HelperModel>) =>
    setForm({
      ...form,
      helper_models: {
        ...hm,
        [slot]: { ...hm[slot], ...patch },
      },
    })

  const helpers = form.helpers ?? {}
  const analyzerOn = helpers.prompt_analyzer_enabled !== false
  const setAnalyzerOn = (v: boolean) =>
    setForm({ ...form, helpers: { ...helpers, prompt_analyzer_enabled: v } })

  const parseOptionalFloat = (v: string): number | null => {
    if (v.trim() === '') return null
    const n = parseFloat(v)
    return Number.isFinite(n) ? n : null
  }
  const parseOptionalInt = (v: string): number | null => {
    if (v.trim() === '') return null
    const n = parseInt(v, 10)
    return Number.isFinite(n) ? n : null
  }

  const renderHelperModel = (
    slot: 'decision' | 'text',
    title: string,
    description: string,
    requireDecision: boolean,
  ) => {
    const model = hm[slot]
    const list = model.provider ? (modelsByProvider[model.provider] ?? []) : []
    const loadErr = model.provider ? modelErrors[model.provider] : ''
    const hasCurrent = model.model && list.some((m) => m.id === model.model)
    return (
      <fieldset className="form-group helper-model-card">
        <legend>{title}</legend>
        <p className="muted small helper-model-desc">{description}</p>
        <div className="form-grid helper-model-grid">
          <label>
            Провайдер
            <select
              aria-label={`Провайдер (${title})`}
              value={model.provider}
              onChange={(e) => {
                const provider = e.target.value
                setHelperModel(slot, { provider, model: '' })
                if (provider) loadModels(provider)
              }}
            >
              <option value="">— не выбран —</option>
              {providers.map((p) => (
                <option key={p.id} value={p.id}>{p.id}</option>
              ))}
              {model.provider && !providers.some((p) => p.id === model.provider) && (
                <option value={model.provider}>{model.provider}</option>
              )}
            </select>
          </label>
          <label>
            Модель
            <select
              className="model-select"
              aria-label={`Модель (${title})`}
              value={model.model}
              disabled={!model.provider}
              onChange={(e) => setHelperModel(slot, { model: e.target.value })}
            >
              <option value="">— не выбрана —</option>
              {list.map((m) => {
                const noCap = requireDecision && !(m.capabilities ?? []).includes('decision')
                return (
                  <option key={m.id} value={m.id} disabled={noCap}>
                    {m.name || m.id}{noCap ? ' — нет capability decision' : ''}
                  </option>
                )
              })}
              {model.model && !hasCurrent && (
                <option value={model.model}>{model.model}</option>
              )}
            </select>
          </label>
          <label>
            Temperature
            <input
              type="number"
              step="0.1"
              min="0"
              max="2"
              placeholder="по умолчанию"
              aria-label={`Temperature (${title})`}
              value={model.temperature ?? ''}
              onChange={(e) => setHelperModel(slot, { temperature: parseOptionalFloat(e.target.value) })}
            />
          </label>
          <label>
            Макс. токенов
            <input
              type="number"
              step="1"
              min="1"
              placeholder="по умолчанию"
              aria-label={`Макс. токенов (${title})`}
              value={model.max_tokens ?? ''}
              onChange={(e) => setHelperModel(slot, { max_tokens: parseOptionalInt(e.target.value) })}
            />
          </label>
        </div>
        {loadErr && <div className="muted small helper-model-note">Не удалось загрузить модели: {loadErr}</div>}
        {requireDecision && (
          <div className="muted small helper-model-note">
            Доступны только модели с capability «decision». Текущий Decision API Ollama игнорирует temperature и лимит токенов.
          </div>
        )}
      </fieldset>
    )
  }

  return (
    <div className="settings">
      <h2>Настройки</h2>
      {error && (
        <div className="inline-error" role="alert">
          {error}
          <button aria-label="Закрыть сообщение об ошибке" onClick={() => setError('')}>×</button>
        </div>
      )}

      <div className="settings-overview">
        <div className="settings-limit-row">
          <h3>Лимит шагов запуска</h3>
          <input type="number" min="1" max="100" value={form.max_run_steps || 20}
            onChange={(e) => setForm({ ...form, max_run_steps: parseInt(e.target.value) || 20 })} />
        </div>

        <section className="settings-filter-section">
          <h3>Фильтры отображения</h3>
          <table className="settings-table settings-filter-table">
            <tbody>
            {([
              ['reasoning', 'Рассуждения'],
              ['model_text', 'Текст модели'],
              ['tool_calls', 'Вызовы инструментов'],
              ['tool_results', 'Результаты инструментов'],
              ['confirmations', 'Запросы подтверждения'],
              ['errors', 'Ошибки'],
            ] as const).map(([k, label]) => (
              <tr key={k}>
                <th scope="row">{label}</th>
                <td><input type="checkbox" checked={f[k]} aria-label={label} onChange={(e) => setFilter(k, e.target.checked)} /></td>
              </tr>
            ))}
            </tbody>
          </table>
        </section>
      </div>

      <h3>Вспомогательные модели</h3>
      <div className="helper-models-grid">
        {renderHelperModel(
          'decision',
          'Decision-модель',
          'Быстрая модель для выбора варианта из списка (например, команда или чат).',
          true,
        )}
        {renderHelperModel(
          'text',
          'Текстовая модель',
          'Быстрая модель для коротких вспомогательных текстовых задач (на будущее).',
          false,
        )}
      </div>

      <h3>Помощники</h3>
      <div className="inline wide helper-row">
        <label className="checkbox">
          <input type="checkbox" checked={analyzerOn} onChange={(e) => setAnalyzerOn(e.target.checked)} />
          Анализ prompt-а
        </label>
        <span className="muted small">использует Decision-модель</span>
        {analyzerOn && (!hm.decision.provider || !hm.decision.model) && (
          <span className="warn small">модель не выбрана — шаг пропускается</span>
        )}
      </div>
      <h3>Терминал</h3>
      <div className="inline wide">
        <label htmlFor="terminal-plugin">Плагин анализа команд</label>
        <input id="terminal-plugin" type="text" placeholder="имя каталога в plugins/, например check_cmd"
          value={form.terminal_plugin ?? ''}
          onChange={(e) => setForm({ ...form, terminal_plugin: e.target.value })} />
      </div>

      <h3>API-ключи провайдеров</h3>
      <table className="settings-table settings-keys-table">
        <thead><tr><th>Провайдер</th><th>Статус</th><th>Новый API-ключ</th><th></th></tr></thead>
        <tbody>
          {providers.filter((p) => p.needs_key).map((p) => (
            <tr key={p.id}>
              <th scope="row" className="provider-name">{p.id}</th>
              <td className="muted">{keys[p.id]?.key_set ? `установлен (${keys[p.id].key_preview})` : 'не задан'}</td>
              <td><input type="password" aria-label={`Новый API-ключ ${p.id}`}
                placeholder={keys[p.id]?.key_set ? 'новый ключ…' : 'API-ключ…'}
                value={keyInputs[p.id] ?? ''}
                onChange={(e) => setKeyInputs({ ...keyInputs, [p.id]: e.target.value })} /></td>
              <td><button onClick={() => saveKey(p.id)} disabled={!keyInputs[p.id]} aria-label={`Сохранить ключ ${p.id}`}>Сохранить</button></td>
            </tr>
          ))}
        </tbody>
      </table>

      <div className="form-actions">
        <button className="primary" onClick={save} aria-label="Сохранить настройки">Сохранить настройки</button>
        <button onClick={cancel} aria-label="Отменить изменения">Отмена</button>
        {saved && <span className="ok">✓ сохранено</span>}
      </div>
    </div>
  )
}
