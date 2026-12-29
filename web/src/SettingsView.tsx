import { useEffect, useState } from 'react'
import { api } from './api'
import { log } from './log'
import type { SessionTemplate, ProviderInfo, Settings } from './types'

interface Props {
  settings: Settings
  onSaved: (s: Settings) => void
  onExit: () => void
}

export function SettingsView({ settings, onSaved, onExit }: Props) {
  const [form, setForm] = useState<Settings>(settings)
  const [providers, setProviders] = useState<ProviderInfo[]>([])
  const [templates, setTemplates] = useState<SessionTemplate[]>([])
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
    api.sessionTemplates().then(async (ps) => {
      setTemplates(ps)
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

  const ht = form.helper_templates ?? { prompt_analyzer: '' }
  const setHelper = (k: keyof typeof ht, v: string) =>
    setForm({ ...form, helper_templates: { ...ht, [k]: v } })
  const analyzerOn = ht.prompt_analyzer_enabled !== false
  const setAnalyzerOn = (v: boolean) =>
    setForm({ ...form, helper_templates: { ...ht, prompt_analyzer_enabled: v } })

  // Есть ли у модели шаблона capability (например, "decision").
  // Если провайдер не сообщает capabilities — считаем, что данных нет.
  const hasCapability = (t: SessionTemplate, cap: string) =>
    (modelCaps[t.provider]?.[t.model] ?? []).includes(cap)

  const templateOptions = (list: SessionTemplate[], value: string, exclude?: (t: SessionTemplate) => boolean) => (
    <>
      <option value="">— не назначен —</option>
      {list.map((t) => (
        <option key={t.id} value={t.id} disabled={exclude?.(t)}>
          {t.name}{t.enabled ? '' : ' (отключён)'} — {t.provider}/{t.model}
          {exclude?.(t) ? ' — нет capability decision' : ''}
        </option>
      ))}
      {value && !list.some((t) => t.id === value) && (
        <option value={value}>{value} (шаблон не найден)</option>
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

      <h3>Вспомогательные роли</h3>
      <div className="inline wide helper-analyzer-row">
        <label className="checkbox">
          <input type="checkbox" checked={analyzerOn} onChange={(e) => setAnalyzerOn(e.target.checked)} />
          Анализ prompt-а
        </label>
        <select id="helper-prompt-analyzer" aria-label="Модель анализа prompt-а" value={ht.prompt_analyzer}
          onChange={(e) => setHelper('prompt_analyzer', e.target.value)}>
          {templateOptions(templates, ht.prompt_analyzer, (t) => !hasCapability(t, 'decision'))}
        </select>
        <span className="muted small">доступны только модели с capability «decision»</span>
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
