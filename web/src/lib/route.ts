import { useSyncExternalStore } from 'react'

const keyRE = /^[A-Z][A-Z0-9_]+-[0-9]+$/

function subscribe(cb: () => void) {
  window.addEventListener('hashchange', cb)
  return () => window.removeEventListener('hashchange', cb)
}

const useHash = () => useSyncExternalStore(subscribe, () => window.location.hash)

export type View = 'board' | 'sessions'

export function useView(): View {
  return /^#\/sessions(\/|$)/.test(useHash()) ? 'sessions' : 'board'
}

export const sessionsHref = '#/sessions'

/** Returns the Jira key from `#/card/<KEY>`, or null on the board. */
export function useCardRoute(): string | null {
  const hash = useHash()
  const m = /^#\/card\/([^/]+)$/.exec(hash)
  const key = m?.[1] ? decodeURIComponent(m[1]) : ''
  return keyRE.test(key) ? key : null
}

export const cardHref = (key: string) => `#/card/${key}`

export function closeCard() {
  window.location.hash = '/'
}
