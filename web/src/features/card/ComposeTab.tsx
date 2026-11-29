import { useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import type { CardDetail, DeckConfig, Knowledge, Preview } from '../../api/types'
import { Icon } from '../../components/Icon'
import type { CardDraft } from './useCardDraft'

const urlRE = /^https?:\/\/\S+$/i

export function ComposeTab({ cardKey, card, cfg, draft: d, preview, previewError, onExecute, executing, executeError }: {
  cardKey: string
  card: CardDetail
  cfg: DeckConfig
  draft: CardDraft
  preview: Preview | undefined
  previewError: string | null
  onExecute: () => void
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
          {executing ? 'Starting…' : 'Execute'}
        </button>
        {executeError ? (
          <span className="err" role="alert">{executeError}</span>
        ) : d.saveError ? (
          <span className="err">Not saved: {d.saveError}</span>
        ) : (
          <span className="note">
            Starts claude in tmux as <span className="mono">deck-{cardKey}</span>
          </span>
        )}
      </div>
    </div>
  )
}
