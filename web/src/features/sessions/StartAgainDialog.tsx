import { useState } from 'react'
import { api } from '../../api/client'
import type { SessionRow } from '../../api/types'
import { useApplySession } from '../../api/useApplySession'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { showToast } from '../../lib/toast'

/** Confirms, then starts a new session for the card from its saved settings (a chat replays its first message). */
export function StartAgainDialog({ cardKey, chat, onClose, onStarted }: {
  cardKey: string
  chat: boolean
  onClose: () => void
  onStarted?: () => void
}) {
  const apply = useApplySession(cardKey)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const start = async () => {
    setBusy(true)
    setError(null)
    try {
      const row = await api<SessionRow & { jiraError?: string }>(`/api/cards/${encodeURIComponent(cardKey)}/execute`, {
        method: 'POST',
        body: JSON.stringify({ restart: true }),
      })
      apply(row)
      if (row.jiraError) showToast(`Couldn't move ${cardKey} to Developing: ${row.jiraError}`, true)
      onStarted?.()
      onClose()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <ConfirmDialog
      title={`Start ${cardKey} again?`}
      confirmLabel="Start again"
      busy={busy}
      error={error}
      onConfirm={() => void start()}
      onCancel={onClose}
    >
      {chat
        ? "Starts a new conversation with the chat's first message in its workspace. "
        : "Starts a new session from the card's saved settings and prompt. A Todo ticket moves to Developing. "}
      The old conversation stays in Claude&apos;s history.
    </ConfirmDialog>
  )
}
