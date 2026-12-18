import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import type { Workspace } from '../../api/types'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Icon } from '../../components/Icon'
import { RollingNumber } from '../../components/RollingNumber'
import { workspaceHref } from '../../lib/route'

/** `waiting` colours the live dot amber: one of its sessions waits for you. */
export function WorkspaceRow({ ws, color, live, waiting, on }: { ws: Workspace; color: string; live: number; waiting: boolean; on: boolean }) {
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [dialog, setDialog] = useState<'template' | 'remove' | null>(null)
  const [template, setTemplate] = useState(ws.branchTemplate)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const close = () => {
    setDialog(null)
    setError(null)
  }
  const run = async (req: () => Promise<unknown>) => {
    setBusy(true)
    setError(null)
    try {
      await req()
      await qc.invalidateQueries({ queryKey: ['config'] })
      close()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }
  const path = `/api/workspaces/${encodeURIComponent(ws.id)}`
  const [openError, setOpenError] = useState<string | null>(null)
  const openIn = async (app: 'vscode' | 'terminal') => {
    setOpen(false)
    setOpenError(null)
    try {
      await api(`${path}/open`, { method: 'POST', body: JSON.stringify({ app }) })
    } catch (e) {
      setOpenError(e instanceof Error ? e.message : String(e))
    }
  }

  return (
    <>
      <div
        className={on ? 'ws on' : 'ws'}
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
        <a className="ws-link" href={workspaceHref(ws.id)} title={`${ws.path}: show its sessions`}>
          <i style={{ background: color }} />
          <span className="name">{ws.id}</span>
          <span className="count" title="Live sessions">
            {live > 0 && <i className={waiting ? 'live-dot waiting beat' : 'live-dot beat'} />}
            <RollingNumber value={live} />
          </span>
        </a>
        <button
          className="icon-btn more"
          aria-label={`Workspace ${ws.id} actions`}
          aria-haspopup="menu"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
        >
          <Icon name="more" size={14} />
        </button>
        {open && (
          <div className="menu" role="menu">
            <button type="button" role="menuitem" className="menu-item" onClick={() => void openIn('vscode')}>
              Open in VS Code
            </button>
            <button type="button" role="menuitem" className="menu-item" onClick={() => void openIn('terminal')}>
              Open in Terminal
            </button>
            <button
              type="button"
              role="menuitem"
              className="menu-item"
              onClick={() => {
                setOpen(false)
                setTemplate(ws.branchTemplate)
                setDialog('template')
              }}
            >
              Edit branch template
            </button>
            <button
              type="button"
              role="menuitem"
              className="menu-item"
              onClick={() => {
                setOpen(false)
                setDialog('remove')
              }}
            >
              Remove
            </button>
          </div>
        )}
      </div>
      {openError && (
        <span className="err ws-err" role="alert" title="Click to dismiss" onClick={() => setOpenError(null)}>
          {openError}
        </span>
      )}
        {dialog === 'remove' && (
          <ConfirmDialog
            title="Remove workspace"
            confirmLabel="Remove"
            busy={busy}
            error={error}
            onCancel={close}
            onConfirm={() => void run(() => api(path, { method: 'DELETE' }))}
          >
            Remove workspace {ws.id} from claude-deck? Files on disk are not touched.
          </ConfirmDialog>
        )}
        {dialog === 'template' && (
          <div
            className="backdrop"
            onMouseDown={(e) => e.target === e.currentTarget && close()}
            onKeyDown={(e) => {
              if (e.key === 'Escape') {
                e.stopPropagation()
                close()
              }
            }}
          >
            <form
              className="dialog"
              role="dialog"
              aria-modal="true"
              aria-label="Edit branch template"
              onSubmit={(e) => {
                e.preventDefault()
                void run(() =>
                  api(path, { method: 'PATCH', body: JSON.stringify({ branchTemplate: template.trim() }) }),
                )
              }}
            >
              <h3>Edit branch template</h3>
              <div className="field">
                <label htmlFor={`bt-${ws.id}`}>
                  {ws.id}
                  <span className="hint">Must contain &lt;KEY&gt;; &lt;slug&gt; is the summary</span>
                </label>
                <input
                  id={`bt-${ws.id}`}
                  className="input mono"
                  value={template}
                  autoFocus
                  onChange={(e) => setTemplate(e.target.value)}
                />
              </div>
              {error && (
                <p className="err" role="alert">
                  {error}
                </p>
              )}
              <div className="actions">
                <button type="button" className="btn" onClick={close}>
                  Cancel
                </button>
                <button type="submit" className="btn primary" disabled={busy}>
                  {busy ? 'Saving…' : 'Save'}
                </button>
              </div>
            </form>
          </div>
        )}
    </>
  )
}
