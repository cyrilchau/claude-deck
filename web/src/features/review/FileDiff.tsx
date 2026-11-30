import { Fragment, useMemo, useState } from 'react'
import type { ReviewFile } from '../../api/types'
import { Icon } from '../../components/Icon'
import { parsePatch, splitPath } from './patch'
import type { LineComment } from './store'

export type Anchor = { line: number; side: 'old' | 'new' }

export function FilePath({ path }: { path: string }) {
  const [dir, base] = splitPath(path)
  return (
    <span className="rv-path" title={path}>
      {dir && <span className="muted">{dir}</span>}
      {base}
    </span>
  )
}

export function FileDiff({ repo, file, comments, onAdd, onDelete }: {
  repo: string
  file: ReviewFile
  comments: LineComment[]
  onAdd: (c: Omit<LineComment, 'id'>) => void
  onDelete: (id: string) => void
}) {
  const [collapsed, setCollapsed] = useState(false)
  const [open, setOpen] = useState<Anchor | null>(null)
  const [draft, setDraft] = useState('')
  const lines = useMemo(() => parsePatch(file.patch), [file.patch])

  const at = (a: Anchor) => comments.filter((c) => c.line === a.line && c.side === a.side)
  const startComment = (a: Anchor) => {
    setOpen(a)
    setDraft('')
  }
  const save = () => {
    if (!open || !draft.trim()) return
    onAdd({ repo, path: file.path, line: open.line, side: open.side, text: draft.trim() })
    setOpen(null)
    setDraft('')
  }

  let body
  if (file.binary) {
    body = <div className="rv-placeholder">Binary file not shown</div>
  } else if (lines.length === 0) {
    body = (
      <div className="rv-placeholder">
        {file.truncated ? 'Diff too large to show' : file.status === 'R' ? 'Renamed without changes' : 'No content changes'}
      </div>
    )
  } else {
    body = (
      <>
        <table className="diff mono">
          <colgroup>
            <col className="c-ln" />
            <col className="c-ln" />
            <col />
          </colgroup>
          <tbody>
            {lines.map((l, i) => {
              if (l.kind === 'hunk') {
                return (
                  <tr key={i} className="hunk">
                    <td colSpan={3}>{l.text}</td>
                  </tr>
                )
              }
              if (l.kind === 'meta') {
                return (
                  <tr key={i} className="meta">
                    <td className="ln" />
                    <td className="ln" />
                    <td className="code">{l.text}</td>
                  </tr>
                )
              }
              const a: Anchor = l.kind === 'del' ? { line: l.old ?? 0, side: 'old' } : { line: l.new ?? 0, side: 'new' }
              const here = at(a)
              const isOpen = open?.line === a.line && open.side === a.side
              const title = `Comment on line ${a.line}`
              return (
                <Fragment key={i}>
                  <tr className={l.kind}>
                    <td className="ln">
                      {l.old !== null && <button type="button" title={title} onClick={() => startComment(a)}>{l.old}</button>}
                    </td>
                    <td className="ln">
                      {l.new !== null && <button type="button" title={title} onClick={() => startComment(a)}>{l.new}</button>}
                    </td>
                    <td className="code">
                      <span className="sign">{l.kind === 'add' ? '+' : l.kind === 'del' ? '-' : ' '}</span>
                      {l.text}
                    </td>
                  </tr>
                  {here.map((c) => (
                    <tr key={c.id} className="cm-row">
                      <td colSpan={3}>
                        <div className="cm">
                          <span className="cm-text">{c.text}</span>
                          <button type="button" className="icon-btn" aria-label="Delete comment" title="Delete comment" onClick={() => onDelete(c.id)}>
                            <Icon name="x" size={14} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  ))}
                  {isOpen && (
                    <tr className="cm-row">
                      <td colSpan={3}>
                        <form
                          className="cm-form"
                          onSubmit={(e) => {
                            e.preventDefault()
                            save()
                          }}
                        >
                          <textarea
                            className="textarea"
                            aria-label={title}
                            placeholder={`Comment on line ${a.line}`}
                            value={draft}
                            autoFocus
                            onChange={(e) => setDraft(e.target.value)}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
                                e.preventDefault()
                                save()
                              }
                              if (e.key === 'Escape') setOpen(null)
                            }}
                          />
                          <div className="cm-actions">
                            <button type="button" className="btn" onClick={() => setOpen(null)}>Cancel</button>
                            <button type="submit" className="btn primary" disabled={!draft.trim()}>Add comment</button>
                          </div>
                        </form>
                      </td>
                    </tr>
                  )}
                </Fragment>
              )
            })}
          </tbody>
        </table>
        {file.truncated && <div className="rv-placeholder">Diff truncated; open the file to see the rest</div>}
      </>
    )
  }

  return (
    <section className="rv-file">
      <header className="rv-file-h">
        <button
          type="button"
          className="icon-btn"
          aria-label={collapsed ? 'Expand file' : 'Collapse file'}
          title={collapsed ? 'Expand file' : 'Collapse file'}
          aria-expanded={!collapsed}
          onClick={() => setCollapsed(!collapsed)}
        >
          <Icon name="chev" size={14} className={collapsed ? 'rv-chev closed' : 'rv-chev'} />
        </button>
        <span className={`rv-st st-${file.status}`}>{file.status}</span>
        {file.oldPath && (
          <>
            <FilePath path={file.oldPath} />
            <span className="muted">→</span>
          </>
        )}
        <FilePath path={file.path} />
        <span className="sp" />
        <Counts file={file} />
      </header>
      {!collapsed && body}
    </section>
  )
}

export function Counts({ file }: { file: ReviewFile }) {
  if (file.binary) return <span className="rv-counts muted">bin</span>
  return (
    <span className="rv-counts mono">
      <span className="plus">+{file.additions}</span> <span className="minus">−{file.deletions}</span>
    </span>
  )
}
