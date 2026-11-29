import type { SessionStatus } from '../api/types'

const pill: Record<SessionStatus, { cls: string; label: string }> = {
  starting: { cls: 'running', label: 'Starting' },
  running: { cls: 'running', label: 'Running' },
  waiting: { cls: 'waiting', label: 'Waiting' },
  done: { cls: 'done', label: 'Ended' },
}

export function StatePill({ status }: { status: SessionStatus }) {
  const p = pill[status]
  return (
    <span className={`state ${p.cls}`}>
      <i />
      {p.label}
    </span>
  )
}
