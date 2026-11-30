import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api, errorLines } from '../../api/client'
import { useTransitions } from '../../api/queries'
import type { Transition } from '../../api/types'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Icon } from '../../components/Icon'
import { StatusIcon } from '../../components/JiraIcons'

export function MoveTo({ issueKey, status, category }: { issueKey: string; status: string; category: string }) {
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [target, setTarget] = useState<Transition | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const transitions = useTransitions(issueKey, open)
  const targets = transitions.data?.filter((t) => t.to.name !== status)

  const move = async () => {
    if (!target) return
    setBusy(true)
    setError(null)
    try {
      await api(`/api/cards/${encodeURIComponent(issueKey)}/transitions`, {
        method: 'POST',
        body: JSON.stringify({ id: target.id }),
      })
      qc.invalidateQueries({ queryKey: ['card', issueKey] })
      qc.invalidateQueries({ queryKey: ['board'] })
      setTarget(null)
    } catch (e) {
      setError(errorLines(e).join(' · '))
    } finally {
      setBusy(false)
    }
  }

  return (
    <span
      className="picker"
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false)
      }}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && open) {
          e.stopPropagation()
          setOpen(false)
        }
      }}
    >
      <button
        className="select"
        aria-haspopup="listbox"
        aria-expanded={open}
        title="Move to…"
        onClick={() => setOpen(!open)}
      >
        <StatusIcon category={category} size={14} />
        {status}
        <Icon name="chev" size={14} className="chev" />
      </button>
      {open && (
        <div className="menu" role="listbox" aria-label="Move to">
          <div className="menu-label">Move to…</div>
          {transitions.isPending && <div className="menu-empty">Loading…</div>}
          {transitions.error && <div className="menu-empty err">{transitions.error.message}</div>}
          {targets?.length === 0 && <div className="menu-empty">No transitions available</div>}
          {targets?.map((t) => (
            <button
              key={t.id}
              type="button"
              role="option"
              aria-selected={false}
              className="menu-item"
              title={t.name !== t.to.name ? t.name : undefined}
              onClick={() => {
                setOpen(false)
                setError(null)
                setTarget(t)
              }}
            >
              <StatusIcon category={t.to.category} size={14} />
              <span>{t.to.name}</span>
            </button>
          ))}
        </div>
      )}
      {target && (
        <ConfirmDialog
          title="Move ticket?"
          confirmLabel="Move ticket"
          busy={busy}
          error={error}
          onConfirm={move}
          onCancel={() => setTarget(null)}
        >
          Move <b>{issueKey}</b> from <b>{status}</b> to <b>{target.to.name}</b>?
        </ConfirmDialog>
      )}
    </span>
  )
}
