import { useQueryClient } from '@tanstack/react-query'
import type { CardDetail, Session, SessionRow } from './types'

/** Puts a session row returned by execute/resume/stop into the card cache and refreshes the rest. */
export function useApplySession(key: string) {
  const qc = useQueryClient()
  return (row: SessionRow) => {
    const badge: Session = {
      id: row.id, status: row.status, detail: row.detail, startedAt: row.startedAt,
      accountId: row.accountId, workspaceId: row.workspaceId, permissionMode: row.permissionMode,
      planPending: row.planPending, hasPlan: row.hasPlan,
    }
    qc.setQueryData<CardDetail>(['card', key], (old) => (old ? { ...old, session: badge } : old))
    qc.invalidateQueries({ queryKey: ['card', key] })
    qc.invalidateQueries({ queryKey: ['board'] })
    qc.invalidateQueries({ queryKey: ['sessions'] })
  }
}
