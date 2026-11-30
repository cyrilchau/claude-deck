import type { QueryClient } from '@tanstack/react-query'
import type { Board } from '../../api/types'

/** The board column holding key, from the cached board. */
export function boardColumnOf(qc: QueryClient, key: string): string | undefined {
  return qc.getQueryData<Board>(['board'])?.columns.find((c) => c.issues.some((is) => is.key === key))?.name
}

/** Moves a card to another column in the cached board ahead of Jira; a board refetch puts it back if Jira refused. */
export function moveOnBoard(qc: QueryClient, key: string, column: string, status: string) {
  qc.setQueryData<Board>(['board'], (old) => {
    const issue = old?.columns.flatMap((c) => c.issues).find((is) => is.key === key)
    if (!old || !issue) return old
    const moved = { ...issue, status, statusCategory: 'indeterminate' }
    return {
      ...old,
      columns: old.columns.map((c) => {
        const issues = c.issues.filter((is) => is.key !== key)
        return { ...c, issues: c.name === column ? [moved, ...issues] : issues }
      }),
    }
  })
}
