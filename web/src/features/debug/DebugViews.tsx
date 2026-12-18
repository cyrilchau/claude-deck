import { useState, type AnchorHTMLAttributes } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import Markdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { ApiError, api } from '../../api/client'
import { useDebugReport, usePattern, usePatterns } from '../../api/queries'
import type { DebugPattern } from '../../api/types'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Icon } from '../../components/Icon'
import { Tag } from '../../components/Tag'
import { patternsHref, sessionHref, usePatternRoute } from '../../lib/route'
import { relAge } from '../../lib/time'
import { ErrorBanner } from '../board/ErrorBanner'

const components = {
  a: ({ href, children }: AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a href={href} target="_blank" rel="noreferrer">
      {children}
    </a>
  ),
} as Components

function Md({ text }: { text: string }) {
  return (
    <div className="pl-md dbg-md">
      <Markdown remarkPlugins={[remarkGfm]} components={components}>
        {text}
      </Markdown>
    </div>
  )
}

/** Drops a leading --- frontmatter block; the page shows those fields itself. */
function body(doc: string) {
  const m = /^---\r?\n[\s\S]*?\r?\n---\r?\n?/.exec(doc)
  return m ? doc.slice(m[0].length) : doc
}

export function ReportView({ cardKey }: { cardKey: string }) {
  const report = useDebugReport(cardKey)
  const r = report.data
  return (
    <div className="rv">
      <div className="bar">
        <a className="btn" href={sessionHref(cardKey)}>
          <Icon name="back" size={14} />
          Back to session
        </a>
        <h1 className="rv-title">
          {cardKey}
          <span className="sub">Report</span>
        </h1>
        <span className="sp" />
        <a className="btn" href={patternsHref()}>Patterns</a>
        <button className="btn" onClick={() => report.refetch()} disabled={report.isFetching}>
          <Icon name="refresh" size={14} />
          {report.isFetching ? 'Refreshing…' : 'Refresh'}
        </button>
      </div>
      {report.error && (
        <div className="rv-pad">
          <ErrorBanner message={report.error.message} onRetry={() => report.refetch()} />
        </div>
      )}
      {r && !r.exists && (
        <div className="rv-empty">
          <b>No report yet</b>
          <span>Claude writes it at the end of the debug session.</span>
          <span className="mono muted">{r.path}</span>
        </div>
      )}
      {r?.exists && (
        <div className="pl-doc">
          <p className="muted pl-meta">
            Written {r.modifiedAt ? `${relAge(r.modifiedAt)} ago` : ''} · <span className="mono">{r.path}</span>
          </p>
          <Md text={r.markdown} />
        </div>
      )}
    </div>
  )
}

const matches = (p: DebugPattern, q: string) =>
  !q ||
  [p.title, p.slug, p.cluster, ...(p.services ?? []), ...(p.symptoms ?? [])].some((s) => s.toLowerCase().includes(q.toLowerCase()))

export function PatternsView() {
  const list = usePatterns()
  const sel = usePatternRoute()
  const [query, setQuery] = useState('')
  const [cluster, setCluster] = useState('')
  const patterns = (list.data?.patterns ?? []).filter((p) => (!cluster || p.cluster === cluster) && matches(p, query))
  return (
    <div className="rv">
      <div className="bar">
        <h1 className="rv-title">
          Debug patterns<span>{list.data?.patterns.length ?? ''}</span>
        </h1>
        <span className="sp" />
        <button className="btn" onClick={() => list.refetch()} disabled={list.isFetching}>
          <Icon name="refresh" size={14} />
          {list.isFetching ? 'Refreshing…' : 'Refresh'}
        </button>
      </div>
      {list.error && (
        <div className="rv-pad">
          <ErrorBanner message={list.error.message} onRetry={() => list.refetch()} />
        </div>
      )}
      <div className="rv-split">
        <div className="rv-files dbg-list">
          <div className="dbg-filter">
            <input className="input" placeholder="Search symptoms, services" value={query} onChange={(e) => setQuery(e.target.value)} />
            <select className="input" aria-label="Cluster" value={cluster} onChange={(e) => setCluster(e.target.value)}>
              <option value="">All clusters</option>
              {(list.data?.clusters ?? []).map((c) => (
                <option key={c} value={c}>{c}</option>
              ))}
            </select>
          </div>
          {list.data && patterns.length === 0 && (
            <p className="muted rv-none">
              {list.data.patterns.length === 0 ? 'No patterns yet. Claude proposes one at the end of a debug session.' : 'No match.'}
            </p>
          )}
          {patterns.map((p) => (
            <a
              key={`${p.cluster}/${p.slug}`}
              className={`dbg-item${sel?.cluster === p.cluster && sel.slug === p.slug ? ' on' : ''}`}
              href={patternsHref(p.cluster, p.slug)}
            >
              <span className="t">{p.title || p.slug}</span>
              <span className="chat-tags">
                <Tag>{p.cluster}</Tag>
                {(p.services ?? []).map((s) => (
                  <Tag key={s}>{s}</Tag>
                ))}
              </span>
              {p.symptoms && p.symptoms.length > 0 && <span className="muted s">{p.symptoms.join(' · ')}</span>}
            </a>
          ))}
        </div>
        {sel ? (
          <PatternDetail key={`${sel.cluster}/${sel.slug}`} cluster={sel.cluster} slug={sel.slug} />
        ) : (
          <div className="rv-empty">
            <b>Pick a pattern</b>
          </div>
        )}
      </div>
    </div>
  )
}

function PatternDetail({ cluster, slug }: { cluster: string; slug: string }) {
  const qc = useQueryClient()
  const pat = usePattern(cluster, slug)
  const [draft, setDraft] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const path = `/api/debug/patterns/${encodeURIComponent(cluster)}/${encodeURIComponent(slug)}`

  const save = async () => {
    if (draft === null) return
    setBusy(true)
    setError(null)
    try {
      await api(path, { method: 'PUT', body: JSON.stringify({ markdown: draft }) })
      await Promise.all([qc.invalidateQueries({ queryKey: ['patterns'] }), qc.invalidateQueries({ queryKey: ['pattern', cluster, slug] })])
      setDraft(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }
  const remove = async () => {
    setBusy(true)
    setError(null)
    try {
      await api(path, { method: 'DELETE' })
      await qc.invalidateQueries({ queryKey: ['patterns'] })
      window.location.hash = patternsHref().slice(1)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setBusy(false)
    }
  }

  if (pat.error) {
    const missing = pat.error instanceof ApiError && pat.error.status === 404
    return <div className="rv-empty"><b>{missing ? 'Pattern not found' : pat.error.message}</b></div>
  }
  if (!pat.data) return <div className="rv-pad" aria-busy="true"><span className="skel" style={{ width: '50%' }} /></div>
  const p = pat.data.pattern
  return (
    <div className="pl-doc">
      <div className="dbg-head">
        <div>
          <h2>{p.title || slug}</h2>
          <p className="muted">
            {cluster}/{slug}.md
            {p.firstSeen && ` · first seen ${p.firstSeen}`}
            {p.lastSeen && ` · last seen ${p.lastSeen}`}
            {p.seenIn && p.seenIn.length > 0 && ' · '}
            {(p.seenIn ?? []).map((k, i) => (
              <span key={k}>
                {i > 0 && ', '}
                <a href={sessionHref(k)}>{k}</a>
              </span>
            ))}
          </p>
        </div>
        <span className="sp" />
        {draft === null ? (
          <>
            <button className="btn" onClick={() => setDraft(pat.data.markdown)}>Edit</button>
            <button className="btn" onClick={() => setConfirmDelete(true)}>Delete</button>
          </>
        ) : (
          <>
            <button className="btn" onClick={() => setDraft(null)} disabled={busy}>Cancel</button>
            <button className="btn primary" onClick={() => void save()} disabled={busy || !draft.trim()}>
              {busy ? 'Saving…' : 'Save'}
            </button>
          </>
        )}
      </div>
      {error && !confirmDelete && <p className="err">{error}</p>}
      {draft === null ? (
        <Md text={body(pat.data.markdown)} />
      ) : (
        <textarea className="textarea mono dbg-edit" aria-label="Pattern markdown" value={draft} onChange={(e) => setDraft(e.target.value)} />
      )}
      {confirmDelete && (
        <ConfirmDialog
          title={`Delete ${slug}?`}
          confirmLabel="Delete"
          busy={busy}
          error={error}
          onConfirm={() => void remove()}
          onCancel={() => setConfirmDelete(false)}
        >
          The pattern file is removed and INDEX.md is rewritten; later debug sessions no longer see it.
        </ConfirmDialog>
      )}
    </div>
  )
}
