import { useMemo } from 'react'
import type { Board } from '../../api/types'
import { Icon } from '../../components/Icon'
import { Column } from './Column'
import { NeedsYou, type Waiting } from './NeedsYou'

export function Toolbar({ count, query, onQuery, onRefresh, refreshing }: {
  count: number | null
  query: string
  onQuery: (q: string) => void
  onRefresh: (() => void) | null
  refreshing: boolean
}) {
  return (
    <div className="bar">
      <h1>
        My tickets{count !== null && <span>{count}</span>}
      </h1>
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
      <button className="btn primary" disabled title="Coming in B4">
        <Icon name="plus" />
        New ticket
      </button>
    </div>
  )
}

export function BoardColumns({ board, selected }: { board: Board; selected: string | null }) {
  const waiting = useMemo(
    () => board.columns.flatMap((c) => c.issues).filter((is): is is Waiting => is.session?.status === 'waiting'),
    [board],
  )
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

