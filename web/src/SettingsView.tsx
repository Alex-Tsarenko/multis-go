import { useEffect, useState } from 'react'
import { api } from './api'
import { log } from './log'
import type { AgentProfile, ProviderInfo, Settings } from './types'

interface Props {
  settings: Settings
  onSaved: (s: Settings) => void
}

export function SettingsView({ settings, onSaved }: Props) {
  const [form, setForm] = useState<Settings>(settings)
  const [providers, setProviders] = useState<ProviderInfo[]>([])
  const [profiles, setProfiles] = useState<AgentProfile[]>([])
  // provider → model id → capabilities (из /api/providers/{id}/models)
  const [modelCaps, setModelCaps] = useState<Record<string, Record<string, string[]>>>({})
  const [keys, setKeys] = useState<Record<string, { key_set: boolean; key_preview: string }>>({})
  const [keyInputs, setKeyInputs] = useState<Record<string, string>>({})
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    setForm(settings)
  }, [settings])

  useEffect(() => {
    api.providers().then(async (ps) => {
      setProviders(ps)
      const entries = await Promise.all(
        ps.filter((p) => p.needs_key).map(async (p) => [p.id, await api.getKey(p.id)] as const),
      )
      setKeys(Object.fromEntries(entries))
    }).catch(() => {})
    api.agentProfiles().then(async (ps) => {
      setProfiles(ps)
      const provs = [...new Set(ps.map((p) => p.provider))]
      const entries = await Promise.all(
        provs.map(async (pr) => {
          try {
            const ms = await api.models(pr)
            const byModel: Record<string, string[]> = {}
            for (const m of ms) byModel[m.id] = m.capabilities ?? []
            return [pr, byModel] as const
          } catch {
            return [pr, {}] as const
          }
        }),
      )
      setModelCaps(Object.fromEntries(entries))
    }).catch(() => {})
  }, [])

  const save = async () => {
    log('ui', 'saveSettings', { workspace: form.workspace, max_agent_steps: form.max_agent_steps })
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

  const ha = form.helper_agents ?? { prompt_analyzer: '', command_checker: '' }
  const setHelper = (k: keyof typeof ha, v: string) =>
    setForm({ ...form, helper_agents: { ...ha, [k]: v } })
  const analyzerOn = ha.prompt_analyzer_enabled !== false
  const setAnalyzerOn = (v: boolean) =>
    setForm({ ...form, helper_agents: { ...ha, prompt_analyzer_enabled: v } })

  // Есть ли у модели профиля capability (например, "decision").
  // Если провайдер не сообщает capabilities — считаем, что данных нет.
  const hasCapability = (p: AgentProfile, cap: string) =>
    (modelCaps[p.provider]?.[p.model] ?? []).includes(cap)

  const profileOptions = (list: AgentProfile[], value: string, exclude?: (p: AgentProfile) => boolean) => (
    <>
      <option value="">— не назначен —</option>
      {list.map((p) => (
        <option key={p.id} value={p.id} disabled={exclude?.(p)}>
          {p.name}{p.enabled ? '' : ' (отключён)'} — {p.provider}/{p.model}
          {exclude?.(p) ? ' — нет capability decision' : ''}
        </option>
      ))}
      {value && !list.some((p) => p.id === value) && (
        <option value={value}>{value} (профиль не найден)</option>
      )}
    </>
  )

  return (
    <div className="settings">
      <h2>Настройки</h2>
      {error && (
        <div className="inline-error" role="alert">
          {error}
          <button aria-label="Закрыть сообщение об ошибке" onClick={() => setError('')}>×</button>
        </div>
      )}

      <h3>Лимит шагов агента</h3>
      <input type="number" min="1" max="100" value={form.max_agent_steps || 20}
        onChange={(e) => setForm({ ...form, max_agent_steps: parseInt(e.target.value) || 20 })} />

      <h3>Фильтры отображения</h3>
      <div className="filters">
        {([
          ['reasoning', 'Рассуждения'],
          ['model_text', 'Текст модели'],
          ['tool_calls', 'Вызовы инструментов'],
          ['tool_results', 'Результаты инструментов'],
          ['confirmations', 'Запросы подтверждения'],
          ['errors', 'Ошибки'],
        ] as const).map(([k, label]) => (
          <label key={k} className="checkbox">
            <input type="checkbox" checked={f[k]} onChange={(e) => setFilter(k, e.target.checked)} />
            {label}
          </label>
        ))}
      </div>

      <h3>Вспомогательные агенты</h3>
      <p className="muted small">Профили агентов, которые помогают основному агенту внутри запуска</p>
      <div className="inline wide">
        <label className="checkbox">
          <input type="checkbox" checked={analyzerOn} onChange={(e) => setAnalyzerOn(e.target.checked)} />
          Анализ prompt-а
        </label>
      </div>
      <div className="inline wide">
        <label htmlFor="helper-prompt-analyzer">Анализ prompt-а пользователя</label>
        <select id="helper-prompt-analyzer" value={ha.prompt_analyzer} disabled={!analyzerOn}
          onChange={(e) => setHelper('prompt_analyzer', e.target.value)}>
          {profileOptions(profiles, ha.prompt_analyzer, (p) => !hasCapability(p, 'decision'))}
        </select>
        <span className="muted small">доступны только модели с capability «decision»</span>
      </div>
      <div className="inline wide">
        <label htmlFor="helper-command-checker">Проверка shell-команд на угрозы</label>
        <select id="helper-command-checker" value={ha.command_checker}
          onChange={(e) => setHelper('command_checker', e.target.value)}>
          {profileOptions(profiles, ha.command_checker)}
        </select>
      </div>

      <h3>API-ключи провайдеров</h3>
      <p className="muted small">Ключи хранятся локально в ~/.multis/keys.json</p>
      {providers.filter((p) => p.needs_key).map((p) => (
        <div key={p.id} className="inline wide key-row">
          <span className="provider-name">{p.id}</span>
          <span className="muted">{keys[p.id]?.key_set ? `установлен (${keys[p.id].key_preview})` : 'не задан'}</span>
          <input
            type="password"
            placeholder={keys[p.id]?.key_set ? 'новый ключ…' : 'API-ключ…'}
            value={keyInputs[p.id] ?? ''}
            onChange={(e) => setKeyInputs({ ...keyInputs, [p.id]: e.target.value })}
          />
          <button onClick={() => saveKey(p.id)} disabled={!keyInputs[p.id]} aria-label={`Сохранить ключ ${p.id}`}>Сохранить</button>
        </div>
      ))}

      <div className="form-actions">
        <button className="primary" onClick={save} aria-label="Сохранить настройки">Сохранить настройки</button>
        <button onClick={cancel} aria-label="Отменить изменения">Отмена</button>
        {saved && <span className="ok">✓ сохранено</span>}
      </div>
    </div>
  )
}
