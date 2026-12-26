import { useEffect, useRef, useState } from 'react'
import { api } from './api'
import { log } from './log'
import type { ModelInfo, ParamInfo, SessionTemplate, ProviderInfo } from './types'

interface Props {
  sessionTemplates: SessionTemplate[]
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

export function SessionTemplatesView({ sessionTemplates, onChanged }: Props) {
  const [editing, setEditing] = useState<SessionTemplate | null>(null)
  const [isNew, setIsNew] = useState(false)
  const [providers, setProviders] = useState<ProviderInfo[]>([])
  const [confirmDelete, setConfirmDelete] = useState<SessionTemplate | null>(null)
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    api.providers().then(setProviders).catch((e) => setError(e.message))
  }, [])

  const showError = (e: unknown) => setError((e as Error).message)
  const flash = (msg: string) => {
    setNotice(msg)
    setTimeout(() => setNotice(''), 2500)
  }

  const startNew = () => {
    setEditing({
      id: '', name: '', provider: providers[0]?.id ?? 'mock', model: '',
      enabled: true, params: { ...emptyParams, messages: [] },
    })
    setIsNew(true)
  }

  const startEdit = (p: SessionTemplate) => {
    setEditing(JSON.parse(JSON.stringify(p)))
    setIsNew(false)
  }

  const save = async () => {
    if (!editing) return
    log('ui', isNew ? 'createSessionTemplate' : 'updateSessionTemplate', { id: editing.id, name: editing.name, provider: editing.provider, model: editing.model })
    try {
      if (isNew) {
        await api.createSessionTemplate(editing)
      } else {
        await api.updateSessionTemplate(editing.id, editing)
      }
      setEditing(null)
      onChanged()
      flash('Шаблон сессии сохранён')
    } catch (e) {
      showError(e)
    }
  }

  const remove = async (p: SessionTemplate) => {
    log('ui', 'deleteSessionTemplate', { id: p.id, name: p.name })
    try {
      await api.deleteSessionTemplate(p.id)
      setConfirmDelete(null)
      onChanged()
      flash(`Шаблон сессии «${p.name}» удалён`)
    } catch (e) {
      showError(e)
    }
  }

  const toggle = async (p: SessionTemplate) => {
    log('ui', 'toggleSessionTemplate', { id: p.id, enabled: !p.enabled })
    try {
      await api.updateSessionTemplate(p.id, { ...p, enabled: !p.enabled })
      onChanged()
    } catch (e) {
      showError(e)
    }
  }

  return (
    <div className="templates">
      <div className="section-head">
        <h2>Шаблоны сессий</h2>
        <button className="primary" onClick={startNew} aria-label="Создать новый шаблон сессии">+ Новый шаблон сессии</button>
      </div>
      {error && (
        <div className="inline-error" role="alert">
          {error}
          <button aria-label="Закрыть сообщение об ошибке" onClick={() => setError('')}>×</button>
        </div>
      )}
      {notice && <div className="inline-ok" role="status">{notice}</div>}

      {sessionTemplates.length === 0 && !editing && (
        <div className="empty-state">Нет шаблонов сессий — создайте первый.</div>
      )}

      <div className="template-list">
        {sessionTemplates.map((p) => (
          <div key={p.id} className={`template-card${p.enabled ? '' : ' disabled'}`}>
            <div className="template-main">
              <div className="template-name">{p.name}</div>
              <div className="template-meta muted mono">
                {p.provider} / {p.model}
              </div>
            </div>
            <label className="switch" title={p.enabled ? 'Отключить шаблон сессии' : 'Включить шаблон сессии'}>
              <input
                type="checkbox"
                checked={p.enabled}
                onChange={() => toggle(p)}
                aria-label={`Шаблон сессии ${p.name}: ${p.enabled ? 'включён' : 'отключён'}`}
              />
              <span className={`switch-state ${p.enabled ? 'on' : ''}`}>{p.enabled ? 'вкл' : 'выкл'}</span>
            </label>
            <div className="template-actions">
              {confirmDelete?.id === p.id ? (
                <span className="inline-confirm">
                  Удалить?
                  <button className="danger" onClick={() => remove(p)} aria-label={`Подтвердить удаление шаблона сессии ${p.name}`}>Да</button>
                  <button onClick={() => setConfirmDelete(null)} aria-label="Отменить удаление">Нет</button>
                </span>
              ) : (
                <>
                  <button onClick={() => startEdit(p)} aria-label={`Изменить шаблон сессии ${p.name}`}>Изменить</button>
                  <button className="danger" onClick={() => setConfirmDelete(p)} aria-label={`Удалить шаблон сессии ${p.name}`}>Удалить</button>
                </>
              )}
            </div>
          </div>
        ))}
      </div>

      {editing && (
        <div className="modal-backdrop" onClick={() => setEditing(null)}>
          <div
            className="modal modal-wide"
            role="dialog"
            aria-modal="true"
            aria-label={isNew ? 'Новый шаблон сессии' : `Изменить шаблон сессии ${editing.name}`}
            onClick={(e) => e.stopPropagation()}
          >
            <SessionTemplateForm
              template={editing}
              providers={providers}
              isNew={isNew}
              onChange={setEditing}
              onSave={save}
              onCancel={() => setEditing(null)}
            />
          </div>
        </div>
      )}
    </div>
  )
}

function SessionTemplateForm({ template, providers, isNew, onChange, onSave, onCancel }: {
  template: SessionTemplate
  providers: ProviderInfo[]
  isNew: boolean
  onChange: (p: SessionTemplate) => void
  onSave: () => void
  onCancel: () => void
}) {
  const [models, setModels] = useState<ModelInfo[]>([])
  const [params, setParams] = useState<ParamInfo[]>([])
  const [paramsFor, setParamsFor] = useState('') // модель, для которой загружены params
  const [loadingModels, setLoadingModels] = useState(false)
  const [loadingParams, setLoadingParams] = useState(false)
  const [modelsError, setModelsError] = useState('')
  const paramsSeq = useRef(0)

  const set = (patch: Partial<SessionTemplate>) => onChange({ ...template, ...patch })
  const setParam = (patch: Partial<SessionTemplate['params']>) =>
    onChange({ ...template, params: { ...template.params, ...patch } })

  const loadModels = async () => {
    setLoadingModels(true)
    setModelsError('')
    try {
      const list = (await api.models(template.provider)) ?? []
      list.sort((a, b) => (a.name ?? a.id).localeCompare(b.name ?? b.id))
      setModels(list)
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
      setLoadingParams(false)
      return
    }
    setLoadingParams(true)
    try {
      const ps = await api.modelParams(template.provider, model)
      if (seq !== paramsSeq.current) return // ответ устарел
      setParams(ps.params ?? [])
      setParamsFor(model)
    } catch {
      if (seq !== paramsSeq.current) return
      setParams([])
      setParamsFor('')
    } finally {
      if (seq === paramsSeq.current) setLoadingParams(false)
    }
  }

  // Пока параметры для текущей модели не загружены — не помечаем
  // параметры как неподдерживаемые.
  const paramSupported = (name: string) =>
    paramsFor !== template.model ? true : (params.find((p) => p.name === name)?.supported ?? false)

  const setProviderOptions = (text: string) => {
    try {
      setParam({ provider_options: text.trim() ? JSON.parse(text) : null })
    } catch {
      // невалидный JSON — не сохраняем, оставляем как есть
    }
  }

  return (
    <div className="template-form">
      <div className="modal-head">
        <h3>{isNew ? 'Новый шаблон сессии' : `Изменить: ${template.name}`}</h3>
      </div>

      <fieldset className="form-group">
        <legend>Шаблон сессии</legend>
        <div className="form-grid">
          <label>Имя
            <input value={template.name} onChange={(e) => set({ name: e.target.value })} />
          </label>
          <label>Провайдер
            <select value={template.provider} onChange={(e) => set({ provider: e.target.value, model: '' })}>
              {providers.map((p) => <option key={p.id} value={p.id}>{p.id}</option>)}
            </select>
          </label>
          <label>Модель
            <div className="inline">
              <input
                className="mono"
                value={template.model}
                onChange={(e) => { set({ model: e.target.value }); loadParams(e.target.value) }}
                placeholder="model-id"
              />
              <button onClick={loadModels} disabled={loadingModels} aria-label="Загрузить список моделей">
                {loadingModels ? 'Загрузка…' : 'Загрузить список'}
              </button>
            </div>
          </label>
          {models.length > 0 && (
            <label>Выбрать из списка
              <select value="" onChange={(e) => { if (e.target.value) { set({ model: e.target.value }); loadParams(e.target.value) } }}>
                <option value="">—</option>
                {models.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.name ?? m.id}{m.capabilities?.length ? ` — ${m.capabilities.join(', ')}` : ''}
                  </option>
                ))}
              </select>
            </label>
          )}
          {modelsError && <div className="error-inline" role="alert">{modelsError}</div>}
          {loadingParams && <div className="muted small">Загрузка параметров модели…</div>}
        </div>
      </fieldset>

      <fieldset className="form-group">
        <legend>Общие параметры</legend>
        <div className="form-grid">
          <label className="wide">System prompt
            <textarea rows={3} value={template.params.system_prompt}
              onChange={(e) => setParam({ system_prompt: e.target.value })} />
          </label>
          <label>Temperature {!paramSupported('temperature') && <Tag>не поддерживается</Tag>}
            <input type="number" step="0.1" min="0" max="2" value={template.params.temperature || ''}
              onChange={(e) => setParam({ temperature: parseFloat(e.target.value) || 0 })} />
          </label>
          <label>Max tokens {!paramSupported('max_tokens') && <Tag>не поддерживается</Tag>}
            <input type="number" min="0" value={template.params.max_tokens || ''}
              onChange={(e) => setParam({ max_tokens: parseInt(e.target.value) || 0 })} />
          </label>
        </div>
      </fieldset>

      <fieldset className="form-group">
        <legend>Инструменты</legend>
        <div className="form-grid">
          <label className="checkbox">
            <input type="checkbox" checked={template.params.tools}
              onChange={(e) => setParam({ tools: e.target.checked })} />
            Инструменты {!paramSupported('tools') && <Tag>не поддерживается</Tag>}
          </label>
          <label>Tool choice {!paramSupported('tool_choice') && <Tag>не поддерживается</Tag>}
            <select value={template.params.tool_choice || 'auto'} onChange={(e) => setParam({ tool_choice: e.target.value })}>
              <option value="auto">auto</option>
              <option value="none">none</option>
              <option value="required">required</option>
            </select>
          </label>
        </div>
      </fieldset>

      <fieldset className="form-group">
        <legend>Параметры провайдера</legend>
        <label className="wide">Provider options (JSON)
          <textarea
            rows={3}
            className="mono"
            defaultValue={template.params.provider_options ? JSON.stringify(template.params.provider_options, null, 2) : ''}
            onBlur={(e) => setProviderOptions(e.target.value)}
            placeholder='{"параметр": "значение"}'
          />
        </label>
      </fieldset>

      <fieldset className="form-group">
        <legend>Контекстные сообщения</legend>
        {(template.params.messages ?? []).map((m, i) => (
          <div key={i} className="inline wide">
            <select value={m.role} onChange={(e) => {
              const msgs = [...(template.params.messages ?? [])]
              msgs[i] = { ...msgs[i], role: e.target.value }
              setParam({ messages: msgs })
            }} aria-label="Роль сообщения">
              <option value="system">system</option>
              <option value="user">user</option>
              <option value="assistant">assistant</option>
            </select>
            <input className="grow" value={m.content} aria-label="Текст сообщения"
              onChange={(e) => {
                const msgs = [...(template.params.messages ?? [])]
                msgs[i] = { ...msgs[i], content: e.target.value }
                setParam({ messages: msgs })
              }} />
            <button className="danger" onClick={() => {
              const msgs = (template.params.messages ?? []).filter((_, j) => j !== i)
              setParam({ messages: msgs })
            }} aria-label="Удалить сообщение">×</button>
          </div>
        ))}
        <button onClick={() => setParam({ messages: [...(template.params.messages ?? []), { role: 'system', content: '' }] })}>
          + сообщение
        </button>
      </fieldset>

      <div className="form-actions">
        <button className="primary" onClick={onSave} aria-label="Сохранить шаблон сессии">Сохранить</button>
        <button onClick={onCancel} aria-label="Отменить редактирование">Отмена</button>
      </div>
    </div>
  )
}

function Tag({ children }: { children: React.ReactNode }) {
  return <span className="tag">{children}</span>
}
