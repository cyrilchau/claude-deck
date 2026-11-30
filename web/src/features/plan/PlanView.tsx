import { Fragment, useState } from 'react'
import { ApiError, api, errorLines } from '../../api/client'
import { usePlan } from '../../api/queries'
import type { PlanDoc } from '../../api/types'
import { Icon } from '../../components/Icon'
import { cardHref, sessionHref } from '../../lib/route'
import { relAge } from '../../lib/time'
import { ErrorBanner } from '../board/ErrorBanner'
import { useStored } from '../review/store'
import { buildPlanMessage, newComment, planHash, planLines, type PlanComment, type PlanLine } from './plan'

export function PlanView({ cardKey }: { cardKey: string }) {
  const plan = usePlan(cardKey)
  const doc = plan.data
  const back = doc?.kind === 'chat' ? sessionHref(cardKey) : cardHref(cardKey)
  const missing = plan.error instanceof ApiError && plan.error.status === 404

  return (
    <div className="rv">
      <div className="bar">
        <a className="btn" href={back}>
          <Icon name="back" size={14} />
          {doc?.kind === 'chat' ? 'Back to chat' : 'Back to card'}
        </a>
        <h1 className="rv-title">
          {cardKey}
          {doc?.summary && <span>{doc.summary}</span>}
        </h1>
        {doc && (
          <span className={doc.pending ? 'rv-badge pl-waiting' : 'rv-badge'}>
            {doc.pending ? 'Waiting for your approval' : 'Not waiting'}
          </span>
        )}
        <span className="sp" />
        <button className="btn" onClick={() => plan.refetch()} disabled={plan.isFetching}>
          <Icon name="refresh" size={14} />
          {plan.isFetching ? 'Refreshing…' : 'Refresh'}
        </button>
      </div>
      {plan.error && !missing && (
        <div className="rv-pad">
          <ErrorBanner message={plan.error.message} onRetry={() => plan.refetch()} />
        </div>
      )}
      {plan.isPending && (
        <div className="rv-pad" aria-busy="true">
          <span className="skel" style={{ width: '40%', marginBottom: 10 }} />
          <span className="skel" style={{ width: '70%', marginBottom: 10 }} />
          <span className="skel" style={{ width: '55%' }} />
        </div>
      )}
      {missing && (
        <div className="rv-empty">
          <b>No plan yet</b>
          <span>When Claude in plan mode asks you to approve a plan, it shows up here.</span>
          <a className="btn" href={back}>Back</a>
        </div>
      )}
      {doc && <PlanBody key={planHash(doc.plan)} cardKey={cardKey} doc={doc} back={back} />}
    </div>
  )
}

function PlanBody({ cardKey, doc, back }: { cardKey: string; doc: PlanDoc; back: string }) {
  const hash = planHash(doc.plan)
  const [comments, setComments] = useStored<PlanComment[]>(`deck.plan.${cardKey}.${hash}.comments`, [])
  const [general, setGeneral] = useStored<string>(`deck.plan.${cardKey}.${hash}.general`, '')
  const [open, setOpen] = useState<number | null>(null)
  const [draft, setDraft] = useState('')
  const lines = planLines(doc.plan)

  const start = (n: number) => {
    setOpen(n)
    setDraft('')
  }
  const save = (line: PlanLine) => {
    if (!draft.trim()) return
    setComments([...comments, newComment(line, draft.trim())])
    setOpen(null)
  }
  const remove = (id: string) => setComments(comments.filter((c) => c.id !== id))

  return (
    <div className="rv-body">
      <div className="pl-doc">
        <p className="muted pl-meta">Submitted {relAge(doc.at)} ago · click a line number to comment on it</p>
        <table className="pl-lines">
          <colgroup>
            <col className="c-ln" />
            <col />
          </colgroup>
          <tbody>
            {lines.map((l) => {
              const here = comments.filter((c) => c.line === l.n)
              const title = `Comment on line ${l.n}`
              return (
                <Fragment key={l.n}>
                  <tr className={`pl-${l.kind}`}>
                    <td className="ln">
                      {l.kind !== 'blank' && (
                        <button type="button" title={title} onClick={() => start(l.n)}>
                          {l.n}
                        </button>
                      )}
                    </td>
                    <td className="pl-text">{l.text || ' '}</td>
                  </tr>
                  {here.map((c) => (
                    <tr key={c.id} className="cm-row">
                      <td />
                      <td>
                        <div className="cm">
                          <span className="cm-text">{c.text}</span>
                          <button type="button" className="icon-btn" aria-label="Delete comment" title="Delete comment" onClick={() => remove(c.id)}>
                            <Icon name="x" size={14} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  ))}
                  {open === l.n && (
                    <tr className="cm-row">
                      <td />
                      <td>
                        <form
                          className="cm-form"
                          onSubmit={(e) => {
                            e.preventDefault()
                            save(l)
                          }}
                        >
                          <textarea
                            className="textarea"
                            aria-label={title}
                            placeholder={title}
                            value={draft}
                            autoFocus
                            onChange={(e) => setDraft(e.target.value)}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
                                e.preventDefault()
                                save(l)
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
      </div>
      <PlanPanel
        cardKey={cardKey}
        doc={doc}
        back={back}
        comments={comments}
        general={general}
        onGeneral={setGeneral}
        onDelete={remove}
        onSent={() => {
          setComments([])
          setGeneral('')
        }}
      />
    </div>
  )
}

function PlanPanel({ cardKey, doc, back, comments, general, onGeneral, onDelete, onSent }: {
  cardKey: string
  doc: PlanDoc
  back: string
  comments: PlanComment[]
  general: string
  onGeneral: (s: string) => void
  onDelete: (id: string) => void
  onSent: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [sent, setSent] = useState(false)
  const sorted = [...comments].sort((a, b) => a.line - b.line)
  const empty = comments.length === 0 && !general.trim()

  const send = async () => {
    setBusy(true)
    setError(null)
    try {
      await api(`/api/cards/${encodeURIComponent(cardKey)}/plan/feedback`, {
        method: 'POST',
        body: JSON.stringify({ message: buildPlanMessage(comments, general) }),
      })
      onSent()
      setSent(true)
    } catch (e) {
      setError(errorLines(e).join(' · '))
    } finally {
      setBusy(false)
    }
  }

  return (
    <aside className="rv-panel" aria-label="Plan feedback">
      <div className="rv-panel-h">
        Feedback
        <span className="muted">{comments.length}</span>
      </div>
      {sorted.length === 0 ? (
        <p className="muted rv-hint">Click a line number to comment on that line.</p>
      ) : (
        <ul className="rv-clist">
          {sorted.map((c) => (
            <li key={c.id}>
              <span className="rv-cloc mono">line {c.line}</span>
              <span className="rv-ctext">{c.text}</span>
              <button type="button" className="icon-btn" aria-label="Delete comment" title="Delete comment" onClick={() => onDelete(c.id)}>
                <Icon name="x" size={14} />
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="field">
        <label htmlFor={`pl-general-${cardKey}`}>General comment</label>
        <textarea
          id={`pl-general-${cardKey}`}
          className="textarea"
          value={general}
          onChange={(e) => {
            setSent(false)
            onGeneral(e.target.value)
          }}
        />
      </div>
      <div className="rv-send">
        <button className="btn primary" onClick={() => void send()} disabled={busy || empty || !doc.pending}>
          {busy ? 'Sending…' : 'Send feedback'}
        </button>
        {!doc.pending ? (
          <span className="muted">Claude isn't waiting on this plan</span>
        ) : empty && !sent ? (
          <span className="muted">Add a comment first</span>
        ) : null}
      </div>
      <p className="muted pl-note">
        Sending closes the approval prompt and Claude keeps planning with your feedback. To approve, answer the prompt in the terminal.
      </p>
      {error && <p className="err" role="alert">{error}</p>}
      {sent && (
        <div className="rv-sent" role="status">
          <span>Sent to Claude</span>
          <a className="btn" href={back}>
            <Icon name="term" size={14} />
            Open terminal
          </a>
        </div>
      )}
    </aside>
  )
}
