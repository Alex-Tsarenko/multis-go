import { log } from './log'
import type {
  StreamEvent, ModelInfo, ParamSet, SessionTemplate, ProviderInfo, Session, Settings, TerminalEvent,
} from './types'

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const t0 = performance.now()
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    })
  } catch (e) {
    log('api', `${method} ${path} → network error`, { error: String(e) })
    throw e
  }
  const ms = Math.round(performance.now() - t0)
  if (!res.ok) {
    let msg = `${res.status}`
    try {
      const j = await res.json()
      msg = j.error || msg
    } catch { /* ignore */ }
    log('api', `${method} ${path} → ${res.status} (${ms}ms)`, { error: msg })
    throw new Error(msg)
  }
  log('api', `${method} ${path} → ${res.status} (${ms}ms)`)
  return res.json() as Promise<T>
}

export const api = {
  health: () => req<{ status: string }>('GET', '/api/health'),
  providers: () => req<ProviderInfo[]>('GET', '/api/providers'),
  sessionTemplates: () => req<SessionTemplate[]>('GET', '/api/session_templates'),
  createSessionTemplate: (t: Partial<SessionTemplate>) => req<SessionTemplate>('POST', '/api/session_templates', t),
  updateSessionTemplate: (id: string, t: Partial<SessionTemplate>) => req<SessionTemplate>('PUT', `/api/session_templates/${id}`, t),
  deleteSessionTemplate: (id: string) => req<{ status: string }>('DELETE', `/api/session_templates/${id}`),
  models: (provider: string) => req<ModelInfo[]>('GET', `/api/providers/${provider}/models`),
  modelParams: (provider: string, model: string) =>
    req<ParamSet>('GET', `/api/providers/${provider}/models/${encodeURIComponent(model)}/params`),
  getKey: (provider: string) =>
    req<{ provider: string; key_set: boolean; key_preview: string }>('GET', `/api/keys/${provider}`),
  setKey: (provider: string, key: string) =>
    req<{ status: string }>('PUT', `/api/keys/${provider}`, { key }),
  sessions: () => req<Session[]>('GET', '/api/sessions'),
  createSession: (templateId: string) => req<Session>('POST', '/api/sessions', { template_id: templateId }),
  session: (id: string) => req<Session>('GET', `/api/sessions/${id}`),
  sessionState: (id: string) =>
    req<{ status: string; pending: { tool_call: { name: string; arguments: string }; reason?: string } | null; usage: { prompt: number; completion: number } | null }>(
      'GET', `/api/sessions/${id}/state`),
  deleteSession: (id: string) => req<{ status: string }>('DELETE', `/api/sessions/${id}`),
  sendMessage: (id: string, content: string) =>
    req<{ status: string }>('POST', `/api/sessions/${id}/messages`, { content }),
  confirm: (id: string, approved: boolean) =>
    req<{ status: string }>('POST', `/api/sessions/${id}/confirm`, { approved }),
  stop: (id: string) => req<{ status: string }>('POST', `/api/sessions/${id}/stop`),
  settings: () => req<Settings>('GET', '/api/settings'),
  saveSettings: (s: Settings) => req<Settings>('PUT', '/api/settings', s),
  browseWorkspace: () => req<{ path: string }>('POST', '/api/workspace/browse'),
  terminalInput: (id: string, data: string) =>
    req<{ status: string }>('POST', `/api/sessions/${id}/terminal/input`, { data }),
  terminalConfirm: (id: string, approved: boolean) =>
    req<{ status: string }>('POST', `/api/sessions/${id}/terminal/confirm`, { approved }),
}

/** SSE-подписка на события запуска сессии. */
export function subscribeSession(sessionId: string, onEvent: (ev: StreamEvent) => void): () => void {
  const es = new EventSource(`/api/sessions/${sessionId}/events`)
  const types = ['status', 'text', 'tool_call', 'tool_result', 'confirmation', 'final', 'error', 'usage']
  const handlers = types.map((t) => {
    const h = (e: MessageEvent) => {
      try {
        onEvent(JSON.parse(e.data) as StreamEvent)
      } catch { /* ignore */ }
    }
    es.addEventListener(t, h)
    return [t, h] as const
  })
  return () => {
    for (const [t, h] of handlers) es.removeEventListener(t, h)
    es.close()
  }
}

/** SSE-подписка на вывод терминала сессии. */
export function subscribeTerminal(sessionId: string, onEvent: (ev: TerminalEvent) => void): () => void {
  const es = new EventSource(`/api/sessions/${sessionId}/terminal/events`)
  const h = (e: MessageEvent) => {
    try {
      onEvent(JSON.parse(e.data) as TerminalEvent)
    } catch { /* ignore */ }
  }
  es.addEventListener('terminal', h)
  return () => {
    es.removeEventListener('terminal', h)
    es.close()
  }
}
