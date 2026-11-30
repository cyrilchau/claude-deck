import { useCallback, useState } from 'react'

export interface LineComment {
  id: string
  repo: string
  path: string
  line: number
  /** `old` anchors a removed line by its old line number. */
  side: 'old' | 'new'
  text: string
}

function read<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key)
    return raw === null ? fallback : (JSON.parse(raw) as T)
  } catch {
    return fallback
  }
}

/** useState mirrored to localStorage; storage errors only lose persistence. */
export function useStored<T>(key: string, fallback: T): [T, (next: T) => void] {
  const [value, setValue] = useState<T>(() => read(key, fallback))
  const set = useCallback(
    (next: T) => {
      setValue(next)
      try {
        localStorage.setItem(key, JSON.stringify(next))
      } catch {
        // private mode or quota: keep the in-memory value
      }
    },
    [key],
  )
  return [value, set]
}

export const storeKey = (cardKey: string, what: 'comments' | 'general' | 'viewed') => `deck.review.${cardKey}.${what}`

export const fileKey = (repo: string, path: string) => `${repo}:${path}`

export function commentLabel(c: LineComment): string {
  return `${c.repo}/${c.path}:${c.line}${c.side === 'old' ? ' (old)' : ''}`
}

export function buildMessage(cardKey: string, comments: LineComment[], general: string): string {
  const lines = [`Review comments for ${cardKey}:`]
  for (const c of comments) lines.push(`- ${commentLabel(c)} — ${c.text.trim()}`)
  if (general.trim()) lines.push(general.trim())
  lines.push('Please address these.')
  return lines.join('\n')
}
