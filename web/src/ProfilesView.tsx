import { useEffect, useRef, useState } from 'react'
import { api } from './api'
import { log } from './log'
import type { ModelInfo, ParamInfo, Profile, ProviderInfo } from './types'

interface Props {
  profiles: Profile[]
  onChanged: () => void
}

const emptyParams = {
  system_prompt: '',
  messages: [] as { role: string; content: string }[],
  temperature: 0,
  max_tokens: 0,
  tools: true,
  tool_choice: 'auto',
  provider_options: null as Record<string, unknown> | null,
}

export function ProfilesView({ profiles, onChanged }: Props) {
  const [editing, setEditing] = useState<Profile | null>(null)
  const [isNew, setIsNew] = useState(false)
  const [providers, setProviders] = useState<ProviderInfo[]>([])

  useEffect(() => {
    api.providers().then(setProviders).catch(() => {})
  }, [])

  const startNew = () => {
    setEditing({
      id: '', name: '', provider: providers[0]?.id ?? 'mock', model: '',
      enabled: true, params: { ...emptyParams, messages: [] },
    })
    setIsNew(true)
  }

  const startEdit = (p: Profile) => {
    setEditing(JSON.parse(JSON.stringify(p)))
    setIsNew(false)
  }

  const save = async () => {
    if (!editing) return
    log('ui', isNew ? 'createProfile' : 'updateProfile', { id: editing.id, name: editing.name, provider: editing.provider, model: editing.model })
    try {
      if (isNew) {
        await api.createProfile(editing)
      } else {
        await api.updateProfile(editing.id, editing)
      }
      setEditing(null)
      onChanged()
    } catch (e) {
      alert((e as Error).message)
    }
  }

  const remove = async (p: Profile) => {
    if (!confirm(`Удалить профиль "${p.name}"?`)) return
    log('ui', 'deleteProfile', { id: p.id, name: p.name })
    try {
      await api.deleteProfile(p.id)
      onChanged()
    } catch (e) {
      alert((e as Error).message)
    }
  }

  const toggle = async (p: Profile) => {
    log('ui', 'toggleProfile', { id: p.id, enabled: !p.enabled })
    try {
      await api.updateProfile(p.id, { ...p, enabled: !p.enabled })
      onChanged()
    } catch (e) {
      alert((e as Error).message)
    }
  }

  return (
    <div className="profiles">
      <div className="section-head">
        <h2>Профили моделей</h2>
        <button className="primary" onClick={startNew}>+ Новый профиль</button>
      </div>
      <table>
        <thead>
          <tr><th>Имя</th><th>Провайдер</th><th>Модель</th><th>Статус</th><th></th></tr>
        </thead>
        <tbody>
          {profiles.map((p) => (
            <tr key={p.id}>
              <td>{p.name}</td>
              <td>{p.provider}</td>
              <td className="mono">{p.model}</td>
              <td>
                <label className="switch">
                  <input type="checkbox" checked={p.enabled} onChange={() => toggle(p)} />
                  {p.enabled ? 'вкл' : 'выкл'}
                </label>
              </td>
              <td>
                <button onClick={() => startEdit(p)}>Изменить</button>{' '}
                <button className="danger" onClick={() => remove(p)}>Удалить</button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {editing && (
        <ProfileForm
          profile={editing}
          providers={providers}
          isNew={isNew}
          onChange={setEditing}
          onSave={save}
          onCancel={() => setEditing(null)}
        />
      )}
    </div>
  )
}

function ProfileForm({ profile, providers, isNew, onChange, onSave, onCancel }: {
  profile: Profile
  providers: ProviderInfo[]
  isNew: boolean
  onChange: (p: Profile) => void
  onSave: () => void
  onCancel: () => void
}) {
  const [models, setModels] = useState<ModelInfo[]>([])
  const [params, setParams] = useState<ParamInfo[]>([])
  const [paramsFor, setParamsFor] = useState('') // модель, для которой загружены params
  const paramsSeq = useRef(0)
  const [modelsError, setModelsError] = useState('')
  const [loadingModels, setLoadingModels] = useState(false)

  const set = (patch: Partial<Profile>) => onChange({ ...profile, ...patch })
  const setParam = (patch: Partial<Profile['params']>) =>
    onChange({ ...profile, params: { ...profile.params, ...patch } })

  const loadModels = async () => {
    setLoadingModels(true)
    setModelsError('')
    try {
      setModels((await api.models(profile.provider)) ?? [])
    } catch (e) {
      setModelsError((e as Error).message)
    } finally {
      setLoadingModels(false)
    }
  }

  const loadParams = async (model: string) => {
    const seq = ++paramsSeq.current
    if (!model) {
      setParams([])
      setParamsFor('')
      return
    }
    try {
      const ps = await api.modelParams(profile.provider, model)
      if (seq !== paramsSeq.current) return // ответ устарел
      setParams(ps.params ?? [])
      setParamsFor(model)
    } catch {
      if (seq !== paramsSeq.current) return
      setParams([])
      setParamsFor('')
    }
  }

  // Пока параметры для текущей модели не загружены — не помечаем
  // параметры как неподдерживаемые.
  const paramSupported = (name: string) =>
    paramsFor !== profile.model ? true : (params.find((p) => p.name === name)?.supported ?? false)

  return (
    <div className="form-card">
      <h3>{isNew ? 'Новый профиль' : `Изменить: ${profile.name}`}</h3>
      <div className="form-grid">
        <label>Имя
          <input value={profile.name} onChange={(e) => set({ name: e.target.value })} />
        </label>
        <label>Провайдер
          <select value={profile.provider} onChange={(e) => set({ provider: e.target.value, model: '' })}>
            {providers.map((p) => <option key={p.id} value={p.id}>{p.id}{p.needs_key ? ' 🔑' : ''}</option>)}
          </select>
        </label>
        <label>Модель
          <div className="inline">
            <input
              className="mono"
              value={profile.model}
              onChange={(e) => { set({ model: e.target.value }); loadParams(e.target.value) }}
              placeholder="model-id"
            />
            <button onClick={loadModels} disabled={loadingModels}>Загрузить список</button>
          </div>
        </label>
        {models.length > 0 && (
          <label>Выбрать из списка
            <select value="" onChange={(e) => { if (e.target.value) { set({ model: e.target.value }); loadParams(e.target.value) } }}>
              <option value="">—</option>
              {models.map((m) => <option key={m.id} value={m.id}>{m.name ?? m.id}</option>)}
            </select>
          </label>
        )}
        {modelsError && <div className="error-inline">{modelsError}</div>}
      </div>

      <h4>Параметры</h4>
      <div className="form-grid">
        <label className="wide">System prompt
          <textarea rows={3} value={profile.params.system_prompt}
            onChange={(e) => setParam({ system_prompt: e.target.value })} />
        </label>
        <label>Temperature {!paramSupported('temperature') && <Tag>не поддерживается</Tag>}
          <input type="number" step="0.1" min="0" max="2" value={profile.params.temperature || ''}
            onChange={(e) => setParam({ temperature: parseFloat(e.target.value) || 0 })} />
        </label>
        <label>Max tokens {!paramSupported('max_tokens') && <Tag>не поддерживается</Tag>}
          <input type="number" min="0" value={profile.params.max_tokens || ''}
            onChange={(e) => setParam({ max_tokens: parseInt(e.target.value) || 0 })} />
        </label>
        <label>Tool choice {!paramSupported('tool_choice') && <Tag>не поддерживается</Tag>}
          <select value={profile.params.tool_choice || 'auto'} onChange={(e) => setParam({ tool_choice: e.target.value })}>
            <option value="auto">auto</option>
            <option value="none">none</option>
            <option value="required">required</option>
          </select>
        </label>
        <label className="checkbox">
          <input type="checkbox" checked={profile.params.tools}
            onChange={(e) => setParam({ tools: e.target.checked })} />
          Инструменты агента {!paramSupported('tools') && <Tag>не поддерживается</Tag>}
        </label>
      </div>

      <h4>Контекстные сообщения</h4>
      {(profile.params.messages ?? []).map((m, i) => (
        <div key={i} className="inline wide">
          <select value={m.role} onChange={(e) => {
            const msgs = [...(profile.params.messages ?? [])]
            msgs[i] = { ...msgs[i], role: e.target.value }
            setParam({ messages: msgs })
          }}>
            <option value="system">system</option>
            <option value="user">user</option>
            <option value="assistant">assistant</option>
          </select>
          <input className="grow" value={m.content}
            onChange={(e) => {
              const msgs = [...(profile.params.messages ?? [])]
              msgs[i] = { ...msgs[i], content: e.target.value }
              setParam({ messages: msgs })
            }} />
          <button className="danger" onClick={() => {
            const msgs = (profile.params.messages ?? []).filter((_, j) => j !== i)
            setParam({ messages: msgs })
          }}>×</button>
        </div>
      ))}
      <button onClick={() => setParam({ messages: [...(profile.params.messages ?? []), { role: 'system', content: '' }] })}>
        + сообщение
      </button>

      <div className="form-actions">
        <button className="primary" onClick={onSave}>Сохранить</button>
        <button onClick={onCancel}>Отмена</button>
      </div>
    </div>
  )
}

function Tag({ children }: { children: React.ReactNode }) {
  return <span className="tag">{children}</span>
}
