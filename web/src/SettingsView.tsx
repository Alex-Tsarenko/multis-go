import { useEffect, useState } from 'react'
import { api } from './api'
import { log } from './log'
import type { ProviderInfo, Settings } from './types'

interface Props {
  settings: Settings
  onSaved: (s: Settings) => void
}

export function SettingsView({ settings, onSaved }: Props) {
  const [form, setForm] = useState<Settings>(settings)
  const [providers, setProviders] = useState<ProviderInfo[]>([])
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
