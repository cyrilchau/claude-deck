import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import { useConfig } from '../../api/queries'
import type { ChatCreated, DebugEnv } from '../../api/types'
import { NoHooksNote } from '../../components/NoHooksNote'
import { efforts } from '../../lib/effort'
import { models } from '../../lib/model'
import { bypassMode, bypassWarning, permissionModes } from '../../lib/permissionMode'
import { selectSession } from '../../lib/route'
import { accountOption } from '../../lib/workspace'

const keyRE = /^[A-Z][A-Z0-9_]+-[0-9]+$/

export function NewDebugDialog({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient()
  const cfg = useConfig().data
  const services = cfg?.debug.services ?? []
  const accounts = cfg?.accounts ?? []
  const workspaces = cfg?.workspaces ?? []
  const [service, setService] = useState(services[0]?.id ?? '')
  const [env, setEnv] = useState<DebugEnv>('test')
  const [chosenWs, setWorkspace] = useState('')
  const [chosenAcct, setAccount] = useState('')
  const [description, setDescription] = useState('')
  const [ticket, setTicket] = useState('')
  const [mode, setMode] = useState('')
  const [model, setModel] = useState('')
  const [effort, setEffort] = useState('')
  const [showRequired, setShowRequired] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const svc = services.find((s) => s.id === service)
  const workspace = chosenWs || svc?.workspace || ''
  const account = chosenAcct || cfg?.defaultAccount || accounts[0]?.id || ''
  const vars = svc ? cfg?.debug.profiles[`${svc.cluster}/${env}`] : undefined
  const ticketOK = ticket.trim() === '' || keyRE.test(ticket.trim())

  const start = async () => {
    setShowRequired(true)
    if (!svc || !description.trim() || !ticketOK) return
    setBusy(true)
    setError(null)
    try {
      const res = await api<ChatCreated>('/api/debugs', {
        method: 'POST',
        body: JSON.stringify({
          service, env, workspaceId: workspace, accountId: account, description, ticket: ticket.trim(),
          permissionMode: mode, model, effort,
        }),
      })
      qc.invalidateQueries({ queryKey: ['sessions'] })
      selectSession(res.card.key)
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
        aria-label="New debug"
        onSubmit={(e) => {
          e.preventDefault()
          void start()
        }}
      >
        <h3>New debug</h3>
        {services.length === 0 ? (
          <p>
            Debug mode is off: add a <code>debug.services</code> list to <code>config.json</code> and restart the deck.
          </p>
        ) : (
          <>
            <div className="two">
              <div className="field">
                <label htmlFor="nd-svc">Service</label>
                <select
                  id="nd-svc"
                  className="input"
                  value={service}
                  autoFocus
                  onChange={(e) => {
                    setService(e.target.value)
                    setWorkspace('')
                  }}
                >
                  {services.map((s) => (
                    <option key={s.id} value={s.id}>{`${s.id} · ${s.cluster}`}</option>
                  ))}
                </select>
              </div>
              <div className="field">
                <span className="label">Environment</span>
                <div className="rv-seg dbg-env" role="radiogroup" aria-label="Environment">
                  {(cfg?.debug.envs ?? ['test', 'prod']).map((e) => (
                    <button
                      key={e}
                      type="button"
                      role="radio"
                      aria-checked={env === e}
                      className={env === e ? `on${e === 'prod' ? ' prod' : ''}` : undefined}
                      onClick={() => setEnv(e)}
                    >
                      {e === 'prod' ? 'Prod' : 'Test'}
                    </button>
                  ))}
                </div>
              </div>
            </div>
            {cfg?.debug.error ? (
              <p className="err">{cfg.debug.error}</p>
            ) : vars && vars.length > 0 ? (
              <p className="muted dbg-vars">Credentials: {vars.join(', ')}</p>
            ) : (
              svc && (
                <p className="err">
                  No {`${svc.cluster}_${env}_`.toUpperCase().replace(/[^A-Z0-9_]/g, '_')}* variables in {cfg?.debug.envFile}
                </p>
              )
            )}
            {env === 'prod' && <p className="err">Prod: Claude reads only and hands you any write command.</p>}
            <div className="two">
              <div className="field">
                <label htmlFor="nd-ws">Workspace</label>
                <select id="nd-ws" className="input" value={workspace} onChange={(e) => setWorkspace(e.target.value)}>
                  {!workspace && <option value="">Pick a workspace</option>}
                  {workspaces.map((w) => (
                    <option key={w.id} value={w.id}>{w.id}</option>
                  ))}
                </select>
              </div>
              <div className="field">
                <label htmlFor="nd-acct">Account</label>
                <select id="nd-acct" className="input" value={account} onChange={(e) => setAccount(e.target.value)}>
                  {accounts.map((a) => (
                    <option key={a.id} value={a.id} title={a.email}>{accountOption(a)}</option>
                  ))}
                </select>
                {accounts.find((a) => a.id === account)?.hooks === false && <NoHooksNote />}
              </div>
            </div>
            <div className="three">
              <div className="field">
                <label htmlFor="nd-mode">Mode</label>
                <select id="nd-mode" className="input" value={mode} onChange={(e) => setMode(e.target.value)}>
                  {permissionModes.map((m) => (
                    <option key={m.value} value={m.value}>{m.label}</option>
                  ))}
                </select>
                {mode === bypassMode && <span className="err">{bypassWarning}</span>}
              </div>
              <div className="field">
                <label htmlFor="nd-model">Model</label>
                <select id="nd-model" className="input" value={model} onChange={(e) => setModel(e.target.value)}>
                  {models.map((m) => (
                    <option key={m.value} value={m.value}>{m.label}</option>
                  ))}
                </select>
              </div>
              <div className="field">
                <label htmlFor="nd-effort">Effort</label>
                <select id="nd-effort" className="input" value={effort} onChange={(e) => setEffort(e.target.value)}>
                  {efforts.map((m) => (
                    <option key={m.value} value={m.value}>{m.label}</option>
                  ))}
                </select>
              </div>
            </div>
            <div className="field">
              <label htmlFor="nd-ticket">
                Jira ticket<span className="hint">optional</span>
              </label>
              <input
                id="nd-ticket"
                className="input"
                value={ticket}
                placeholder="BO-1234"
                aria-invalid={!ticketOK}
                onChange={(e) => setTicket(e.target.value.toUpperCase())}
              />
              {!ticketOK && <span className="err">Not a Jira key</span>}
            </div>
            <div className="field">
              <label htmlFor="nd-desc">Bug</label>
              <textarea
                id="nd-desc"
                className="textarea"
                rows={5}
                value={description}
                placeholder="What happens, for whom, since when; ids, times, error text"
                aria-invalid={showRequired && !description.trim()}
                onChange={(e) => setDescription(e.target.value)}
              />
              {showRequired && !description.trim() && <span className="err">Required</span>}
            </div>
          </>
        )}
        {error && (
          <p className="err" role="alert">
            {error}
          </p>
        )}
        <div className="actions">
          <button type="button" className="btn" onClick={onClose}>
            Cancel
          </button>
          {services.length > 0 && (
            <button type="submit" className="btn primary" disabled={busy}>
              {busy ? 'Starting…' : 'Start debug'}
            </button>
          )}
        </div>
      </form>
    </div>
  )
}
