import type { Auth } from '../api/types'
import { Icon } from './Icon'

function initials(name: string) {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  const first = parts[0]?.[0] ?? '?'
  const last = parts.length > 1 ? (parts[parts.length - 1]?.[0] ?? '') : ''
  return (first + last).toUpperCase()
}

export function Sidebar({ auth, ticketCount }: { auth: Auth | undefined; ticketCount: number | null }) {
  return (
    <aside className="side">
      <div className="brand">
        <span className="brand-mark">cd</span>claude-deck
      </div>
      <nav className="nav">
        <a href="#/" className="on">
          <Icon name="board" />
          My tickets
          {ticketCount !== null && <span className="count">{ticketCount}</span>}
        </a>
        <span className="item" aria-disabled="true">
          <Icon name="term" />
          Sessions<span className="count">Next step</span>
        </span>
      </nav>
      <div className="me">
        {auth?.ok ? (
          <>
            <span className="avatar">{initials(auth.displayName)}</span>
            <div title={auth.email}>
              {auth.displayName}
              <small>Jira connected</small>
            </div>
          </>
        ) : (
          <>
            <span className="avatar">?</span>
            <div>
              Jira not connected
              <small>{auth ? auth.reason : 'Checking…'}</small>
            </div>
          </>
        )}
      </div>
    </aside>
  )
}
