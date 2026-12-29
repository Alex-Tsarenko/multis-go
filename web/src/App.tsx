import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import { log } from './log'
import type { SessionTemplate, Session, Settings } from './types'
import { ChatView } from './ChatView'
import { SessionTemplatesView } from './SessionTemplatesView'
import { SettingsView } from './SettingsView'

type View = 'chat' | 'session_templates' | 'settings'

interface BuiltinCommand {
  cmd: string
  desc: string
  view: View
  openSessions?: boolean
  terminal?: boolean
  // server: команда обрабатывается на сервере — отправляется как сообщение сессии.
  server?: boolean
}

const BUILTIN_COMMANDS: BuiltinCommand[] = [
  { cmd: '/help', desc: 'Список команд', view: 'chat', server: true },
  { cmd: '/clear', desc: 'Очистить историю', view: 'chat', server: true },
  { cmd: '/clearlog', desc: 'Очистить лог сервера', view: 'chat', server: true },
  { cmd: '/stop', desc: 'Остановить запуск', view: 'chat', server: true },
  { cmd: '/settings', desc: 'Настройки', view: 'settings' },
  { cmd: '/session templates', desc: 'Шаблоны сессий', view: 'session_templates' },
  { cmd: '/list', desc: 'Список сессий', view: 'chat', openSessions: true },
  { cmd: '/chat', desc: 'Вернуться в чат', view: 'chat' },
  { cmd: '/1', desc: 'Терминал сессии', view: 'chat', terminal: true },
  { cmd: '/0', desc: 'Вернуться в чат', view: 'chat', terminal: false },
]

export default function App() {
  const [view, setView] = useState<View>('chat')
  const [sessionTemplates, setSessionTemplates] = useState<SessionTemplate[]>([])
  const [sessions, setSessions] = useState<Session[]>([])
  const [current, setCurrent] = useState<Session | null>(null)
  const [settings, setSettings] = useState<Settings | null>(null)
  const [error, setError] = useState('')
  const [creating, setCreating] = useState(false)
  const [showNewSession, setShowNewSession] = useState(false)
  const [showSessions, setShowSessions] = useState(false)
  const [pickedSessionTemplate, setPickedSessionTemplate] = useState('')
  const [termMode, setTermMode] = useState(false)

  const refreshSessionTemplates = useCallback(() => {
    api.sessionTemplates().then((t) => setSessionTemplates(t ?? [])).catch((e) => setError(e.message))
  }, [])
  const refreshSessions = useCallback(() => {
    api.sessions().then((s) => setSessions(s ?? [])).catch((e) => setError(e.message))
  }, [])

  useEffect(() => {
    refreshSessionTemplates()
    // При загрузке (обновление страницы, рестарт сервера) открываем последнюю сессию.
    api.sessions()
      .then((s) => {
        const list = s ?? []
        setSessions(list)
        const latest = list.reduce<Session | null>(
          (acc, x) => (acc === null || x.created_at > acc.created_at ? x : acc),
          null,
        )
        if (latest) openSession(latest.id)
      })
      .catch((e) => setError(e.message))
    api.settings().then(setSettings).catch(() => {})
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refreshSessionTemplates])

  // Escape: закрыть верхний слой (модалка, поповер сессий), иначе — вернуться в чат.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      if (showNewSession) { setShowNewSession(false); return }
      if (showSessions) { setShowSessions(false); return }
      if (termMode) { setTermMode(false); return }
      if (view !== 'chat') setView('chat')
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [showNewSession, showSessions, termMode, view])

  const openSession = async (id: string) => {
    log('ui', 'openSession', { id })
    try {
      setCurrent(await api.session(id))
      setTermMode(false)
      setView('chat')
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const newSession = async (templateId: string) => {
    if (creating || !templateId) return
    log('ui', 'newSession', { templateId })
    setCreating(true)
    try {
      const s = await api.createSession(templateId)
      await refreshSessions()
      setCurrent(s)
      setTermMode(false)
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
      if (current?.id === id) { setCurrent(null); setTermMode(false) }
      refreshSessions()
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const enabledSessionTemplates = sessionTemplates.filter((t) => t.enabled)

  // Встроенные команды вида "/settings" выполняются без LLM.
  // Локальные меняют интерфейс; server-команды уходят сообщением в сессию.
  // Допускается однозначный префикс (например, "/sett" → "/settings").
  // Возвращает: 'local' — обработано интерфейсом, 'remote' — команда сессии,
  // 'unknown' — такой команды нет.
  const runBuiltinCommand = (input: string): 'local' | 'remote' | 'unknown' => {
    const text = input.trim().toLowerCase()
    let cmd = BUILTIN_COMMANDS.find((c) => c.cmd === text)
    if (!cmd) {
      const matches = BUILTIN_COMMANDS.filter((c) => c.cmd.startsWith(text))
      if (matches.length === 1) cmd = matches[0]
    }
    if (!cmd) return 'unknown'
    if (cmd.server) return 'remote'
    log('ui', 'builtinCommand', { cmd: cmd.cmd })
    if (cmd.terminal !== undefined) {
      if (cmd.terminal && !current) {
        setError('Сначала откройте сессию')
        return 'local'
      }
      setTermMode(cmd.terminal)
    }
    setView(cmd.view)
    if (cmd.view === 'session_templates') refreshSessionTemplates()
    if (cmd.openSessions) setShowSessions(true)
    return 'local'
  }

  // Кнопка «+» и поповер сессий рендерятся внутри поля ввода чата.
  const sessionsMenu = (
    <>
      <button
        className="composer-add"
        onClick={() => setShowSessions((v) => !v)}
        aria-label="Сессии"
        aria-expanded={showSessions}
        title="Сессии"
      >
        +
      </button>
      {showSessions && (
        <>
          <div className="popover-backdrop" onClick={() => setShowSessions(false)} />
          <div className="sessions-pop" role="menu" aria-label="Сессии">
            <button
              className="primary new-session-btn"
              onClick={() => { setShowSessions(false); setPickedSessionTemplate(''); setShowNewSession(true) }}
            >
              + Новая сессия
            </button>
            {sessions.length === 0 && (
              <div className="empty-state small">Нет сессий</div>
            )}
            {sessions.map((s) => (
              <div key={s.id} className={`session-item ${current?.id === s.id ? 'active' : ''}`}>
                <span onClick={() => { setShowSessions(false); openSession(s.id) }} title={s.workspace}>{s.title || `${s.id.slice(-6)} · ${templateName(sessionTemplates, s.template_id)}`}</span>
                <button className="danger" onClick={() => deleteSession(s.id)} aria-label={`Удалить сессию ${s.id.slice(-6)}`}>×</button>
              </div>
            ))}
          </div>
        </>
      )}
    </>
  )

  return (
    <div className="app">
      <main className="main">
        <div className="project-bar">
          {view !== 'chat' && (
            <button onClick={() => { log('ui', 'nav', { view: 'chat' }); setView('chat') }} aria-label="Вернуться в чат">
              ‹ Чат
            </button>
          )}
          <span
            className="pf-path"
            title={`${settings?.workspace || '~'} — нажмите, чтобы выбрать папку`}
            onClick={selectFolder}
            role="button"
            tabIndex={0}
            onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); selectFolder() } }}
          >
            {settings?.workspace || '~'}
          </span>
        </div>
        {error && <div className="error-banner" onClick={() => setError('')}>{error}</div>}
        {view === 'chat' && (
          <ChatView
            session={current}
            template={sessionTemplates.find((t) => t.id === current?.template_id)}
            hasSessionTemplates={enabledSessionTemplates.length > 0}
            settings={settings}
            builtinCommands={BUILTIN_COMMANDS}
            onBuiltinCommand={runBuiltinCommand}
            terminalMode={termMode}
            sessionsMenu={sessionsMenu}
            onSessionUpdate={(s) => { setCurrent(s); refreshSessions() }}
            onError={setError}
          />
        )}
        {view === 'session_templates' && <SessionTemplatesView sessionTemplates={sessionTemplates} onChanged={refreshSessionTemplates} />}
        {view === 'settings' && settings && (
          <SettingsView settings={settings} onSaved={(s) => setSettings(s)} onExit={() => setView('chat')} />
        )}
      </main>

      <button
        className="settings-fab"
        onClick={() => { log('ui', 'nav', { view: 'settings' }); setView('settings') }}
        aria-label="Настройки"
        title="Настройки"
      >
        ⚙
      </button>

      {showNewSession && (
        <div className="modal-backdrop" onClick={() => setShowNewSession(false)}>
          <div
            className="modal"
            role="dialog"
            aria-modal="true"
            aria-label="Новая сессия"
            onClick={(e) => e.stopPropagation()}
            onKeyDown={(e) => { if (e.key === 'Escape') setShowNewSession(false) }}
          >
            <div className="modal-head">
              <h3>Новая сессия</h3>
              <button className="danger" onClick={() => setShowNewSession(false)} aria-label="Закрыть">×</button>
            </div>
            {enabledSessionTemplates.length === 0 ? (
              <div className="empty-state">
                Нет включённых шаблонов сессий.
                <button onClick={() => { setShowNewSession(false); setView('session_templates'); refreshSessionTemplates() }}>
                  Открыть шаблоны сессий
                </button>
              </div>
            ) : (
              <>
                <div className="modal-list" role="radiogroup" aria-label="Шаблон сессии">
                  {enabledSessionTemplates.map((t) => (
                    <label key={t.id} className={`modal-template${pickedSessionTemplate === t.id ? ' selected' : ''}`}>
                      <input
                        type="radio"
                        name="new-session-template"
                        checked={pickedSessionTemplate === t.id}
                        onChange={() => setPickedSessionTemplate(t.id)}
                      />
                      <span className="mp-name">{t.name}</span>
                      <span className="mp-meta muted mono">{t.provider} / {t.model}</span>
                    </label>
                  ))}
                </div>
                <div className="modal-actions">
                  <button onClick={() => { setShowNewSession(false); setView('session_templates'); refreshSessionTemplates() }}>
                    Управление шаблонами сессий
                  </button>
                  <button
                    className="primary"
                    disabled={!pickedSessionTemplate || creating}
                    onClick={() => newSession(pickedSessionTemplate)}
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

function templateName(sessionTemplates: SessionTemplate[], id: string): string {
  return sessionTemplates.find((t) => t.id === id)?.name ?? id.slice(-6)
}
