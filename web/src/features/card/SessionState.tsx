import type { Session, SessionRow } from '../../api/types'
import { relAge } from '../../lib/time'

const cls = { starting: 'running', running: 'running', waiting: 'waiting', done: 'done' } as const

/** "Running 9m", "Waiting · <detail>", "Ended 2h ago", or "None". */
export function SessionState({ session, rows }: { session: Session | null; rows: SessionRow[] }) {
  if (!session) return <span className="muted">None</span>
  let label: string
  switch (session.status) {
    case 'waiting':
      label = session.detail ? `Waiting · ${session.detail}` : 'Waiting'
      break
    case 'done': {
      const row = rows.find((r) => r.id === session.id)
      const age = relAge(row?.endedAt || row?.lastEventAt || session.startedAt)
      label = age ? `Ended ${age} ago` : 'Ended'
      break
    }
    default:
      label = `${session.status === 'starting' ? 'Starting' : 'Running'} ${relAge(session.startedAt)}`.trim()
  }
  return (
    <span className={`state ${cls[session.status]}`} title={session.detail || undefined}>
      <i />
      <span className="state-label">{label}</span>
    </span>
  )
}
