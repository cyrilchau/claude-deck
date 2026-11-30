import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import type { WorkspacePreview, WorkspaceSuggestion } from '../../api/types'

const defaultTemplate = 'feature/<KEY>-<slug>'

export function AddWorkspaceDialog({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient()
  const [path, setPath] = useState('')
  const [debounced, setDebounced] = useState('')
  const [id, setId] = useState<string | null>(null)
  const [template, setTemplate] = useState(defaultTemplate)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const t = setTimeout(() => setDebounced(path.trim()), 300)
    return () => clearTimeout(t)
  }, [path])

  const suggestions = useQuery({
    queryKey: ['workspaces', 'suggestions'],
    queryFn: () => api<{ suggestions: WorkspaceSuggestion[] }>('/api/workspaces/suggestions'),
    select: (d) => d.suggestions,
    staleTime: 0,
  })
  const preview = useQuery({
    queryKey: ['workspaces', 'preview', debounced],
    queryFn: () =>
      api<WorkspacePreview>('/api/workspaces/preview', { method: 'POST', body: JSON.stringify({ path: debounced }) }),
    enabled: debounced !== '',
    retry: false,
  })
  const p = debounced !== '' && debounced === path.trim() ? preview.data : undefined
  const idValue = id ?? p?.suggestedId ?? ''

  const add = async () => {
    setBusy(true)
    setError(null)
    try {
      await api('/api/workspaces', {
        method: 'POST',
        body: JSON.stringify({ path: path.trim(), id: idValue.trim(), branchTemplate: template.trim() }),
      })
      await qc.invalidateQueries({ queryKey: ['config'] })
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
        aria-label="Add workspace"
        onSubmit={(e) => {
          e.preventDefault()
          void add()
        }}
      >
        <h3>Add workspace</h3>
        <div className="field">
          <label htmlFor="aw-path">Path</label>
          <input
            id="aw-path"
            className="input mono"
            value={path}
            autoFocus
            placeholder="~/Documents/…/my-workspace"
            onChange={(e) => {
              setPath(e.target.value)
              setId(null)
            }}
          />
          {(suggestions.data?.length ?? 0) > 0 && (
            <div className="suggest" role="listbox" aria-label="Suggestions">
              <div className="menu-label">Suggestions</div>
              {suggestions.data?.map((s) => (
                <button
                  key={s.path}
                  type="button"
                  role="option"
                  aria-selected={s.path === path}
                  className={s.path === path ? 'menu-item on' : 'menu-item'}
                  title={s.path}
                  onClick={() => {
                    setPath(s.path)
                    setId(null)
                  }}
                >
                  <b>{s.suggestedId}</b>
                  <span className="mono">{s.path}</span>
                  <span className="n">{s.repoCount} repo{s.repoCount === 1 ? '' : 's'}</span>
                </button>
              ))}
            </div>
          )}
        </div>
        {path.trim() !== '' && (
          <div className="field">
            <div className="label">Repos</div>
            {preview.error && debounced === path.trim() ? (
              <span className="err">{preview.error.message}</span>
            ) : !p ? (
              <span className="muted">Looking…</span>
            ) : !p.exists ? (
              <span className="err">Directory not found</span>
            ) : !p.isDir ? (
              <span className="err">Not a directory</span>
            ) : p.repos.length === 0 ? (
              <span className="muted">No git repos found</span>
            ) : (
              <div className="repos">
                {p.repos.map((r) => (
                  <span key={r.rel} className="chip" title={`${r.realPath} · ${r.defaultBranch}`}>
                    <span>{r.rel}</span>
                  </span>
                ))}
              </div>
            )}
          </div>
        )}
        <div className="two">
          <div className="field">
            <label htmlFor="aw-id">ID</label>
            <input id="aw-id" className="input" value={idValue} onChange={(e) => setId(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="aw-tmpl">Branch template</label>
            <input
              id="aw-tmpl"
              className="input mono"
              value={template}
              onChange={(e) => setTemplate(e.target.value)}
            />
          </div>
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
          <button type="submit" className="btn primary" disabled={busy || path.trim() === ''}>
            {busy ? 'Adding…' : 'Add workspace'}
          </button>
        </div>
      </form>
    </div>
  )
}
