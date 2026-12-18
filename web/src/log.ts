/** Отправляет событие в лог сервера (fire-and-forget). */
export function log(area: string, msg: string, data?: unknown) {
  try {
    fetch('/api/client-log', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ area, msg, data }),
      keepalive: true,
    }).catch(() => {})
  } catch {
    /* ignore */
  }
}
