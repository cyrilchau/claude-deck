import type { Board } from '../../api/types'

export function filterBoard(board: Board, query: string): Board {
  const q = query.trim().toLowerCase()
  if (!q) return board
  return {
    ...board,
    columns: board.columns.map((c) => ({
      ...c,
      issues: c.issues.filter((is) => is.key.toLowerCase().includes(q) || is.summary.toLowerCase().includes(q)),
    })),
  }
}
