import { useEffect, useMemo, useState } from 'react'
import { useSessions } from '../../api/queries'
import type { Board, SessionRow, Sprint } from '../../api/types'
import { Icon } from '../../components/Icon'
import { NewTicketDialog } from '../adhoc/NewTicketDialog'
import { Column } from './Column'
import type { SprintFilter as Filter } from './filter'
import { NeedsYou, type Waiting } from './NeedsYou'
import { SprintFilter } from './SprintFilter'

export function Toolbar({ count, sprint, query, onQuery, onRefresh, refreshing }: {
  count: number | null
  sprint: { sprints: Sprint[]; value: Filter; onChange: (f: Filter) => void } | null
  query: string
  onQuery: (q: string) => void
  onRefresh: (() => void) | null
  refreshing: boolean
}) {
  const [creating, setCreating] = useState(false)
  const [created, setCreated] = useState<string | null>(null)
  useEffect(() => {
    if (!created) return
    const t = setTimeout(() => setCreated(null), 4000)
    return () => clearTimeout(t)
  }, [created])
  return (
    <div className="bar">
      <h1>
        My tickets{count !== null && <span>{count}</span>}
      </h1>
      {sprint && <SprintFilter {...sprint} />}
      <label className="search">
        <Icon name="search" />
        <input
          type="search"
          placeholder="Search tickets"
          aria-label="Search tickets"
          value={query}
          onChange={(e) => onQuery(e.target.value)}
        />
      </label>
      <button
        className="icon-btn"
        aria-label="Refresh from Jira"
        title="Refresh from Jira"
        onClick={onRefresh ?? undefined}
        disabled={!onRefresh || refreshing}
      >
        <Icon name="refresh" />
      </button>
      <button className="btn primary" onClick={() => setCreating(true)}>
        <Icon name="plus" />
        New ticket
      </button>
      {creating && (
        <NewTicketDialog
          onClose={() => setCreating(false)}
          onCreated={(key) => {
            setCreating(false)
            setCreated(key)
          }}
        />
      )}
      {created && (
        <div className="toast" role="status">
          <Icon name="done" size={14} color="var(--done)" />
          Created <b>{created}</b>
        </div>
      )}
    </div>
  )
}

const activity = (s: SessionRow) => Date.parse(s.lastEventAt || s.startedAt) || 0

/** Chats whose most recently active session waits for input. */
function waitingChats(list: SessionRow[]): Waiting[] {
  const latest = new Map<string, SessionRow>()
  for (const s of list) {
    if (s.kind !== 'chat') continue
    const cur = latest.get(s.cardKey)
    if (!cur || activity(s) > activity(cur)) latest.set(s.cardKey, s)
  }
  return [...latest.values()]
    .filter((s) => s.status === 'waiting')
    .map((s) => ({ key: s.cardKey, summary: s.summary || s.cardKey, session: s, chat: true }))
}

/** `needs` feeds the Needs you panel, which ignores the sprint filter. */
export function BoardColumns({ board, needs, selected }: { board: Board; needs: Board; selected: string | null }) {
  const sessions = useSessions().data
  const waiting = useMemo(() => {
    const tickets: Waiting[] = needs.columns
      .flatMap((c) => c.issues)
      .flatMap((is) => (is.session?.status === 'waiting' ? [{ key: is.key, summary: is.summary, session: is.session, chat: false }] : []))
    return [...tickets, ...waitingChats(sessions ?? [])]
  }, [needs, sessions])
  return (
    <>
      <NeedsYou issues={waiting} />
      <div className="board">
        {board.columns.map((c) => (
          <Column key={c.name} column={c} selected={selected} />
        ))}
      </div>
    </>
  )
}

