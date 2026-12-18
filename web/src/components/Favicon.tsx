import { useEffect } from 'react'
import { useSessions } from '../api/queries'

const icon = (dot: string | null) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="100 100 824 824">` +
  `<rect x="100" y="100" width="824" height="824" rx="185" fill="#18181B"/>` +
  `<rect x="227" y="300" width="150" height="420" rx="36" fill="#fff"/>` +
  `<rect x="437" y="300" width="150" height="300" rx="36" fill="#fff"/>` +
  `<rect x="647" y="300" width="150" height="200" rx="36" fill="#fff"/>` +
  (dot ? `<circle cx="760" cy="760" r="150" fill="${dot}" stroke="#18181B" stroke-width="40"/>` : '') +
  `</svg>`

/** Keeps the tab icon's corner dot on the deck's state: amber when a session waits, blue while one runs. */
export function Favicon() {
  const sessions = useSessions().data ?? []
  const dot = sessions.some((s) => s.status === 'waiting')
    ? '#F59E0B'
    : sessions.some((s) => s.status === 'running' || s.status === 'starting')
      ? '#3B82F6'
      : null
  useEffect(() => {
    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    if (link) link.href = `data:image/svg+xml,${encodeURIComponent(icon(dot))}`
  }, [dot])
  return null
}
