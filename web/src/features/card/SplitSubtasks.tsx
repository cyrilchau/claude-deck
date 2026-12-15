import { useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { ApiError, api } from '../../api/client'
import type { SubtaskDraft, SubtaskProposal, SubtasksCreated } from '../../api/types'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { showToast } from '../../lib/toast'

const maxRows = 8

type Row = SubtaskDraft & { id: number }

let nextId = 0
const toRow = (d: SubtaskDraft): Row => ({ ...d, id: nextId++ })

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e))

export function SplitSubtasks({ issueKey, onClose }: { issueKey: string; onClose: () => void }) {
  const qc = useQueryClient()
  const [existing, setExisting] = useState<SubtaskProposal['existing']>([])
  const [rows, setRows] = useState<Row[]>([])
  const [proposing, setProposing] = useState(true)
  const [proposeError, setProposeError] = useState<string | null>(null)
  const [reviewing, setReviewing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [createError, setCreateError] = useState<string | null>(null)
  const base = `/api/cards/${encodeURIComponent(issueKey)}/subtasks`

  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let live = true
    api<SubtaskProposal>(`${base}/propose`, { method: 'POST' })
      .then(
        (res) => {
          if (!live) return
          setExisting(res.existing)
          setRows(res.proposals.map(toRow))
        },
        (e: unknown) => live && setProposeError(errText(e)),
      )
      .finally(() => live && setProposing(false))
    return () => {
      live = false
    }
  }, [base, attempt])

  const proposeAgain = () => {
    setProposing(true)
    setProposeError(null)
    setAttempt((a) => a + 1)
  }

  const filled = rows.map((r) => ({ ...r, summary: r.summary.trim() })).filter((r) => r.summary)
  const update = (id: number, patch: Partial<SubtaskDraft>) =>
    setRows((rs) => rs.map((r) => (r.id === id ? { ...r, ...patch } : r)))

  const create = async () => {
    setBusy(true)
    setCreateError(null)
    let created: SubtasksCreated['created'] = []
    try {
      const res = await api<SubtasksCreated>(base, {
        method: 'POST',
        body: JSON.stringify({
          subtasks: filled.map(({ summary, description, assignToMe }) => ({ summary, description: description.trim(), assignToMe })),
        }),
      })
      created = res.created
    } catch (e) {
      // A 502 still lists the rows Jira created before it stopped.
      const data = e instanceof ApiError ? (e.data as Partial<SubtasksCreated> | null) : null
      created = data?.created ?? []
      setCreateError(errText(e))
    } finally {
      setBusy(false)
      setReviewing(false)
    }
    if (created.length > 0) {
      qc.invalidateQueries({ queryKey: ['board'] })
      qc.invalidateQueries({ queryKey: ['card', issueKey] })
      const done = new Set(created.map((c) => c.summary))
      setRows((rs) => rs.filter((r) => !done.has(r.summary.trim())))
      setExisting((ex) => [...ex, ...created.map((c) => ({ ...c, status: '' }))])
      showToast(`Created ${created.map((c) => c.key).join(', ')}`)
    }
    if (created.length === filled.length) onClose()
  }

  return (
    <>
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
          aria-label={`Split ${issueKey} into sub-tasks`}
          onSubmit={(e) => {
            e.preventDefault()
            if (filled.length > 0) setReviewing(true)
          }}
        >
          <h3>Split {issueKey} into sub-tasks</h3>
          {existing.length > 0 && (
            <div className="subtasks">
              <div className="subtasks-h">Already on the ticket</div>
              {existing.map((st) => (
                <div className="subtask" key={st.key}>
                  <span className="key">{st.key}</span>
                  <span className="subtask-title">{st.summary}</span>
                  {st.status && <span className="subtask-status">{st.status}</span>}
                </div>
              ))}
            </div>
          )}
          {proposing ? (
            <div aria-busy="true" className="split-wait">
              <span className="muted">Claude is reading the ticket…</span>
              <span className="skel" style={{ width: '80%' }} />
              <span className="skel" style={{ width: '65%' }} />
              <span className="skel" style={{ width: '70%' }} />
            </div>
          ) : (
            <>
              {proposeError && <p className="err" role="alert">{proposeError}</p>}
              {!proposeError && rows.length === 0 && <p className="muted">Claude found nothing to add.</p>}
              {rows.map((r) => (
                <div className="split-item" key={r.id}>
                  <div className="split-row">
                    <input
                      className="input"
                      aria-label="Sub-task summary"
                      value={r.summary}
                      maxLength={255}
                      onChange={(e) => update(r.id, { summary: e.target.value })}
                    />
                    <label className="split-me">
                      <input type="checkbox" checked={r.assignToMe} onChange={(e) => update(r.id, { assignToMe: e.target.checked })} />
                      Assign to me
                    </label>
                    <button type="button" className="btn sm" aria-label="Remove row" onClick={() => setRows((rs) => rs.filter((x) => x.id !== r.id))}>
                      Remove
                    </button>
                  </div>
                  <textarea
                    className="textarea"
                    aria-label="Sub-task description"
                    placeholder="Description (optional)"
                    rows={Math.min(Math.max(r.description.split('\n').length, 2), 6)}
                    maxLength={4000}
                    value={r.description}
                    onChange={(e) => update(r.id, { description: e.target.value })}
                  />
                </div>
              ))}
              <div className="split-tools">
                <button
                  type="button"
                  className="btn sm"
                  disabled={rows.length >= maxRows}
                  onClick={() => setRows((rs) => [...rs, toRow({ summary: '', description: '', assignToMe: true })])}
                >
                  Add row
                </button>
                <button type="button" className="btn sm" onClick={proposeAgain}>
                  Propose again
                </button>
              </div>
            </>
          )}
          {createError && (
            <div className="err form-errors" role="alert">
              <b>Jira stopped the run</b>
              <span>{createError}</span>
            </div>
          )}
          <div className="actions">
            <button type="button" className="btn" onClick={onClose}>
              Cancel
            </button>
            <button type="submit" className="btn primary" disabled={proposing || filled.length === 0}>
              Review
            </button>
          </div>
        </form>
      </div>
      {reviewing && (
        <ConfirmDialog
          title={`Create ${filled.length} sub-task${filled.length > 1 ? 's' : ''} in Jira?`}
          confirmLabel="Create sub-tasks"
          busy={busy}
          error={null}
          onConfirm={create}
          onCancel={() => setReviewing(false)}
        >
          Under <b>{issueKey}</b>:
          {filled.map((r) => (
            <span className="confirm-block" key={r.id}>
              <b>{r.summary}</b>
              {r.description.trim() && <span className="preview">{r.description.trim()}</span>}
              <span className="muted">{r.assignToMe ? 'Assigned to you' : 'Unassigned'}</span>
            </span>
          ))}
        </ConfirmDialog>
      )}
    </>
  )
}
