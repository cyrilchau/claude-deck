import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import { ConfirmDialog } from '../../components/ConfirmDialog'

/** Confirms and deletes a ticket card's sessions from the deck; Claude's transcripts stay. */
export function DeleteSessionsDialog({ cardKey, live, onClose }: { cardKey: string; live: boolean; onClose: () => void }) {
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const remove = async () => {
    setBusy(true)
    setError(null)
    try {
      await api(`/api/cards/${encodeURIComponent(cardKey)}/sessions`, { method: 'DELETE' })
      await Promise.all([
        qc.invalidateQueries({ queryKey: ['sessions'] }),
        qc.invalidateQueries({ queryKey: ['board'] }),
        qc.invalidateQueries({ queryKey: ['card', cardKey] }),
      ])
      onClose()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <ConfirmDialog
      title={`Delete ${cardKey}'s sessions?`}
      confirmLabel="Delete sessions"
      busy={busy}
      error={error}
      onConfirm={() => void remove()}
      onCancel={onClose}
    >
      {live && 'The running session is stopped first. '}
      Every session of {cardKey} leaves the deck. Claude&apos;s transcripts stay, so <span className="mono">claude --resume</span>{' '}
      still finds them.
    </ConfirmDialog>
  )
}
