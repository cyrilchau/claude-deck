import { useEffect, useMemo, useRef, useState } from 'react'
import { LayoutGroup } from 'motion/react'
import { useSessions } from '../../api/queries'
import type { Board, SessionRow, Sprint } from '../../api/types'
import { Icon } from '../../components/Icon'
import { NewTicketDialog } from '../adhoc/NewTicketDialog'
import { Column } from './Column'
import type { SprintFilter as Filter } from './filter'
import { NeedsYou, type Waiting } from './NeedsYou'
import { SprintFilter } from './SprintFilter'
import { showToast } from '../../lib/toast'
import { RollingNumber } from '../../components/RollingNumber'

export function Toolbar({ count, sprint, query, onQuery, onRefresh, refreshing }: {
  count: number | null
  sprint: { sprints: Sprint[]; value: Filter; onChange: (f: Filter) => void } | null
  query: string
  onQuery: (q: string) => void
  onRefresh: (() => void) | null
  refreshing: boolean
}) {
  const [creating, setCreating] = useState(false)
  const search = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return
      const t = e.target as HTMLElement | null
      if (t && (t.closest('input, textarea, select, [contenteditable="true"], .xterm') || t.isContentEditable)) return
      e.preventDefault()
      search.current?.focus()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  return (
    <div className="bar">
      <h1>
        My tickets{count !== null && <span><RollingNumber value={count} /></span>}
      </h1>
      {sprint && <SprintFilter {...sprint} />}
      <label className="search">
        <Icon name="search" />
        <input
          ref={search}
          type="search"
          placeholder="Search tickets"
          aria-label="Search tickets"
          value={query}
          onChange={(e) => onQuery(e.target.value)}
        />
        <kbd title="Press / to search">/</kbd>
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
            showToast(`Created ${key}`)
          }}
        />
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
  // Cards mounted while the board is fresh rise in; later ones (moved or new) only fade in.
  const [fresh, setFresh] = useState(true)
  useEffect(() => {
    const t = setTimeout(() => setFresh(false), 1200)
    return () => clearTimeout(t)
  }, [])
  // Left to right, top to bottom, ~45ms apart, capped so a long column does not trail.
  const cascade = (col: number) => (fresh ? (i: number) => Math.min(col * 2 + i, 14) * 0.045 : null)
  return (
    <>
      <NeedsYou issues={waiting} />
      <LayoutGroup>
        <div className="board">
          {board.columns.map((c, i) => (
            <Column key={c.name} column={c} index={i} selected={selected} cascade={cascade(i)} />
          ))}
        </div>
      </LayoutGroup>
    </>
  )
}

