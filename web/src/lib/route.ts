import { useSyncExternalStore } from 'react'

const keyRE = /^[A-Z][A-Z0-9_]+-[0-9]+$/

function subscribe(cb: () => void) {
  window.addEventListener('hashchange', cb)
  return () => window.removeEventListener('hashchange', cb)
}

const useHash = () => useSyncExternalStore(subscribe, () => window.location.hash)

export type View = 'board' | 'sessions' | 'review' | 'plan'

export function useView(): View {
  const hash = useHash()
  if (/^#\/sessions(\/|$)/.test(hash)) return 'sessions'
  if (/^#\/plan\//.test(hash)) return 'plan'
  return /^#\/review\//.test(hash) ? 'review' : 'board'
}

export const sessionsHref = '#/sessions'

export const sessionHref = (key: string) => `#/sessions/${key}`

/** Returns the card key from `#/sessions/<KEY>`, or null. */
export function useSessionRoute(): string | null {
  const m = /^#\/sessions\/([^/]+)$/.exec(useHash())
  const key = m?.[1] ? decodeURIComponent(m[1]) : ''
  return keyRE.test(key) ? key : null
}

export function selectSession(key: string) {
  window.location.hash = sessionHref(key).slice(1)
}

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

export const reviewHref = (key: string) => `#/review/${key}`

/** Returns the card key from `#/review/<KEY>`, or null. */
export function useReviewRoute(): string | null {
  const m = /^#\/review\/([^/]+)$/.exec(useHash())
  const key = m?.[1] ? decodeURIComponent(m[1]) : ''
  return keyRE.test(key) ? key : null
}

export const planHref = (key: string) => `#/plan/${key}`

/** Returns the card key from `#/plan/<KEY>`, or null. */
export function usePlanRoute(): string | null {
  const m = /^#\/plan\/([^/]+)$/.exec(useHash())
  const key = m?.[1] ? decodeURIComponent(m[1]) : ''
  return keyRE.test(key) ? key : null
}
