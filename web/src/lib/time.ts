// Jira sends offsets as +0700; Date.parse needs +07:00.
export function parseJiraTime(s: string): number {
  return Date.parse(s.replace(/([+-]\d{2})(\d{2})$/, '$1:$2'))
}

export function relAge(s: string, now = Date.now()): string {
  const t = parseJiraTime(s)
  if (Number.isNaN(t)) return ''
  const min = Math.max(0, Math.floor((now - t) / 60000))
  if (min < 60) return `${Math.max(1, min)}m`
  const h = Math.floor(min / 60)
  if (h < 24) return `${h}h`
  return `${Math.floor(h / 24)}d`
}
