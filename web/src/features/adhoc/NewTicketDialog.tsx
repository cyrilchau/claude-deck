import { useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api, errorLines } from '../../api/client'
import { useIssueTypes, useProjects } from '../../api/queries'
import type { Project } from '../../api/types'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { cardHref } from '../../lib/route'

const memoryKey = 'deck.newTicket'
const previewLines = 6

function recall(): { project: string; typeId: string } {
  try {
    const v = JSON.parse(localStorage.getItem(memoryKey) ?? 'null') as { project?: unknown; typeId?: unknown } | null
    return { project: typeof v?.project === 'string' ? v.project : '', typeId: typeof v?.typeId === 'string' ? v.typeId : '' }
  } catch {
    return { project: '', typeId: '' }
  }
}

function remember(project: string, typeId: string) {
  try {
    localStorage.setItem(memoryKey, JSON.stringify({ project, typeId }))
  } catch {
    // Storage may be unavailable; remembering is a convenience.
  }
}

function ProjectPicker({ projects, value, onChange, loading }: {
  projects: Project[]
  value: string
  onChange: (key: string) => void
  loading: boolean
}) {
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const selected = projects.find((p) => p.key === value)
  const matches = useMemo(() => {
    const q = query.trim().toLowerCase()
    return q ? projects.filter((p) => p.key.toLowerCase().includes(q) || p.name.toLowerCase().includes(q)) : projects
  }, [projects, query])
  const pick = (key: string) => {
    onChange(key)
    setQuery('')
    setOpen(false)
  }
  return (
    <div className="picker">
      <input
        id="nt-project"
        className="input"
        role="combobox"
        aria-expanded={open}
        aria-controls="nt-project-list"
        autoComplete="off"
        placeholder={loading ? 'Loading projects…' : 'Search projects'}
        value={open || !selected ? query : `${selected.key} · ${selected.name}`}
        onChange={(e) => {
          setQuery(e.target.value)
          setOpen(true)
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && open && matches[0]) {
            e.preventDefault()
            pick(matches[0].key)
          } else if (e.key === 'Escape' && open) {
            e.stopPropagation()
            setOpen(false)
          }
        }}
      />
      {open && !loading && (
        <div className="menu" id="nt-project-list" role="listbox">
          {matches.length === 0 && <div className="menu-empty">No matching projects</div>}
          {matches.map((p) => (
            <button
              key={p.key}
              type="button"
              role="option"
              aria-selected={p.key === value}
              className={p.key === value ? 'menu-item on' : 'menu-item'}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => pick(p.key)}
            >
              <b>{p.key}</b>
              <span>{p.name}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

export function NewTicketDialog({ onClose, onCreated }: { onClose: () => void; onCreated: (key: string) => void }) {
  const qc = useQueryClient()
  const [project, setProject] = useState(() => recall().project)
  const [chosenType, setTypeId] = useState(() => recall().typeId)
  const [summary, setSummary] = useState('')
  const [description, setDescription] = useState('')
  const [showRequired, setShowRequired] = useState(false)
  const [reviewing, setReviewing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState<string[]>([])
  const projects = useProjects(true)
  const projectList = useMemo(() => projects.data ?? [], [projects.data])
  const projectObj = projectList.find((p) => p.key === project)
  const types = useIssueTypes(projectObj ? project : '')
  const typeList = useMemo(() => types.data ?? [], [types.data])
  // A remembered type the project does not offer falls back to its first type.
  const typeObj = typeList.find((t) => t.id === chosenType) ?? typeList[0]
  const typeId = typeObj?.id ?? ''
  const trimmed = summary.trim()

  const review = () => {
    setShowRequired(true)
    if (!projectObj || !typeObj || !trimmed) return
    setErrors([])
    setReviewing(true)
  }

  const create = async () => {
    setBusy(true)
    try {
      const res = await api<{ key: string; url: string }>('/api/jira/issues', {
        method: 'POST',
        body: JSON.stringify({ project, issueTypeId: typeId, summary: trimmed, description }),
      })
      remember(project, typeId)
      qc.invalidateQueries({ queryKey: ['board'] })
      onCreated(res.key)
      window.location.hash = cardHref(res.key).slice(1)
    } catch (e) {
      setErrors(errorLines(e))
      setReviewing(false)
    } finally {
      setBusy(false)
    }
  }

  const descLines = description.trim().split('\n')
  const descPreview = descLines.slice(0, previewLines).join('\n') + (descLines.length > previewLines ? '\n…' : '')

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
          aria-label="New ticket"
          onSubmit={(e) => {
            e.preventDefault()
            review()
          }}
        >
          <h3>New ticket</h3>
          <div className="two">
            <div className="field">
              <label htmlFor="nt-project">Project</label>
              <ProjectPicker projects={projectList} value={project} onChange={setProject} loading={projects.isPending} />
              {projects.error && <span className="err">{projects.error.message}</span>}
              {showRequired && !projectObj && !projects.error && <span className="err">Required</span>}
            </div>
            <div className="field">
              <label htmlFor="nt-type">Issue type</label>
              <select
                id="nt-type"
                className="input"
                value={typeId}
                disabled={!projectObj || types.isPending}
                onChange={(e) => setTypeId(e.target.value)}
              >
                {!projectObj && <option value="">Pick a project first</option>}
                {projectObj && types.isPending && <option value="">Loading…</option>}
                {typeList.map((t) => (
                  <option key={t.id} value={t.id}>{t.name}</option>
                ))}
              </select>
              {types.error && <span className="err">{types.error.message}</span>}
            </div>
          </div>
          <div className="field">
            <label htmlFor="nt-summary">Summary</label>
            <input
              id="nt-summary"
              className="input"
              value={summary}
              maxLength={255}
              autoFocus
              aria-invalid={showRequired && !trimmed}
              onChange={(e) => setSummary(e.target.value)}
            />
            {showRequired && !trimmed && <span className="err">Required</span>}
          </div>
          <div className="field">
            <label htmlFor="nt-desc">
              Description<span className="hint">optional · blank line starts a paragraph</span>
            </label>
            <textarea
              id="nt-desc"
              className="textarea"
              rows={6}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </div>
          {errors.length > 0 && (
            <div className="err form-errors" role="alert">
              <b>Jira rejected the ticket</b>
              {errors.map((l) => (
                <span key={l}>{l}</span>
              ))}
            </div>
          )}
          <div className="actions">
            <button type="button" className="btn" onClick={onClose}>
              Cancel
            </button>
            <button type="submit" className="btn primary">
              Review
            </button>
          </div>
        </form>
      </div>
      {reviewing && projectObj && typeObj && (
        <ConfirmDialog
          title="Create ticket in Jira?"
          confirmLabel="Create ticket"
          busy={busy}
          error={null}
          onConfirm={create}
          onCancel={() => setReviewing(false)}
        >
          Create <b>{typeObj.name}</b> in <b>{projectObj.key}</b> assigned to you.
          <span className="confirm-block">
            <span className="muted">Summary</span>
            <b>{trimmed}</b>
          </span>
          {description.trim() && (
            <span className="confirm-block">
              <span className="muted">Description</span>
              <span className="preview">{descPreview}</span>
            </span>
          )}
        </ConfirmDialog>
      )}
    </>
  )
}
