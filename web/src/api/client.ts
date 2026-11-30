export class ApiError extends Error {
  status: number
  data: unknown
  constructor(status: number, message: string, data: unknown = null) {
    super(message)
    this.status = status
    this.data = data
  }
}

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  headers.set('X-Deck', 'ui')
  if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  const res = await fetch(path, { ...init, headers })
  const text = await res.text()
  const data: unknown = text ? JSON.parse(text) : null
  if (!res.ok) {
    const msg =
      data && typeof data === 'object' && 'error' in data ? String(data.error) : res.statusText
    throw new ApiError(res.status, msg, data)
  }
  return data as T
}

/** Splits a Jira validation error (`errorMessages` + per-field `errors`) into lines for display. */
export function errorLines(e: unknown): string[] {
  if (e instanceof ApiError && e.data && typeof e.data === 'object') {
    const d = e.data as { errorMessages?: unknown; errors?: unknown }
    const lines = Array.isArray(d.errorMessages) ? d.errorMessages.map(String) : []
    if (d.errors && typeof d.errors === 'object') {
      for (const [k, v] of Object.entries(d.errors)) lines.push(`${k}: ${String(v)}`)
    }
    if (lines.length) return lines
  }
  return [e instanceof Error ? e.message : String(e)]
}
