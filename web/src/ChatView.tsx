import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { api, subscribeSession, subscribeTerminal } from './api'
import { log } from './log'
import type { RunEvent, SessionTemplate, StreamEvent, HistoryMessage, Session, Settings, TerminalEvent } from './types'

interface Props {
  session: Session | null
  template: SessionTemplate | undefined
  hasSessionTemplates: boolean
  settings: Settings | null
  builtinCommands: { cmd: string; desc: string }[]
  onBuiltinCommand: (input: string) => 'local' | 'remote' | 'unknown'
  terminalMode?: boolean
  sessionsMenu?: React.ReactNode
  onSessionUpdate: (s: Session) => void
  onError: (msg: string) => void
}

interface LiveEvent {
  type: string
  content: string
  data?: unknown
}

interface PendingConfirm {
  name: string
  args: string
  reason: string
}

// Маппинг типов событий на фильтры отображения.
const FILTER_BY_TYPE: Record<string, keyof NonNullable<Settings['display_filters']>> = {
  text: 'model_text',
  final: 'model_text',
  reasoning: 'reasoning',
  tool_call: 'tool_calls',
  tool_result: 'tool_results',
  confirmation: 'confirmations',
  error: 'errors',
}

const STATUS_LABELS: Record<string, string> = {
  idle: 'ожидание',
  running: 'выполняется',
  'step1': 'выполняется',
  waiting_confirm: 'ожидает подтверждения',
  done: 'завершено',
  error: 'ошибка',
  stopped: 'остановлено',
}

const EV_LABELS: Record<string, string> = {
  text: 'текст',
  reasoning: 'рассуждение',
  tool_call: 'инструмент',
  tool_result: 'результат',
  confirmation: 'подтверждение',
  final: 'ответ',
  error: 'ошибка',
}

function statusLabel(s: string): string {
  if (s.startsWith('step')) return 'выполняется'
  return STATUS_LABELS[s] ?? s
}

const HIST_LIMIT = 200

function loadHistory(key: string): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(key) ?? '[]')
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []
  } catch {
    return []
  }
}

// История введённых промптов в localStorage: ArrowUp — старше, ArrowDown — новее,
// в конце истории возвращается сохранённый черновик.
function usePromptHistory(storageKey: string, value: string, setValue: (v: string) => void) {
  const [hist, setHist] = useState<string[]>([])
  const [pos, setPos] = useState(-1) // -1 — черновик, 0 — самая свежая запись
  const draft = useRef('')

  useEffect(() => {
    setHist(loadHistory(storageKey))
    setPos(-1)
    draft.current = ''
  }, [storageKey])

  const onChange = (v: string) => {
    setPos(-1)
    draft.current = ''
    setValue(v)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLElement>): boolean => {
    if (hist.length === 0) return false
    const el = e.currentTarget as HTMLInputElement | HTMLTextAreaElement
    const caret = el.selectionStart ?? value.length
    if (e.key === 'ArrowUp') {
      // В многострочном поле вверх работает только с первой строки.
      if (value.slice(0, caret).includes('\n')) return false
      e.preventDefault()
      if (pos === -1) draft.current = value
      const next = Math.min(pos + 1, hist.length - 1)
      setPos(next)
      setValue(hist[next])
      return true
    }
    if (e.key === 'ArrowDown') {
      if (pos === -1) return false
      if (value.slice(caret).includes('\n')) return false
      e.preventDefault()
      const next = pos - 1
      if (next < 0) {
        setPos(-1)
        setValue(draft.current)
      } else {
        setPos(next)
        setValue(hist[next])
      }
      return true
    }
    return false
  }

  const remember = (v: string) => {
    const t = v.trim()
    if (!t) return
    setHist((prev) => {
      if (prev[0] === t) return prev
      const next = [t, ...prev].slice(0, HIST_LIMIT)
      try { localStorage.setItem(storageKey, JSON.stringify(next)) } catch { /* ignore */ }
      return next
    })
    setPos(-1)
    draft.current = ''
  }

  return { onChange, onKeyDown, remember }
}

export function ChatView({ session, template, hasSessionTemplates, settings, builtinCommands, onBuiltinCommand, terminalMode = false, sessionsMenu, onSessionUpdate, onError }: Props) {
  const [messages, setMessages] = useState<HistoryMessage[]>([])
  const [live, setLive] = useState<LiveEvent[]>([])
  const [input, setInput] = useState('')
  const [runStatus, setRunStatus] = useState('idle')
  const [pendingConfirm, setPendingConfirm] = useState<PendingConfirm | null>(null)
  const [ctxUsage, setCtxUsage] = useState<{ prompt: number; completion: number } | null>(null)
  const [showScrollBtn, setShowScrollBtn] = useState(false)
  const [termOutput, setTermOutput] = useState('')
  const [termInput, setTermInput] = useState('')
  const [termPending, setTermPending] = useState<{ command: string; reason: string } | null>(null)
  const [cmdSel, setCmdSel] = useState(0)
  const bottomRef = useRef<HTMLDivElement>(null)
  const messagesRef = useRef<HTMLDivElement>(null)
  const promptRef = useRef<HTMLElement | null>(null)
  const setPromptRef = (el: HTMLInputElement | HTMLTextAreaElement | null) => { promptRef.current = el }
  const sessionIdRef = useRef<string | null>(null)
  const stickBottom = useRef(true)

  const filters = settings?.display_filters
  const showEvent = useCallback((type: string): boolean => {
    if (!filters) return true
    const key = FILTER_BY_TYPE[type]
    return key ? filters[key] !== false : true
  }, [filters])

  // Автодополнение встроенных команд при вводе текста, начинающегося с '/'.
  const cmdQuery = input.startsWith('/') ? input.trim().toLowerCase() : null
  const cmdSuggestions = cmdQuery === null
    ? []
    : builtinCommands.filter((c) => c.cmd.startsWith(cmdQuery))

  // Сброс выделения при смене запроса; зажимание в пределах списка.
  useEffect(() => { setCmdSel(0) }, [cmdQuery])
  const selIndex = cmdSuggestions.length === 0 ? -1 : Math.min(cmdSel, cmdSuggestions.length - 1)

  const moveCmdSel = (dir: 1 | -1) => {
    if (cmdSuggestions.length === 0) return
    setCmdSel((s) => (s + dir + cmdSuggestions.length) % cmdSuggestions.length)
  }

  const pickCmd = (i: number) => setInput(cmdSuggestions[i].cmd)

  // Обработка клавиш при открытой подсказке команд.
  // Возвращает true, если клавиша обработана и отправлять не нужно.
  const cmdKeyDown = (e: KeyboardEvent<HTMLElement>): boolean => {
    if (cmdSuggestions.length === 0) return false
    if (e.key === 'ArrowDown') { e.preventDefault(); moveCmdSel(1); return true }
    if (e.key === 'ArrowUp') { e.preventDefault(); moveCmdSel(-1); return true }
    if (e.key === 'Enter' && selIndex >= 0) {
      const picked = cmdSuggestions[selIndex].cmd
      if (input.trim() !== picked) {
        e.preventDefault()
        pickCmd(selIndex)
        return true
      }
    }
    return false
  }

  // История промптов: чат и терминал хранятся отдельно для каждой сессии.
  const chatHistory = usePromptHistory(`multis:hist:chat:${session?.id ?? 'none'}`, input, setInput)
  const termHistory = usePromptHistory(`multis:hist:term:${session?.id ?? 'none'}`, termInput, setTermInput)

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
    setCtxUsage(null)
    setRunStatus('idle')
    stickBottom.current = true
    setShowScrollBtn(false)
    // Восстановить состояние запуска (например, после перезагрузки страницы).
    api.sessionState(session.id).then((st) => {
      if (sessionIdRef.current !== session.id) return
      setRunStatus(st.status)
      if (st.usage) setCtxUsage(st.usage)
      if (st.pending) {
        setPendingConfirm({
          name: st.pending.tool_call.name,
          args: st.pending.tool_call.arguments,
          reason: st.pending.reason ?? 'Действие может быть потенциально опасным',
        })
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

    const unsub = subscribeSession(session.id, (ev: StreamEvent) => {
      if (sessionIdRef.current !== session.id) return
      handleEvent(ev, reload)
    })
    return unsub
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session?.id])

  // Подписка на вывод терминала, пока включён режим /1.
  useEffect(() => {
    if (!terminalMode || !session) {
      setTermOutput('')
      setTermInput('')
      return
    }
    const sid = session.id
    setTermOutput('')
    setTermInput('')
    setTermPending(null)
    const unsub = subscribeTerminal(sid, (ev: TerminalEvent) => {
      if (sessionIdRef.current !== sid) return
      if (ev.type === 'out' && ev.content) {
        setTermOutput((prev) => (prev + ev.content!).slice(-200000))
      } else if (ev.type === 'done') {
        setTermOutput((prev) => {
          const sep = prev === '' || prev.endsWith('\n') ? '' : '\n'
          return prev + `${sep}[exit ${ev.code ?? 0}]\n`
        })
      } else if (ev.type === 'confirm') {
        setTermPending({
          command: ev.content ?? '',
          reason: ev.reason ?? 'Команда может быть потенциально опасной',
        })
      }
    })
    return unsub
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [terminalMode, session?.id])

  // Фокус в поле ввода при открытии чата, смене сессии и выходе из терминала.
  useEffect(() => {
    promptRef.current?.focus()
  }, [session?.id, terminalMode])

  // Автопрокрутка — только если пользователь и так у нижнего края.
  useEffect(() => {
    if (stickBottom.current) {
      bottomRef.current?.scrollIntoView({ behavior: 'smooth' })
    }
  }, [messages, live, termOutput, termPending, pendingConfirm])

  const onMessagesScroll = () => {
    const el = messagesRef.current
    if (!el) return
    const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 80
    stickBottom.current = nearBottom
    setShowScrollBtn(!nearBottom)
  }

  const scrollToBottom = () => {
    stickBottom.current = true
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' })
    setShowScrollBtn(false)
  }

  function handleEvent(ev: StreamEvent, reload: () => Promise<void>) {
    switch (ev.type) {
      case 'status': {
        const st = ev.content ?? ''
        if (st === 'title_updated') {
          reload()
          break
        }
        setRunStatus(st)
        if (st === 'done' || st === 'error' || st === 'stopped' || st === 'idle') {
          setLive([]) // история сессии уже содержит prompt и результаты запуска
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
        const d = ev.data as { tool_call?: { name: string; arguments: string }; reason?: string } | undefined
        setPendingConfirm({
          name: d?.tool_call?.name ?? 'action',
          args: d?.tool_call?.arguments ?? '',
          reason: d?.reason ?? 'Действие может быть потенциально опасным',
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
      case 'usage': {
        const u = ev.data as { prompt?: number; completion?: number } | undefined
        if (u?.prompt) setCtxUsage({ prompt: u.prompt, completion: u.completion ?? 0 })
        break
      }
    }
  }

  const runCommand = (text: string) => {
    const t = text.trim()
    setInput('')
    chatHistory.remember(t)
    const r = t.startsWith('/') ? onBuiltinCommand(t) : 'unknown'
    if (r === 'remote') {
      onError('Команда доступна только в открытой сессии')
    } else if (r !== 'local') {
      onError(`Неизвестная команда: ${t}`)
    }
  }

  const send = async () => {
    if (!session || !input.trim()) return
    const content = input.trim()
    // Встроенные команды: локальные (/settings, /1, /0…) обрабатывает
    // интерфейс, серверные (/help, /clear…) уходят сообщением в сессию.
    if (content.startsWith('/')) {
      const r = onBuiltinCommand(content)
      if (r === 'local') {
        setInput('')
        return
      }
      if (r === 'unknown') {
        setInput('')
        onError(`Неизвестная команда: ${content}`)
        return
      }
    }
    log('ui', 'sendMessage', { session: session.id, len: content.length })
    setInput('')
    chatHistory.remember(content)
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

  // Строка терминала: '/0' — локальный выход в чат, остальное — в shell.
  const sendTerm = async () => {
    if (!session) return
    const line = termInput
    setTermInput('')
    if (!line.trim()) return
    if (line === '/0') {
      onBuiltinCommand('/0')
      return
    }
    log('ui', 'terminalInput', { session: session.id, len: line.length })
    setTermOutput((prev) => prev + `$ ${line}\n`)
    termHistory.remember(line)
    try {
      await api.terminalInput(session.id, line)
    } catch (e) {
      onError((e as Error).message)
    }
  }

  // Решение по команде терминала, ожидающей подтверждения.
  const termConfirm = async (approved: boolean) => {
    if (!session) return
    log('ui', 'terminalConfirm', { session: session.id, approved })
    try {
      await api.terminalConfirm(session.id, approved)
      setTermPending(null)
    } catch (e) {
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
        {!hasSessionTemplates && <p>Сначала создайте шаблон сессии — например, командой /session templates.</p>}
        <div className="cmd-wrap">
          {cmdSuggestions.length > 0 && (
            <div className="cmd-suggest" role="listbox" aria-label="Команды">
              {cmdSuggestions.map((c, i) => (
                <button key={c.cmd} type="button" role="option" aria-selected={i === selIndex}
                  className={`cmd-item${i === selIndex ? ' active' : ''}`}
                  onMouseEnter={() => setCmdSel(i)}
                  onClick={() => pickCmd(i)}>
                  <span className="mono">{c.cmd}</span>
                  <span className="cmd-desc muted">{c.desc}</span>
                </button>
              ))}
            </div>
          )}
          <div className="cmd-bar">
            {sessionsMenu}
            <span className="cmd-prompt" aria-hidden="true">›</span>
            <input
              ref={setPromptRef}
              value={input}
              onChange={(e) => chatHistory.onChange(e.target.value)}
              onKeyDown={(e) => {
                if (cmdKeyDown(e) || chatHistory.onKeyDown(e)) return
                if (e.key === 'Enter') {
                  e.preventDefault()
                  const t = input.trim()
                  if (t.startsWith('/')) runCommand(t)
                }
              }}
              placeholder="Команда: /settings, /session templates"
              aria-label="Команда"
            />
          </div>
        </div>
      </div>
    )
  }

  const running = runStatus === 'running' || runStatus.startsWith('step')
  const waiting = runStatus === 'waiting_confirm' || pendingConfirm !== null
  const busy = running || waiting

  // Группируем tool-сообщения с предшествующим assistant-шагом:
  // вызов инструмента и его результат сворачиваются одним блоком.
  const blocks: { key: number; msg: HistoryMessage; tools: HistoryMessage[] }[] = []
  for (let i = 0; i < messages.length; i++) {
    const m = messages[i]
    if (m.role === 'assistant' && (m.tool_calls?.length ?? 0) > 0) {
      const start = i
      const tools: HistoryMessage[] = []
      while (tools.length < m.tool_calls!.length && i + 1 < messages.length && messages[i + 1].role === 'tool') {
        tools.push(messages[++i])
      }
      blocks.push({ key: start, msg: m, tools })
    } else {
      blocks.push({ key: i, msg: m, tools: [] })
    }
  }

  const termActive = terminalMode && !!session

  // Размер окна: явный num_ctx из provider_options шаблона, иначе дефолт Ollama (4096).
  const numCtxOpt = template?.params.provider_options?.num_ctx
  const ctxWindow = typeof numCtxOpt === 'number' && numCtxOpt > 0 ? Math.floor(numCtxOpt)
    : template?.provider === 'ollama' ? 4096 : null

  return (
    <div className="chat">
      <div className="messages" ref={messagesRef} onScroll={onMessagesScroll}>
        {termActive ? (
          <pre className="term-out">{termOutput || 'Терминал сессии — введите команду.'}</pre>
        ) : (
          <>
            {blocks.map((b) => (
              <MessageBlock key={b.key} msg={b.msg} toolResults={b.tools} showEvent={showEvent} />
            ))}
            {live.filter((e) => showEvent(e.type)).map((e, i) => (
              <EventRow key={`live-${i}`} ev={e} live />
            ))}
          </>
        )}
        <div ref={bottomRef} />
      </div>
      {showScrollBtn && (
        <button className="scroll-bottom" onClick={scrollToBottom} aria-label="Прокрутить вниз">↓</button>
      )}

      <div className="chat-bottom">
      {((termActive && termPending) || (!termActive && pendingConfirm)) && (
        <div className="confirm-dock">
          {termActive && termPending && (
            <ConfirmCard
              pending={{ name: 'terminal', args: termPending.command, reason: termPending.reason }}
              onConfirm={termConfirm}
            />
          )}
          {!termActive && pendingConfirm && (
            <ConfirmCard pending={pendingConfirm} onConfirm={confirm} />
          )}
        </div>
      )}
      <div className="composer">
        {sessionsMenu}
        {termActive ? (
          <>
            <span className="cmd-prompt term-prompt" aria-hidden="true">$</span>
            <input
              className="term-input"
              value={termInput}
              onChange={(e) => termHistory.onChange(e.target.value)}
              onKeyDown={(e) => {
                if (termHistory.onKeyDown(e)) return
                if (e.key === 'Enter') { e.preventDefault(); sendTerm() }
              }}
              placeholder="Команда… (/0 или Esc — вернуться в чат)"
              aria-label="Команда терминала"
              autoFocus
            />
          </>
        ) : (
          <>
            {cmdSuggestions.length > 0 && (
              <div className="cmd-suggest" role="listbox" aria-label="Команды">
                {cmdSuggestions.map((c, i) => (
                  <button key={c.cmd} type="button" role="option" aria-selected={i === selIndex}
                    className={`cmd-item${i === selIndex ? ' active' : ''}`}
                    onMouseEnter={() => setCmdSel(i)}
                    onClick={() => pickCmd(i)}>
                    <span className="mono">{c.cmd}</span>
                    <span className="cmd-desc muted">{c.desc}</span>
                  </button>
                ))}
              </div>
            )}
            <textarea
              ref={setPromptRef}
              value={input}
              onChange={(e) => chatHistory.onChange(e.target.value)}
              onKeyDown={(e) => {
                if (cmdKeyDown(e) || chatHistory.onKeyDown(e)) return
                if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send() }
              }}
              placeholder="Сообщение… (Enter — отправить, Shift+Enter — новая строка)"
              disabled={busy}
              rows={2}
              aria-label="Сообщение"
            />
            <button className="primary" onClick={send} disabled={!input.trim() || busy} aria-label="Отправить сообщение">
              Отправить
            </button>
          </>
        )}
      </div>

      <div className="chat-header">
        <div className="chat-title">
          <span className="chat-name">{session.title || `Сессия …${session.id.slice(-8)}`}</span>
          <span className={`status-badge st-${runStatus === 'waiting_confirm' ? 'waiting' : runStatus}`}>
            {statusLabel(runStatus)}
          </span>
        </div>
        <div className="chat-meta muted">
          {template ? `${template.name} · ${template.provider}/${template.model}` : ''}
          {session.workspace && <span className="chat-ws" title={session.workspace}> · {session.workspace}</span>}
          {ctxUsage && (
            <span className="chat-ctx" title="Токены контекстного окна">
              {' '}· контекст: {fmtTokens(ctxUsage.prompt)}{ctxWindow ? ` / ${fmtTokens(ctxWindow)}` : ''}
            </span>
          )}
        </div>
        {running && (
          <button className="danger chat-stop" onClick={stop} aria-label="Остановить запуск">■ Стоп</button>
        )}
      </div>
      </div>
    </div>
  )
}

function fmtTokens(n: number): string {
  return n >= 1000 ? `${(n / 1000).toFixed(1)}k` : String(n)
}

// formatArgs делает JSON-аргументы читаемыми (pretty print).
function formatArgs(args: string): string {
  try {
    return JSON.stringify(JSON.parse(args), null, 2)
  } catch {
    return args
  }
}

// EventRow — единый ряд события запуска (и live, и из истории).
function EventRow({ ev, live = false }: { ev: LiveEvent | RunEvent | { type: string; content: string; data?: unknown }; live?: boolean }) {
  const label = EV_LABELS[ev.type] ?? ev.type
  return (
    <div className={`ev-row ev-${ev.type}${live ? ' live' : ''}`}>
      <span className="ev-tag">{label}</span>
      <div className="ev-body">
        <EventContent ev={ev} />
      </div>
    </div>
  )
}

function EventContent({ ev }: { ev: { type: string; content: string; data?: unknown } }) {
  switch (ev.type) {
    case 'text': case 'final': case 'reasoning':
      return <span className="stream-text">{ev.content}</span>
    case 'tool_call': {
      const d = ev.data as { name?: string; args?: string } | undefined
      const name = d?.name ?? ev.content.split('(')[0]
      const args = d?.args ?? ''
      return (
        <span className="ev-inline mono">
          {name}
          {args && <code className="ev-args">{args}</code>}
        </span>
      )
    }
    case 'tool_result':
      return <span className="ev-result">{ev.content}</span>
    case 'confirmation':
      return <span className="ev-warn">{ev.content}</span>
    case 'error':
      return <span className="ev-error">{ev.content}</span>
    case 'status':
      return null
    default:
      return <span className="muted">{ev.content}</span>
  }
}

function ConfirmCard({ pending, onConfirm }: {
  pending: PendingConfirm
  onConfirm: (approved: boolean) => void
}) {
  return (
    <div className="confirm-box" role="alertdialog" aria-label="Требуется подтверждение действия">
      <div className="confirm-title">Требуется подтверждение</div>
      <div className="confirm-tool mono">{pending.name}</div>
      {pending.args && <pre className="confirm-args">{formatArgs(pending.args)}</pre>}
      <div className="muted small">{pending.reason}</div>
      <div className="confirm-actions">
        <button className="primary" onClick={() => onConfirm(true)}>Подтвердить действие</button>
        <button className="danger" onClick={() => onConfirm(false)}>Отклонить</button>
      </div>
    </div>
  )
}

function MessageBlock({ msg, toolResults, showEvent }: {
  msg: HistoryMessage
  toolResults?: HistoryMessage[]
  showEvent: (t: string) => boolean
}) {
  if (msg.role === 'user') {
    return <div className="msg user"><div className="bubble">{msg.content}</div></div>
  }
  if (msg.role === 'tool') {
    if (!showEvent('tool_result')) return null
    return (
      <div className="msg tool">
        <div className="bubble mono small">
          <div className="tool-head">
            <span className="ev-tag ev-tool_call">tool</span>
            <strong>{msg.name}</strong>
            {msg.status === 'error' && <span className="tag tag-warn">ошибка</span>}
          </div>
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
        <div className="error-msg">{errorEvent.content}</div>
      )}
      {(() => {
        const calls = msg.tool_calls ?? []
        const results = toolResults ?? []
        const showCalls = showEvent('tool_call')
        const showResults = showEvent('tool_result')
        if (calls.length === 0 || (!showCalls && !showResults)) return null
        return (
        <details className="steps" open={msg.status === 'command'}>
            <summary>Вызовы инструментов ({calls.length})</summary>
            {calls.map((tc, i) => {
              const res = results.find((t) => t.tool_call_id !== '' && t.tool_call_id === tc.id) ?? results[i]
              return (
                <div key={tc.id || i} className="step mono small">
                  {showCalls && (
                    <EventContent ev={{ type: 'tool_call', content: '', data: { name: tc.name, args: tc.arguments } }} />
                  )}
                  {res && showResults && (
                    <div className="tool-out">
                      {res.status === 'error' && <span className="tag tag-warn">ошибка</span>}
                      <pre>{res.content.length > 2000 ? res.content.slice(0, 2000) + '…' : res.content}</pre>
                    </div>
                  )}
                </div>
              )
            })}
          </details>
        )
      })()}
      {msg.status === 'stopped' && <div className="muted small">остановлено</div>}
    </div>
  )
}
