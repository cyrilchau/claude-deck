import { useState, type ReactNode } from 'react'
import * as m from 'motion/react-m'
import type { SessionStatus } from '../api/types'

const pill: Record<SessionStatus, { cls: StateCls; label: string }> = {
  starting: { cls: 'running', label: 'Starting' },
  running: { cls: 'running', label: 'Running' },
  waiting: { cls: 'waiting', label: 'Waiting' },
  done: { cls: 'done', label: 'Ended' },
}

export type StateCls = 'running' | 'waiting' | 'done'

/** The dot, or for an ended session a tick that draws itself. */
export function StateMark({ cls }: { cls: StateCls }) {
  if (cls !== 'done') return <i />
  return (
    <svg className="tick" viewBox="0 0 12 12" aria-hidden="true">
      <path d="M2.5 6.5l2.2 2.2L9.5 3.8" />
    </svg>
  )
}

/** A state pill that pops once when its state changes, never on first render. */
export function StateBadge({ cls, title, children }: { cls: StateCls; title?: string; children: ReactNode }) {
  const [firstCls] = useState(cls)
  return (
    <m.span
      key={cls}
      className={`state ${cls}`}
      title={title}
      initial={cls === firstCls ? false : { scale: 0.8 }}
      animate={{ scale: 1 }}
      transition={{ type: 'spring', stiffness: 520, damping: 16 }}
    >
      <StateMark cls={cls} />
      {children}
    </m.span>
  )
}

export function StatePill({ status, title, children }: { status: SessionStatus; title?: string; children?: ReactNode }) {
  const p = pill[status]
  return (
    <StateBadge cls={p.cls} title={title}>
      {children ?? p.label}
    </StateBadge>
  )
}
