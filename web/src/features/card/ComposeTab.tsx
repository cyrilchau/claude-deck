import { useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import { useWorktrees } from '../../api/queries'
import type { CardDetail, CleanupReport, DeckConfig, Knowledge, Preview } from '../../api/types'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Icon } from '../../components/Icon'
import { bypassMode, bypassWarning, permissionModes } from '../../lib/permissionMode'
import type { CardDraft } from './useCardDraft'

const urlRE = /^https?:\/\/\S+$/i

const cardDirLine = (r: CleanupReport) => (r.cardDirRemoved ? 'removed' : `kept: ${r.kept ?? ''}`)

export function ComposeTab({ cardKey, card, cfg, draft: d, preview, previewError, onExecute, restart, executing, executeError }: {
  cardKey: string
  card: CardDetail
  cfg: DeckConfig
  draft: CardDraft
  preview: Preview | undefined
  previewError: string | null
  onExecute: () => void
  /** A session is open, so the button restarts it. */
  restart: boolean
  executing: boolean
  executeError: string | null
}) {
  const qc = useQueryClient()
  const draft = d.draft
  const fileInput = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)
  const [uploading, setUploading] = useState(0)
  const [knowError, setKnowError] = useState<string | null>(null)
  const [linkLabel, setLinkLabel] = useState('')
  const [linkURL, setLinkURL] = useState('')
  const [linkError, setLinkError] = useState<string | null>(null)
  const worktrees = useWorktrees(cardKey, true)
  const [confirmCleanup, setConfirmCleanup] = useState(false)
  const [cleaning, setCleaning] = useState(false)
  const [cleanupError, setCleanupError] = useState<string | null>(null)
  const [cleanupReport, setCleanupReport] = useState<CleanupReport | null>(null)

  if (!draft) return null
  const ws = cfg.workspaces.find((w) => w.id === draft.workspaceId)
  const files = card.knowledge.filter((k) => k.kind === 'file')

  const refreshKnowledge = () => {
    qc.invalidateQueries({ queryKey: ['card', cardKey] })
    qc.invalidateQueries({ queryKey: ['preview', cardKey] })
  }

  // Callers pass a copied array: the input's FileList empties when its value resets.
  const upload = async (picked: File[]) => {
    if (picked.length === 0) return
    setKnowError(null)
    if (!draft.workspaceId) {
      setKnowError('Pick a workspace first: files are copied into it.')
      return
    }
    try {
      await d.flush()
    } catch {
      setKnowError('Settings did not save, so the upload was skipped.')
      return
    }
    setUploading((n) => n + picked.length)
    const failed: string[] = []
    for (const f of picked) {
      const form = new FormData()
      form.append('file', f, f.name)
      try {
        await api<Knowledge>(`/api/cards/${encodeURIComponent(cardKey)}/knowledge`, { method: 'POST', body: form })
      } catch (e) {
        failed.push(`${f.name}: ${e instanceof Error ? e.message : String(e)}`)
      } finally {
        setUploading((n) => n - 1)
      }
    }
    if (failed.length) setKnowError(failed.join('; '))
    refreshKnowledge()
  }

  const removeFile = async (k: Knowledge) => {
    setKnowError(null)
    try {
      await api(`/api/cards/${encodeURIComponent(cardKey)}/knowledge/${k.id}`, { method: 'DELETE' })
    } catch (e) {
      setKnowError(e instanceof Error ? e.message : String(e))
    }
    refreshKnowledge()
  }

  const addLink = () => {
    const url = linkURL.trim()
    if (!urlRE.test(url)) {
      setLinkError('Enter a full URL starting with http:// or https://')
      return
    }
    setLinkError(null)
    d.update({ links: [...draft.links, { label: linkLabel.trim(), url }] })
    setLinkLabel('')
    setLinkURL('')
  }

  const cleanup = async () => {
    setCleaning(true)
    setCleanupError(null)
    try {
      const rep = await api<CleanupReport>(`/api/cards/${encodeURIComponent(cardKey)}/cleanup`, { method: 'POST' })
      setCleanupReport(rep)
      setConfirmCleanup(false)
    } catch (e) {
      setCleanupError(e instanceof Error ? e.message : String(e))
    } finally {
      setCleaning(false)
      qc.invalidateQueries({ queryKey: ['worktrees', cardKey] })
    }
  }

  const cardDir = worktrees.data?.cardDir ?? ''
  const wtList = worktrees.data?.worktrees ?? []

  const toggleRepo = (rel: string) => {
    const repos = draft.repos.includes(rel) ? draft.repos.filter((r) => r !== rel) : [...draft.repos, rel]
    d.update({ repos })
  }

  return (
    <div>
      <div className="field">
        <span className="label">Repos in scope</span>
        {!ws ? (
          <span className="muted">Pick a workspace to list its repos.</span>
        ) : ws.error ? (
          <span className="err">{ws.error}</span>
        ) : ws.repos.length === 0 ? (
          <span className="muted">No repos found in {ws.id}.</span>
        ) : (
          <div className="repos" role="group" aria-label="Repos in scope">
            {ws.repos.map((r) => {
              const on = draft.repos.includes(r.rel)
              return (
                <button
                  key={r.rel}
                  type="button"
                  className={on ? 'repo on' : 'repo'}
                  aria-pressed={on}
                  onClick={() => toggleRepo(r.rel)}
                  title={r.realPath}
                >
                  <span className="chk" />
                  {r.rel}
                </button>
              )
            })}
          </div>
        )}
        {draft.repos.length > 0 && (
          <div className="repos" style={{ marginTop: 8 }}>
            <button
              type="button"
              className={draft.isolate ? 'repo on' : 'repo'}
              aria-pressed={draft.isolate}
              onClick={() => d.update({ isolate: !draft.isolate })}
            >
              <span className="chk" />
              Isolate in worktrees
            </button>
          </div>
        )}
        {draft.repos.length > 0 && draft.isolate && preview?.cardDir && (
          <span className="muted mono" style={{ display: 'block', marginTop: 6 }}>{preview.cardDir}</span>
        )}
      </div>

      {(cardDir || cleanupReport) && (
        <div className="field">
          <span className="label">Worktrees</span>
          {worktrees.error && <span className="err">{worktrees.error.message}</span>}
          {wtList.length > 0 && (
            <div className="know">
              {wtList.map((w) => (
                <div className="know-row" key={w.rel}>
                  <Icon name="branch" />
                  <span className="name" title={w.path}>{w.rel}</span>
                  <span className="name mono muted" title={w.branch}>{w.branch}</span>
                  {w.error ? (
                    <span className="x err" title={w.error}>error</span>
                  ) : (
                    <span className="x">
                      {w.dirty ? 'dirty' : 'clean'}
                      {' · '}
                      {w.upstream ? `${w.ahead} ahead` : 'no upstream'}
                    </span>
                  )}
                </div>
              ))}
            </div>
          )}
          {cleanupReport && (
            <div className="know" style={{ marginTop: 8 }} role="status">
              {cleanupReport.results.map((r) => (
                <div className="know-row" key={r.rel}>
                  <span className="name">{r.rel}</span>
                  <span className={r.removed ? 'x' : 'x err'} title={r.reason}>
                    {r.removed ? 'removed' : `kept: ${r.reason}`}
                  </span>
                </div>
              ))}
              <div className="know-row">
                <span className="name muted">Card dir</span>
                <span className="x">{cardDirLine(cleanupReport)}</span>
              </div>
            </div>
          )}
          {cardDir && (
            <button
              type="button"
              className="btn"
              style={{ marginTop: 8 }}
              onClick={() => {
                setCleanupError(null)
                setConfirmCleanup(true)
              }}
            >
              Clean up
            </button>
          )}
        </div>
      )}
      {confirmCleanup && (
        <ConfirmDialog
          title="Clean up worktrees?"
          confirmLabel="Clean up"
          busy={cleaning}
          error={cleanupError}
          onConfirm={cleanup}
          onCancel={() => setConfirmCleanup(false)}
        >
          Remove clean, pushed worktrees for <b>{cardKey}</b>? Dirty or unpushed ones are kept.
        </ConfirmDialog>
      )}

      <div className="field">
        <label htmlFor="permission-mode">Mode</label>
        <select
          id="permission-mode"
          className="input"
          value={draft.permissionMode}
          onChange={(e) => d.update({ permissionMode: e.target.value })}
        >
          {permissionModes.map((m) => (
            <option key={m.value} value={m.value}>{m.label}</option>
          ))}
        </select>
        {draft.permissionMode === bypassMode && <span className="err">{bypassWarning}</span>}
      </div>

      <div className="two">
        <div className="field">
          <label htmlFor="base-branch">Root branch</label>
          <input
            id="base-branch"
            className="input mono"
            value={d.baseValue}
            placeholder={d.defaultBase}
            onChange={(e) => d.update({ baseBranch: e.target.value, baseTouched: true })}
            spellCheck={false}
          />
        </div>
        <div className="field">
          <label htmlFor="ticket-branch">Ticket branch</label>
          <input
            id="ticket-branch"
            className="input mono"
            value={draft.branchTouched ? draft.branch : (preview?.branch ?? '')}
            placeholder={preview?.branch || (draft.workspaceId ? '' : 'Pick a workspace')}
            onChange={(e) => d.update({ branch: e.target.value, branchTouched: true })}
            spellCheck={false}
          />
        </div>
      </div>

      <div className="field">
        <label htmlFor="extra-info">
          Extra info<span className="hint">added to the prompt</span>
        </label>
        <textarea
          id="extra-info"
          className="textarea"
          value={draft.extraInfo}
          onChange={(e) => d.update({ extraInfo: e.target.value })}
        />
      </div>

      <div className="field">
        <span className="label">Knowledge</span>
        {(files.length > 0 || draft.links.length > 0) && (
          <div className="know">
            {files.map((k) => (
              <div className="know-row" key={`f${k.id}`}>
                <Icon name="file" />
                <span className="name" title={k.pathOrUrl}>{k.label}</span>
                <span className="x">tasks/{cardKey}/context</span>
                <button className="icon-btn" aria-label={`Remove ${k.label}`} title="Remove" onClick={() => removeFile(k)}>
                  <Icon name="x" size={14} />
                </button>
              </div>
            ))}
            {draft.links.map((l, i) => (
              <div className="know-row" key={`l${i}`}>
                <Icon name="link" />
                <a className="name" href={l.url} target="_blank" rel="noreferrer" title={l.url} style={{ color: 'inherit', textDecoration: 'none' }}>
                  {l.label || l.url}
                </a>
                <span className="x">link</span>
                <button
                  className="icon-btn"
                  aria-label={`Remove ${l.label || l.url}`}
                  title="Remove"
                  onClick={() => d.update({ links: draft.links.filter((_, j) => j !== i) })}
                >
                  <Icon name="x" size={14} />
                </button>
              </div>
            ))}
          </div>
        )}
        <button
          type="button"
          className={over ? 'drop over' : 'drop'}
          onClick={() => fileInput.current?.click()}
          onDragOver={(e) => {
            e.preventDefault()
            setOver(true)
          }}
          onDragLeave={() => setOver(false)}
          onDrop={(e) => {
            e.preventDefault()
            setOver(false)
            void upload(Array.from(e.dataTransfer.files))
          }}
        >
          {uploading > 0 ? `Uploading ${uploading} file${uploading > 1 ? 's' : ''}…` : 'Drop files or click to pick'}
        </button>
        <input
          ref={fileInput}
          type="file"
          multiple
          hidden
          onChange={(e) => {
            void upload(Array.from(e.target.files ?? []))
            e.target.value = ''
          }}
        />
        {knowError && <span className="err">{knowError}</span>}
        <form
          className="link-add"
          onSubmit={(e) => {
            e.preventDefault()
            addLink()
          }}
        >
          <input
            className="input"
            placeholder="Label"
            aria-label="Link label"
            value={linkLabel}
            onChange={(e) => setLinkLabel(e.target.value)}
          />
          <input
            className="input"
            placeholder="https://…"
            aria-label="Link URL"
            value={linkURL}
            onChange={(e) => {
              setLinkURL(e.target.value)
              setLinkError(null)
            }}
          />
          <button className="btn" type="submit" style={{ height: 32 }}>
            <Icon name="plus" size={14} />
            Add link
          </button>
        </form>
        {linkError && <span className="err">{linkError}</span>}
      </div>

      <div className="field">
        <span className="label">Prompt</span>
        {previewError ? (
          <span className="err">{previewError}</span>
        ) : (
          <div className="preview mono">{preview ? preview.prompt : 'Composing…'}</div>
        )}
      </div>

      <div className="exec">
        <button className="btn primary" onClick={onExecute} disabled={executing}>
          <Icon name="play" />
          {executing ? 'Starting…' : restart ? 'Restart' : 'Execute'}
        </button>
        {executeError ? (
          <span className="err" role="alert">{executeError}</span>
        ) : d.saveError ? (
          <span className="err">Not saved: {d.saveError}</span>
        ) : (
          <span className="note">
            {restart ? 'Stops the running session and starts a new one in ' : 'Starts claude in tmux as '}
            <span className="mono">deck-{cardKey}</span>
          </span>
        )}
      </div>
    </div>
  )
}
