import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import { log } from './log'
import type { AgentProfile, Session, Settings } from './types'
import { ChatView } from './ChatView'
import { AgentProfilesView } from './AgentProfilesView'
import { SettingsView } from './SettingsView'

type View = 'chat' | 'agent_profiles' | 'settings'

export default function App() {
  const [view, setView] = useState<View>('chat')
  const [agentProfiles, setAgentProfiles] = useState<AgentProfile[]>([])
  const [sessions, setSessions] = useState<Session[]>([])
  const [current, setCurrent] = useState<Session | null>(null)
  const [settings, setSettings] = useState<Settings | null>(null)
  const [error, setError] = useState('')
  const [creating, setCreating] = useState(false)
  const [showNewSession, setShowNewSession] = useState(false)
  const [pickedAgentProfile, setPickedAgentProfile] = useState('')

  const refreshAgentProfiles = useCallback(() => {
    api.agentProfiles().then((p) => setAgentProfiles(p ?? [])).catch((e) => setError(e.message))
  }, [])
  const refreshSessions = useCallback(() => {
    api.sessions().then((s) => setSessions(s ?? [])).catch((e) => setError(e.message))
  }, [])

  useEffect(() => {
    refreshAgentProfiles()
    refreshSessions()
    api.settings().then(setSettings).catch(() => {})
  }, [refreshAgentProfiles, refreshSessions])

  const openSession = async (id: string) => {
    log('ui', 'openSession', { id })
    try {
      setCurrent(await api.session(id))
      setView('chat')
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const newAgent = async (agentProfileId: string) => {
    if (creating || !agentProfileId) return
    log('ui', 'newAgent', { agentProfileId })
    setCreating(true)
    try {
      const s = await api.createSession(agentProfileId)
      await refreshSessions()
      setCurrent(s)
      setView('chat')
      setShowNewSession(false)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setCreating(false)
    }
  }

  const selectFolder = async () => {
    if (!settings) return
    log('ui', 'browseWorkspace')
    try {
      const r = await api.browseWorkspace()
      if (!r.path) return // диалог отменён
      log('ui', 'saveSettings', { workspace: r.path })
      setSettings(await api.saveSettings({ ...settings, workspace: r.path }))
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const deleteSession = async (id: string) => {
    log('ui', 'deleteSession', { id })
    try {
      await api.deleteSession(id)
      if (current?.id === id) setCurrent(null)
      refreshSessions()
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const enabledAgentProfiles = agentProfiles.filter((p) => p.enabled)

  return (
    <div className="app">
      <aside className="sidebar">
        <h1><span className="logo-full">multis-go</span><span className="logo-mini">m.</span></h1>
        <nav aria-label="Разделы">
          <button className={view === 'chat' ? 'active' : ''} onClick={() => { log('ui', 'nav', { view: 'chat' }); setView('chat') }}>
            <span className="nav-ico" aria-hidden="true">▤</span><span className="nav-label">Чат</span>
          </button>
          <button className={view === 'agent_profiles' ? 'active' : ''} onClick={() => { log('ui', 'nav', { view: 'agent_profiles' }); setView('agent_profiles'); refreshAgentProfiles() }}>
            <span className="nav-ico" aria-hidden="true">◈</span><span className="nav-label">Профили агентов</span>
          </button>
          <button className={view === 'settings' ? 'active' : ''} onClick={() => { log('ui', 'nav', { view: 'settings' }); setView('settings') }}>
            <span className="nav-ico" aria-hidden="true">⚙</span><span className="nav-label">Настройки</span>
          </button>
        </nav>
        {view === 'chat' && (
          <div className="sessions">
            <div className="section-title">Агенты</div>
            <button className="primary new-session-btn" onClick={() => { setPickedAgentProfile(''); setShowNewSession(true) }}>
              + Новый агент
            </button>
            {sessions.length === 0 && (
              <div className="empty-state small">Нет агентов</div>
            )}
            {sessions.map((s) => (
              <div key={s.id} className={`session-item ${current?.id === s.id ? 'active' : ''}`}>
                <span onClick={() => openSession(s.id)} title={s.workspace}>{s.id.slice(-6)} · {agentProfileName(agentProfiles, s.profile_id)}</span>
                <button className="danger" onClick={() => deleteSession(s.id)} aria-label={`Удалить агента ${s.id.slice(-6)}`}>×</button>
              </div>
            ))}
          </div>
        )}
      </aside>
      <main className="main">
        <div className="project-bar">
          <span className="pf-path" title={settings?.workspace || 'домашний каталог'}>
            {settings?.workspace || '~'}
          </span>
          <button onClick={selectFolder} aria-label="Выбрать папку проекта">Выбрать</button>
        </div>
        {error && <div className="error-banner" onClick={() => setError('')}>{error}</div>}
        {view === 'chat' && (
          <ChatView
            session={current}
            agentProfile={agentProfiles.find((p) => p.id === current?.profile_id)}
            hasAgentProfiles={enabledAgentProfiles.length > 0}
            settings={settings}
            onSessionUpdate={(s) => { setCurrent(s); refreshSessions() }}
            onError={setError}
          />
        )}
        {view === 'agent_profiles' && <AgentProfilesView agentProfiles={agentProfiles} onChanged={refreshAgentProfiles} />}
        {view === 'settings' && settings && (
          <SettingsView settings={settings} onSaved={(s) => setSettings(s)} />
        )}
      </main>

      {showNewSession && (
        <div className="modal-backdrop" onClick={() => setShowNewSession(false)}>
          <div
            className="modal"
            role="dialog"
            aria-modal="true"
            aria-label="Новый агент"
            onClick={(e) => e.stopPropagation()}
            onKeyDown={(e) => { if (e.key === 'Escape') setShowNewSession(false) }}
          >
            <div className="modal-head">
              <h3>Новый агент</h3>
              <button className="danger" onClick={() => setShowNewSession(false)} aria-label="Закрыть">×</button>
            </div>
            {enabledAgentProfiles.length === 0 ? (
              <div className="empty-state">
                Нет включённых профилей агентов.
                <button onClick={() => { setShowNewSession(false); setView('agent_profiles'); refreshAgentProfiles() }}>
                  Открыть профили агентов
                </button>
              </div>
            ) : (
              <>
                <div className="modal-list" role="radiogroup" aria-label="Профиль агента">
                  {enabledAgentProfiles.map((p) => (
                    <label key={p.id} className={`modal-profile${pickedAgentProfile === p.id ? ' selected' : ''}`}>
                      <input
                        type="radio"
                        name="new-agent-profile"
                        checked={pickedAgentProfile === p.id}
                        onChange={() => setPickedAgentProfile(p.id)}
                      />
                      <span className="mp-name">{p.name}</span>
                      <span className="mp-meta muted mono">{p.provider} / {p.model}</span>
                    </label>
                  ))}
                </div>
                <div className="modal-actions">
                  <button onClick={() => { setShowNewSession(false); setView('agent_profiles'); refreshAgentProfiles() }}>
                    Управление профилями агентов
                  </button>
                  <button
                    className="primary"
                    disabled={!pickedAgentProfile || creating}
                    onClick={() => newAgent(pickedAgentProfile)}
                  >
                    {creating ? 'Создание…' : 'Создать'}
                  </button>
                </div>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

function agentProfileName(agentProfiles: AgentProfile[], id: string): string {
  return agentProfiles.find((p) => p.id === id)?.name ?? id.slice(-6)
}
