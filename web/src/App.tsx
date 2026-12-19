import { useCallback, useEffect, useRef, useState } from 'react'
import { api, subscribeSession } from './api'
import { log } from './log'
import type { AgentStreamEvent, Profile, Session, Settings } from './types'
import { ChatView } from './ChatView'
import { ProfilesView } from './ProfilesView'
import { SettingsView } from './SettingsView'

type View = 'chat' | 'profiles' | 'settings'

export default function App() {
  const [view, setView] = useState<View>('chat')
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [sessions, setSessions] = useState<Session[]>([])
  const [current, setCurrent] = useState<Session | null>(null)
  const [settings, setSettings] = useState<Settings | null>(null)
  const [error, setError] = useState('')
  const [creating, setCreating] = useState(false)
  const [newProfileId, setNewProfileId] = useState('')

  const refreshProfiles = useCallback(() => {
    api.profiles().then((p) => setProfiles(p ?? [])).catch((e) => setError(e.message))
  }, [])
  const refreshSessions = useCallback(() => {
    api.sessions().then((s) => setSessions(s ?? [])).catch((e) => setError(e.message))
  }, [])

  useEffect(() => {
    refreshProfiles()
    refreshSessions()
    api.settings().then(setSettings).catch(() => {})
  }, [refreshProfiles, refreshSessions])

  const openSession = async (id: string) => {
    log('ui', 'openSession', { id })
    try {
      setCurrent(await api.session(id))
      setView('chat')
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const newSession = async (profileId: string) => {
    if (creating) return
    log('ui', 'newSession', { profileId })
    setCreating(true)
    try {
      const s = await api.createSession(profileId)
      await refreshSessions()
      setCurrent(s)
      setView('chat')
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

  return (
    <div className="app">
      <aside className="sidebar">
        <h1>multis-go</h1>
        <nav>
          <button className={view === 'chat' ? 'active' : ''} onClick={() => { log('ui', 'nav', { view: 'chat' }); setView('chat') }}>Чат</button>
          <button className={view === 'profiles' ? 'active' : ''} onClick={() => { log('ui', 'nav', { view: 'profiles' }); setView('profiles'); refreshProfiles() }}>Профили</button>
          <button className={view === 'settings' ? 'active' : ''} onClick={() => { log('ui', 'nav', { view: 'settings' }); setView('settings') }}>Настройки</button>
        </nav>
        {view === 'chat' && (
          <div className="sessions">
            <div className="section-title">Новая сессия</div>
            <select value={newProfileId} onChange={(e) => setNewProfileId(e.target.value)}>
              <option value="" disabled>Выберите профиль…</option>
              {profiles.filter((p) => p.enabled).map((p) => (
                <option key={p.id} value={p.id}>{p.name} ({p.provider}/{p.model})</option>
              ))}
            </select>
            <button disabled={creating || !newProfileId} onClick={() => newSession(newProfileId)}>Создать</button>
            {profiles.every((p) => !p.enabled) && (
              <div className="muted small">Нет включённых профилей — создайте во вкладке «Профили»</div>
            )}
            <div className="section-title">Сессии</div>
            {sessions.map((s) => (
              <div key={s.id} className={`session-item ${current?.id === s.id ? 'active' : ''}`}>
                <span onClick={() => openSession(s.id)}>{s.id.slice(-6)} · {profileName(profiles, s.profile_id)}</span>
                <button className="danger" onClick={() => deleteSession(s.id)}>×</button>
              </div>
            ))}
          </div>
        )}
      </aside>
      <main className="main">
        <div className="project-bar">
          <span className="pf-icon">▸</span>
          <span className="pf-path" title={settings?.workspace || 'домашний каталог'}>
            {settings?.workspace || '~'}
          </span>
          <button onClick={selectFolder}>Выбрать</button>
        </div>
        {error && <div className="error-banner" onClick={() => setError('')}>{error}</div>}
        {view === 'chat' && (
          <ChatView
            session={current}
            profile={profiles.find((p) => p.id === current?.profile_id)}
            settings={settings}
            onSessionUpdate={(s) => { setCurrent(s); refreshSessions() }}
            onError={setError}
          />
        )}
        {view === 'profiles' && <ProfilesView profiles={profiles} onChanged={refreshProfiles} />}
        {view === 'settings' && settings && (
          <SettingsView settings={settings} onSaved={(s) => setSettings(s)} />
        )}
      </main>
    </div>
  )
}

function profileName(profiles: Profile[], id: string): string {
  return profiles.find((p) => p.id === id)?.name ?? id.slice(-6)
}
