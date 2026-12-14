import { useSyncExternalStore } from 'react'

const keyRE = /^[A-Z][A-Z0-9_]+-[0-9]+$/
const workspaceRE = /^[a-z0-9]+(-[a-z0-9]+)*$/

function subscribe(cb: () => void) {
  window.addEventListener('hashchange', cb)
  return () => window.removeEventListener('hashchange', cb)
}

const useHash = () => useSyncExternalStore(subscribe, () => window.location.hash)

export type View = 'board' | 'sessions' | 'review' | 'plan' | 'report' | 'patterns'

export function useView(): View {
  const hash = useHash()
  if (/^#\/(sessions|workspaces)(\/|$)/.test(hash)) return 'sessions'
  if (/^#\/plan\//.test(hash)) return 'plan'
  if (/^#\/debug\/[^/]+\/report$/.test(hash)) return 'report'
  if (/^#\/patterns(\/|$)/.test(hash)) return 'patterns'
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

/** Selects a session, staying in the workspace view when one is given; `replace` rewrites the current history entry. */
export function selectSession(key: string, workspace?: string | null, replace = false) {
  const hash = workspace ? workspaceHref(workspace, key) : sessionHref(key)
  if (replace) window.location.replace(hash)
  else window.location.hash = hash.slice(1)
}

export const workspaceHref = (id: string, key?: string) => `#/workspaces/${id}${key ? `/${key}` : ''}`

/** Returns the workspace id and selected card key from `#/workspaces/<id>[/<KEY>]`, or null. */
export function useWorkspaceRoute(): { id: string; key: string | null } | null {
  const m = /^#\/workspaces\/([^/]+)(?:\/([^/]+))?$/.exec(useHash())
  const id = m?.[1] ? decodeURIComponent(m[1]) : ''
  if (!workspaceRE.test(id)) return null
  const key = m?.[2] ? decodeURIComponent(m[2]) : ''
  return { id, key: keyRE.test(key) ? key : null }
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

export const reportHref = (key: string) => `#/debug/${key}/report`

/** Returns the card key from `#/debug/<KEY>/report`, or null. */
export function useReportRoute(): string | null {
  const m = /^#\/debug\/([^/]+)\/report$/.exec(useHash())
  const key = m?.[1] ? decodeURIComponent(m[1]) : ''
  return keyRE.test(key) ? key : null
}

const slugRE = /^[a-z0-9][a-z0-9-]{0,80}$/

export const patternsHref = (cluster?: string, slug?: string) => (cluster && slug ? `#/patterns/${cluster}/${slug}` : '#/patterns')

/** Returns the pattern selected at `#/patterns/<cluster>/<slug>`, or null. */
export function usePatternRoute(): { cluster: string; slug: string } | null {
  const m = /^#\/patterns\/([^/]+)\/([^/]+)$/.exec(useHash())
  const cluster = m?.[1] ? decodeURIComponent(m[1]) : ''
  const slug = m?.[2] ? decodeURIComponent(m[2]) : ''
  return cluster && slugRE.test(slug) ? { cluster, slug } : null
}
