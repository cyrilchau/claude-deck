import type { Board, BoardIssue } from '../../api/types'

/** 'current' | 'backlog' | 'all' | `sprint:<id>` */
export type SprintFilter = string

const storageKey = 'deck.sprintFilter'

export function loadSprintFilter(): SprintFilter | null {
  try {
    return localStorage.getItem(storageKey)
  } catch {
    return null
  }
}

export function saveSprintFilter(f: SprintFilter) {
  try {
    localStorage.setItem(storageKey, f)
  } catch {
    // storage unavailable: the choice lasts for this page only
  }
}

/** Falls back when the saved choice no longer applies to this board. */
export function effectiveFilter(board: Board, saved: SprintFilter | null): SprintFilter {
  const hasActive = board.sprints.some((s) => s.state === 'active')
  const f = saved ?? 'current'
  if (f === 'current') return hasActive ? 'current' : 'all'
  if (f.startsWith('sprint:') && !board.sprints.some((s) => `sprint:${s.id}` === f)) return hasActive ? 'current' : 'all'
  return f
}

function inSprint(is: BoardIssue, f: SprintFilter): boolean {
  if (f === 'all') return true
  if (f === 'current') return is.sprint?.state === 'active'
  if (f === 'backlog') return is.sprint === null
  return `sprint:${is.sprint?.id}` === f
}

export function filterBoard(board: Board, query: string, sprint: SprintFilter = 'all'): Board {
  const q = query.trim().toLowerCase()
  if (!q && sprint === 'all') return board
  const columns = board.columns.map((c) => ({
    ...c,
    issues: c.issues.filter(
      (is) => inSprint(is, sprint) && (!q || is.key.toLowerCase().includes(q) || is.summary.toLowerCase().includes(q)),
    ),
  }))
  return { ...board, columns: sprint === 'all' ? columns : columns.filter((c) => c.issues.length > 0) }
}
