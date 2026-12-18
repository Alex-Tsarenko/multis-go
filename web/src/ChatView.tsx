import { useCallback, useEffect, useRef, useState } from 'react'
import { api, subscribeSession } from './api'
import { log } from './log'
import type { AgentStreamEvent, HistoryMessage, Profile, Session, Settings } from './types'

interface Props {
  session: Session | null
  profile: Profile | undefined
  settings: Settings | null
  onSessionUpdate: (s: Session) => void
  onError: (msg: string) => void
}

interface LiveEvent {
  type: string
  content: string
  data?: unknown
}

export function ChatView({ session, profile, settings, onSessionUpdate, onError }: Props) {
  const [messages, setMessages] = useState<HistoryMessage[]>([])
  const [live, setLive] = useState<LiveEvent[]>([])
  const [input, setInput] = useState('')
  const [agentStatus, setAgentStatus] = useState('idle')
  const [pendingConfirm, setPendingConfirm] = useState<{ name: string; args: string } | null>(null)
  const bottomRef = useRef<HTMLDivElement>(null)
  const sessionIdRef = useRef<string | null>(null)

  const filters = settings?.display_filters
  const showEvent = useCallback((type: string): boolean => {
    if (!filters) return true
    switch (type) {
      case 'reasoning': case 'text': return filters.reasoning
      case 'tool_call': return filters.tool_calls
      case 'tool_result': return filters.tool_results
      case 'confirmation': return filters.confirmations
      default: return true
    }
  }, [filters])

  // Загрузка истории и SSE-подписка при смене сессии.
  useEffect(() => {
    if (!session) {
      setMessages([])
      setLive([])
      sessionIdRef.current = null
      return
    }
    sessionIdRef.current = session.id
    log('ui', 'open chat session', { id: session.id })
    setMessages(session.messages ?? [])
    setLive([])
    setPendingConfirm(null)
    setAgentStatus('idle')
    // Восстановить состояние агента (например, после перезагрузки страницы).
    api.sessionState(session.id).then((st) => {
      if (sessionIdRef.current !== session.id) return
      setAgentStatus(st.agent_status)
      if (st.pending) {
        setPendingConfirm({ name: st.pending.tool_call.name, args: st.pending.tool_call.arguments })
      }
    }).catch(() => {})

    const reload = async () => {
      try {
        const s = await api.session(session.id)
        if (sessionIdRef.current === session.id) {
          setMessages(s.messages ?? [])
          onSessionUpdate(s)
        }
      } catch { /* ignore */ }
    }

    const unsub = subscribeSession(session.id, (ev: AgentStreamEvent) => {
      if (sessionIdRef.current !== session.id) return
      handleEvent(ev, reload)
    })
    return unsub
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session?.id])

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' })
  }, [messages, live])

  function handleEvent(ev: AgentStreamEvent, reload: () => Promise<void>) {
    switch (ev.type) {
      case 'status': {
        const st = ev.content ?? ''
        setAgentStatus(st)
        if (st === 'done' || st === 'error' || st === 'stopped' || st === 'idle') {
          setLive([]) // история уже содержит все события запуска
          setTimeout(reload, 300)
          setPendingConfirm(null)
        }
        break
      }
      case 'text':
        setLive((prev) => {
          const last = prev[prev.length - 1]
          if (last && last.type === 'text') {
            return [...prev.slice(0, -1), { ...last, content: last.content + (ev.content ?? '') }]
          }
          return [...prev, { type: 'text', content: ev.content ?? '' }]
        })
        break
      case 'tool_call': {
        const tc = ev.data as { name?: string; arguments?: string } | undefined
        setLive((prev) => [...prev, {
          type: 'tool_call',
          content: ev.content ?? '',
          data: { name: tc?.name, args: tc?.arguments },
        }])
        break
      }
      case 'tool_result':
        setLive((prev) => [...prev, { type: 'tool_result', content: ev.content ?? '' }])
        break
      case 'confirmation': {
        const d = ev.data as { tool_call?: { name: string; arguments: string } } | undefined
        setPendingConfirm({
          name: d?.tool_call?.name ?? 'action',
          args: d?.tool_call?.arguments ?? '',
        })
        setLive((prev) => [...prev, { type: 'confirmation', content: ev.content ?? '' }])
        break
      }
      case 'final':
        setLive((prev) => [...prev, { type: 'final', content: ev.content ?? '' }])
        setTimeout(reload, 300)
        break
      case 'error':
        setLive((prev) => [...prev, { type: 'error', content: ev.content ?? '' }])
        setTimeout(reload, 300)
        break
    }
  }

  const send = async () => {
    if (!session || !input.trim()) return
    const content = input.trim()
    log('ui', 'sendMessage', { session: session.id, len: content.length })
    setInput('')
    try {
      await api.sendMessage(session.id, content)
      setLive([])
      // Оптимистично добавляем сообщение.
      setMessages((prev) => [...prev, { role: 'user', content }])
    } catch (e) {
      setInput(content) // вернуть текст при ошибке
      onError((e as Error).message)
    }
  }

  const confirm = async (approved: boolean) => {
    if (!session) return
    log('ui', 'confirm', { session: session.id, approved })
    try {
      await api.confirm(session.id, approved)
      setPendingConfirm(null)
    } catch (e) {
      onError((e as Error).message)
    }
  }

  const stop = async () => {
    if (!session) return
    log('ui', 'stop', { session: session.id })
    try {
      await api.stop(session.id)
    } catch (e) {
      onError((e as Error).message)
    }
  }

  if (!session) {
    return (
      <div className="empty">
        <p>Выберите сессию или создайте новую.</p>
        {!profile && <p>Сначала создайте профиль модели во вкладке «Профили».</p>}
      </div>
    )
  }

  const running = agentStatus === 'running' || agentStatus.startsWith('step')
  const waiting = agentStatus === 'waiting_confirm' || pendingConfirm !== null
  const busy = running || waiting

  return (
    <div className="chat">
      <div className="chat-header">
        <span>Сессия {session.id.slice(-8)}</span>
        <span className="muted">{profile ? `${profile.name} · ${profile.provider}/${profile.model}` : ''}</span>
        <span className="muted">{session.workspace}</span>
        {running && <button className="danger" onClick={stop}>■ Стоп</button>}
      </div>

      <div className="messages">
        {messages.map((m, i) => (
          <MessageBlock key={i} msg={m} showEvent={showEvent} />
        ))}
        {live.filter((e) => showEvent(e.type === 'text' ? 'reasoning' : e.type)).map((e, i) => (
          <div key={`live-${i}`} className={`live-event ev-${e.type}`}>
            <EventContent ev={e} />
          </div>
        ))}
        {waiting && pendingConfirm && (
          <div className="confirm-box">
            <div><strong>Требуется подтверждение:</strong> {pendingConfirm.name}({pendingConfirm.args})</div>
            <div className="confirm-actions">
              <button className="primary" onClick={() => confirm(true)}>Подтвердить</button>
              <button className="danger" onClick={() => confirm(false)}>Отклонить</button>
            </div>
          </div>
        )}
        <div ref={bottomRef} />
      </div>

      <div className="composer">
        <textarea
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send() } }}
          placeholder="Сообщение… (Enter — отправить, Shift+Enter — новая строка)"
          disabled={busy}
          rows={2}
        />
        <button className="primary" onClick={send} disabled={!input.trim() || busy}>Отправить</button>
      </div>
    </div>
  )
}

function MessageBlock({ msg, showEvent }: { msg: HistoryMessage; showEvent: (t: string) => boolean }) {
  if (msg.role === 'user') {
    return <div className="msg user"><div className="bubble">{msg.content}</div></div>
  }
  if (msg.role === 'tool') {
    return (
      <div className="msg tool">
        <div className="bubble mono small">
          <strong>🔧 {msg.name}</strong> {msg.status === 'error' ? '(ошибка)' : ''}
          <pre>{msg.content.length > 2000 ? msg.content.slice(0, 2000) + '…' : msg.content}</pre>
        </div>
      </div>
    )
  }
  // assistant
  const errorEvent = msg.events?.filter((e) => e.type === 'error').pop()
  return (
    <div className="msg assistant">
      {msg.content && <div className="bubble">{msg.content}</div>}
      {msg.status === 'error' && errorEvent && (
        <div className="error-inline error-msg">{errorEvent.content}</div>
      )}
      {msg.tool_calls && msg.tool_calls.length > 0 && (
        <details className="steps" open={false}>
          <summary>Вызовы инструментов ({msg.tool_calls.length})</summary>
          {msg.tool_calls.map((tc, i) => (
            <div key={i} className="step mono small">→ {tc.name}({tc.arguments})</div>
          ))}
        </details>
      )}
      {(() => {
        const evs = (msg.events ?? []).filter((e) => e.type !== 'status' && showEvent(e.type))
        return evs.length > 0 && (
          <details className="steps">
            <summary>Ход рассуждений ({evs.length})</summary>
            {evs.map((e, i) => (
              <div key={i} className={`step ev-${e.type} mono small`}><EventContent ev={{ type: e.type, content: e.content }} /></div>
            ))}
          </details>
        )
      })()}
      {msg.status === 'stopped' && <div className="muted small">остановлено</div>}
    </div>
  )
}

function EventContent({ ev }: { ev: LiveEvent | { type: string; content: string } }) {
  switch (ev.type) {
    case 'text': case 'final':
      return <span className="stream-text">{ev.content}</span>
    case 'tool_call': {
      const d = (ev as LiveEvent).data as { name?: string; args?: string } | undefined
      return <span>⚙ {d?.name ?? ''} {d?.args ?? ev.content}</span>
    }
    case 'tool_result':
      return <span className="muted">↳ {ev.content}</span>
    case 'confirmation':
      return <span className="warn">⏸ {ev.content}</span>
    case 'error':
      return <span className="error-inline">✕ {ev.content}</span>
    case 'status':
      return null
    default:
      return <span className="muted">{ev.content}</span>
  }
}
