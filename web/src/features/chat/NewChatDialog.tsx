import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import { useConfig } from '../../api/queries'
import type { ChatCreated } from '../../api/types'
import { efforts } from '../../lib/effort'
import { models } from '../../lib/model'
import { bypassMode, bypassWarning, permissionModes } from '../../lib/permissionMode'
import { selectSession } from '../../lib/route'
import { accountOption } from '../../lib/workspace'
import { NoHooksNote } from '../../components/NoHooksNote'

/** `workspace` is the workspace being viewed: preselected, and a chat started in it stays in that view. */
export function NewChatDialog({ workspace: viewed, onClose }: { workspace?: string | null; onClose: () => void }) {
  const qc = useQueryClient()
  const cfg = useConfig().data
  const workspaces = cfg?.workspaces ?? []
  const accounts = cfg?.accounts ?? []
  const [chosenWs, setWorkspace] = useState('')
  const [chosenAcct, setAccount] = useState('')
  const [name, setName] = useState('')
  const [message, setMessage] = useState('')
  const [mode, setMode] = useState('')
  const [model, setModel] = useState('')
  const [effort, setEffort] = useState('')
  const [showRequired, setShowRequired] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const preset = viewed && workspaces.some((w) => w.id === viewed) ? viewed : ''
  const workspace = chosenWs || preset || (workspaces.length === 1 ? (workspaces[0]?.id ?? '') : '')
  const account = chosenAcct || cfg?.defaultAccount || accounts[0]?.id || ''

  const start = async () => {
    setShowRequired(true)
    if (!workspace) return
    setBusy(true)
    setError(null)
    try {
      const res = await api<ChatCreated>('/api/chats', {
        method: 'POST',
        body: JSON.stringify({ workspaceId: workspace, accountId: account, name: name.trim(), message, permissionMode: mode, model, effort }),
      })
      qc.invalidateQueries({ queryKey: ['sessions'] })
      selectSession(res.card.key, preset && workspace === preset ? preset : null)
      onClose()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      className="backdrop"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.stopPropagation()
          onClose()
        }
      }}
    >
      <form
        className="dialog form-dialog"
        role="dialog"
        aria-modal="true"
        aria-label="New chat"
        onSubmit={(e) => {
          e.preventDefault()
          void start()
        }}
      >
        <h3>New chat</h3>
        <div className="two">
          <div className="field">
            <label htmlFor="nc-ws">Workspace</label>
            <select
              id="nc-ws"
              className="input"
              value={workspace}
              autoFocus
              aria-invalid={showRequired && !workspace}
              onChange={(e) => setWorkspace(e.target.value)}
            >
              {!workspace && <option value="">Pick a workspace</option>}
              {workspaces.map((w) => (
                <option key={w.id} value={w.id}>{w.id}</option>
              ))}
            </select>
            {showRequired && !workspace && <span className="err">Required</span>}
          </div>
          <div className="field">
            <label htmlFor="nc-acct">Account</label>
            <select id="nc-acct" className="input" value={account} onChange={(e) => setAccount(e.target.value)}>
              {accounts.map((a) => (
                <option key={a.id} value={a.id} title={a.email}>{accountOption(a)}</option>
              ))}
            </select>
            {accounts.find((a) => a.id === account)?.hooks === false && <NoHooksNote />}
          </div>
        </div>
        <div className="field">
          <label htmlFor="nc-name">
            Name<span className="hint">optional</span>
          </label>
          <input
            id="nc-name"
            className="input"
            value={name}
            maxLength={255}
            placeholder="Empty: named from the conversation"
            onChange={(e) => setName(e.target.value)}
          />
        </div>
        <div className="three">
          <div className="field">
            <label htmlFor="nc-mode">Mode</label>
            <select id="nc-mode" className="input" value={mode} onChange={(e) => setMode(e.target.value)}>
              {permissionModes.map((m) => (
                <option key={m.value} value={m.value}>{m.label}</option>
              ))}
            </select>
            {mode === bypassMode && <span className="err">{bypassWarning}</span>}
          </div>
          <div className="field">
            <label htmlFor="nc-model">Model</label>
            <select id="nc-model" className="input" value={model} onChange={(e) => setModel(e.target.value)}>
              {models.map((m) => (
                <option key={m.value} value={m.value}>{m.label}</option>
              ))}
            </select>
          </div>
          <div className="field">
            <label htmlFor="nc-effort">Effort</label>
            <select id="nc-effort" className="input" value={effort} onChange={(e) => setEffort(e.target.value)}>
              {efforts.map((m) => (
                <option key={m.value} value={m.value}>{m.label}</option>
              ))}
            </select>
          </div>
        </div>
        <div className="field">
          <label htmlFor="nc-msg">
            First message<span className="hint">Leave empty to start at the prompt</span>
          </label>
          <textarea id="nc-msg" className="textarea" rows={5} value={message} onChange={(e) => setMessage(e.target.value)} />
        </div>
        {error && (
          <p className="err" role="alert">
            {error}
          </p>
        )}
        <div className="actions">
          <button type="button" className="btn" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="btn primary" disabled={busy}>
            {busy ? 'Starting…' : 'Start chat'}
          </button>
        </div>
      </form>
    </div>
  )
}
