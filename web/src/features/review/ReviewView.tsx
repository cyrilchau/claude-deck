import { useMemo, useRef, useState } from 'react'
import { ApiError, api } from '../../api/client'
import { useReview, useSessions } from '../../api/queries'
import type { ReviewRepo, ReviewScope } from '../../api/types'
import { Icon } from '../../components/Icon'
import { cardHref } from '../../lib/route'
import { ErrorBanner } from '../board/ErrorBanner'
import { Counts, FileDiff } from './FileDiff'
import { buildMessage, commentLabel, fileKey, storeKey, useStored, type LineComment } from './store'
import { buildTree, hiddenBy } from './tree'

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e))

const byLocation = (a: LineComment, b: LineComment) =>
  a.repo.localeCompare(b.repo) || a.path.localeCompare(b.path) || a.line - b.line

export function ReviewView({ cardKey }: { cardKey: string }) {
  const [storedScope, setScope] = useStored<string>('deck.review.scope', 'unpushed')
  const scope: ReviewScope = storedScope === 'branch' ? 'branch' : 'unpushed'
  const review = useReview(cardKey, scope)
  const sessions = useSessions()
  const [tab, setTab] = useState(0)
  const [comments, setComments] = useStored<LineComment[]>(storeKey(cardKey, 'comments'), [])
  const [general, setGeneral] = useStored<string>(storeKey(cardKey, 'general'), '')
  const [viewed, setViewed] = useStored<Record<string, boolean>>(storeKey(cardKey, 'viewed'), {})
  const [openError, setOpenError] = useState<string | null>(null)
  const fileRefs = useRef(new Map<string, HTMLDivElement>())

  const data = review.data
  const repos = data?.repos ?? []
  const repo: ReviewRepo | undefined = repos[Math.min(tab, repos.length - 1)]
  // A stale answer only costs a 409 on send, which shows the same hint.
  const alive = data?.alive === true || (sessions.data ?? []).some((s) => s.cardKey === cardKey && s.status !== 'done')
  const sorted = useMemo(() => [...comments].sort(byLocation), [comments])
  const tree = useMemo(() => buildTree(repo?.files ?? []), [repo])
  // The diffs follow the tree, so the list and the scroll order match.
  const ordered = useMemo(() => tree.flatMap((r) => (r.kind === 'file' ? [r.file] : [])), [tree])
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set())
  const toggleDir = (path: string) =>
    setCollapsed((c) => {
      const next = new Set(c)
      if (!next.delete(path)) next.add(path)
      return next
    })

  const openVSCode = async (rel: string) => {
    setOpenError(null)
    try {
      await api(`/api/cards/${encodeURIComponent(cardKey)}/open`, {
        method: 'POST',
        body: JSON.stringify({ app: 'vscode', repo: rel }),
      })
    } catch (e) {
      setOpenError(errText(e))
    }
  }

  const jump = (repoRel: string, path: string) => {
    const i = repos.findIndex((r) => r.rel === repoRel)
    if (i >= 0 && i !== tab) setTab(i)
    // The target tab renders on the next frame.
    requestAnimationFrame(() => fileRefs.current.get(fileKey(repoRel, path))?.scrollIntoView({ block: 'start' }))
  }

  const addComment = (c: Omit<LineComment, 'id'>) =>
    setComments([...comments, { ...c, id: `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}` }])
  const deleteComment = (id: string) => setComments(comments.filter((c) => c.id !== id))

  return (
    <div className="rv">
      <div className="bar">
        <a className="btn" href={cardHref(cardKey)}>
          <Icon name="back" size={14} />
          Back to card
        </a>
        <h1 className="rv-title">
          {cardKey}
          {data?.summary && <span className="sub">{data.summary}</span>}
        </h1>
        <span className="sp" />
        {openError && <span className="err" role="alert">{openError}</span>}
        {repo && (
          <button className="btn" onClick={() => void openVSCode(repo.rel)} title={`Open ${repo.rel} in VS Code`}>
            <Icon name="code" size={14} />
            Open in VS Code
          </button>
        )}
        <div className="rv-seg" role="group" aria-label="Changes to show">
          <button className={scope === 'unpushed' ? 'on' : undefined} onClick={() => setScope('unpushed')} title="Uncommitted changes and commits not yet on origin/<branch>">
            Unpushed
          </button>
          <button className={scope === 'branch' ? 'on' : undefined} onClick={() => setScope('branch')} title="The whole branch against its root branch">
            Whole branch
          </button>
        </div>
        <button className="btn" onClick={() => review.refetch()} disabled={review.isFetching}>
          <Icon name="refresh" size={14} />
          {review.isFetching ? 'Refreshing…' : 'Refresh'}
        </button>
      </div>
      {review.error && (
        <div className="rv-pad">
          <ErrorBanner message={review.error.message} onRetry={() => review.refetch()} />
        </div>
      )}
      {review.isPending && (
        <div className="rv-pad" aria-busy="true">
          <span className="skel" style={{ width: '40%', marginBottom: 10 }} />
          <span className="skel" style={{ width: '70%', marginBottom: 10 }} />
          <span className="skel" style={{ width: '55%' }} />
        </div>
      )}
      {data && repos.length === 0 && (
        <div className="rv-empty">
          <b>Nothing to review</b>
          <span>{data.note || 'This card has no repos.'}</span>
          <a className="btn" href={cardHref(cardKey)}>Back to card</a>
        </div>
      )}
      {repos.length > 1 && (
        <div className="tabs rv-tabs" role="tablist">
          {repos.map((r, i) => (
            <button
              key={r.rel}
              className={r === repo ? 'tab on' : 'tab'}
              role="tab"
              aria-selected={r === repo}
              onClick={() => setTab(i)}
            >
              {r.rel}
              <span className="muted">{r.files.length}</span>
            </button>
          ))}
        </div>
      )}
      {repo && (
        <div className="rv-body">
          <div className="rv-left">
            <div className="rv-head">
              <RepoSummary repo={repo} />
              {repo.commits.length > 0 && <Commits repo={repo} />}
            </div>
            <div className="rv-split">
              <div className="rv-files" aria-label="Changed files">
                {repo.files.length === 0 ? (
                  <p className="muted rv-none">No changes.</p>
                ) : (
                  tree.map((row) => {
                    if (hiddenBy(row, collapsed)) return null
                    const indent = { paddingLeft: 4 + row.depth * 10 }
                    if (row.kind === 'dir') {
                      const shut = collapsed.has(row.path)
                      return (
                        <button
                          key={'d:' + row.path}
                          type="button"
                          className="rv-dir"
                          style={indent}
                          aria-expanded={!shut}
                          onClick={() => toggleDir(row.path)}
                          title={row.path}
                        >
                          <Icon name="chev" size={12} className={shut ? 'rv-chev shut' : 'rv-chev'} />
                          <span className="rv-path">{row.name}</span>
                          <span className="muted">{row.count}</span>
                        </button>
                      )
                    }
                    const f = row.file
                    const k = fileKey(repo.rel, f.path)
                    return (
                      <div key={k} className="rv-frow">
                        <button type="button" className="rv-flink" style={indent} onClick={() => jump(repo.rel, f.path)} title={f.path}>
                          <span className={`rv-st st-${f.status}`}>{f.status}</span>
                          <span className="rv-path">{row.name}</span>
                          <Counts file={f} />
                        </button>
                        <label className="rv-viewed" title="Viewed">
                          <input
                            type="checkbox"
                            aria-label={`Viewed ${f.path}`}
                            checked={viewed[k] === true}
                            onChange={(e) => setViewed({ ...viewed, [k]: e.target.checked })}
                          />
                        </label>
                      </div>
                    )
                  })
                )}
              </div>
              <div className="rv-diffs">
                {repo.files.length === 0 ? (
                  <div className="rv-empty">
                    <b>No changes</b>
                    <span>
                      {repo.upstream
                        ? `Nothing unpushed on ${repo.branch}.`
                        : `${repo.branch} has nothing different from ${repo.base || 'its base'}.`}
                    </span>
                  </div>
                ) : (
                  ordered.map((f) => {
                    const k = fileKey(repo.rel, f.path)
                    return (
                      <div
                        key={k}
                        ref={(el) => {
                          if (el) fileRefs.current.set(k, el)
                          else fileRefs.current.delete(k)
                        }}
                      >
                        <FileDiff
                          repo={repo.rel}
                          file={f}
                          comments={comments.filter((c) => c.repo === repo.rel && c.path === f.path)}
                          onAdd={addComment}
                          onDelete={deleteComment}
                        />
                      </div>
                    )
                  })
                )}
              </div>
            </div>
          </div>
          <ReviewPanel
            cardKey={cardKey}
            comments={sorted}
            general={general}
            alive={alive}
            onGeneral={setGeneral}
            onDelete={deleteComment}
            onJump={jump}
            onSent={() => {
              setComments([])
              setGeneral('')
            }}
          />
        </div>
      )}
    </div>
  )
}

function RepoSummary({ repo }: { repo: ReviewRepo }) {
  return (
    <div className="rv-sum">
      <div className="rv-branch">
        <span className="chip mono" title={repo.branch}>
          <Icon name="branch" size={13} />
          <span>{repo.branch}</span>
        </span>
        <span className="muted">←</span>
        <span className="chip mono" title={repo.base}>
          <span>{repo.base || '—'}</span>
        </span>
      </div>
      <div className="rv-meta">
        <span title="Commits ahead / behind the base">
          {repo.ahead} ahead · {repo.behind} behind
        </span>
        {repo.upstream && <span title={repo.start}>unpushed against {repo.upstream}</span>}
        {repo.uncommitted && <span className="rv-badge">uncommitted changes</span>}
      </div>
      {repo.notes.map((n) => (
        <p key={n} className="rv-note">{n}</p>
      ))}
    </div>
  )
}

function Commits({ repo }: { repo: ReviewRepo }) {
  return (
    <details className="rv-commits">
      <summary>
        {repo.commits.length} commit{repo.commits.length === 1 ? '' : 's'}
      </summary>
      <ul>
        {repo.commits.map((c) => (
          <li key={c.sha}>
            <span className="mono muted">{c.sha.slice(0, 8)}</span>
            <span className="rv-subject">{c.subject}</span>
            <span className="muted">
              {c.author} · {c.date.slice(0, 10)}
            </span>
          </li>
        ))}
      </ul>
    </details>
  )
}

function ReviewPanel({ cardKey, comments, general, alive, onGeneral, onDelete, onJump, onSent }: {
  cardKey: string
  comments: LineComment[]
  general: string
  alive: boolean
  onGeneral: (s: string) => void
  onDelete: (id: string) => void
  onJump: (repo: string, path: string) => void
  onSent: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [sent, setSent] = useState(false)
  const empty = comments.length === 0 && !general.trim()

  const send = async () => {
    setBusy(true)
    setError(null)
    try {
      await api(`/api/cards/${encodeURIComponent(cardKey)}/review/send`, {
        method: 'POST',
        body: JSON.stringify({ message: buildMessage(cardKey, comments, general) }),
      })
      onSent()
      setSent(true)
    } catch (e) {
      setError(e instanceof ApiError && e.status === 409 ? 'Start or resume the session to send comments' : errText(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <aside className="rv-panel" aria-label="Review">
      <div className="rv-panel-h">
        Review
        <span className="muted">{comments.length}</span>
      </div>
      {comments.length === 0 ? (
        <p className="muted rv-hint">Click a line number to comment on that line.</p>
      ) : (
        <ul className="rv-clist">
          {comments.map((c) => (
            <li key={c.id}>
              <button type="button" className="rv-cloc mono" onClick={() => onJump(c.repo, c.path)} title="Show in diff">
                {commentLabel(c)}
              </button>
              <span className="rv-ctext">{c.text}</span>
              <button type="button" className="icon-btn" aria-label="Delete comment" title="Delete comment" onClick={() => onDelete(c.id)}>
                <Icon name="x" size={14} />
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="field">
        <label htmlFor={`rv-general-${cardKey}`}>General comment</label>
        <textarea
          id={`rv-general-${cardKey}`}
          className="textarea"
          value={general}
          onChange={(e) => {
            setSent(false)
            onGeneral(e.target.value)
          }}
        />
      </div>
      <div className="rv-send">
        <button className="btn primary" onClick={() => void send()} disabled={busy || empty || !alive}>
          {busy ? 'Sending…' : 'Send to Claude'}
        </button>
        {!alive ? (
          <span className="muted">Start or resume the session to send comments</span>
        ) : empty && !sent ? (
          <span className="muted">Add a comment first</span>
        ) : null}
      </div>
      {error && <p className="err" role="alert">{error}</p>}
      {sent && (
        <div className="rv-sent" role="status">
          <span>Sent to Claude</span>
          <a className="btn" href={cardHref(cardKey)}>
            <Icon name="term" size={14} />
            Open terminal
          </a>
        </div>
      )}
    </aside>
  )
}
