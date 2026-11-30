import { useState } from 'react'
import { api, errorLines } from '../api/client'
import { DECK_STOPPED } from '../lib/stopped'
import { ConfirmDialog } from './ConfirmDialog'
import { Icon } from './Icon'

export function StopDeck() {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const stop = async () => {
    setBusy(true)
    setError(null)
    try {
      await api('/api/shutdown', { method: 'POST' })
      window.dispatchEvent(new Event(DECK_STOPPED))
    } catch (e) {
      setError(errorLines(e).join(' · '))
      setBusy(false)
    }
  }

  return (
    <>
      <button className="icon-btn" title="Stop deck" aria-label="Stop deck" onClick={() => setOpen(true)}>
        <Icon name="stop" />
      </button>
      {open && (
        <ConfirmDialog
          title="Stop claude-deck?"
          confirmLabel="Stop deck"
          busy={busy}
          error={error}
          onConfirm={stop}
          onCancel={() => {
            setOpen(false)
            setError(null)
          }}
        >
          Running Claude sessions keep going in tmux; reopen the app to see them again.
        </ConfirmDialog>
      )}
    </>
  )
}
