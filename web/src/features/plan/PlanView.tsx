import { createContext, createElement, useContext, useEffect, useMemo, useRef, useState, type AnchorHTMLAttributes, type HTMLAttributes } from 'react'
import Markdown, { type Components, type ExtraProps } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { ApiError, api, errorLines } from '../../api/client'
import { usePlan } from '../../api/queries'
import type { PlanDoc } from '../../api/types'
import { Icon } from '../../components/Icon'
import { cardHref, sessionHref } from '../../lib/route'
import { relAge } from '../../lib/time'
import { ErrorBanner } from '../board/ErrorBanner'
import { useStored } from '../review/store'
import { buildPlanMessage, newComment, planHash, quoteOf, type PlanComment } from './plan'

export function PlanView({ cardKey }: { cardKey: string }) {
  const plan = usePlan(cardKey)
  const doc = plan.data
  const local = doc && doc.kind !== 'ticket'
  const back = local ? sessionHref(cardKey) : cardHref(cardKey)
  const missing = plan.error instanceof ApiError && plan.error.status === 404

  return (
    <div className="rv">
      <div className="bar">
        <a className="btn" href={back}>
          <Icon name="back" size={14} />
          {local ? 'Back to session' : 'Back to card'}
        </a>
        <h1 className="rv-title">
          {cardKey}
          {doc?.summary && <span className="sub">{doc.summary}</span>}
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

interface Target {
  at: string
  line: number
  quote: string
}

interface PlanCtxValue {
  comments: PlanComment[]
  open: Target | null
  start: (t: Target) => void
  cancel: () => void
  add: (text: string) => void
  remove: (id: string) => void
}

const PlanCtx = createContext<PlanCtxValue | null>(null)

type HastNode = NonNullable<ExtraProps['node']>
type HastChild = HastNode['children'][number]

const textOf = (n: HastNode | HastChild): string =>
  n.type === 'text' ? n.value : 'children' in n ? n.children.map(textOf).join('') : ''

function targetOf(node: HastNode | undefined): Target | null {
  const p = node?.position?.start
  return node && p ? { at: `${p.line}:${p.column}`, line: p.line, quote: textOf(node) } : null
}

type BlockTag = 'p' | 'h1' | 'h2' | 'h3' | 'h4' | 'h5' | 'h6' | 'li' | 'pre' | 'table'
const blockTags: BlockTag[] = ['p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'li', 'pre', 'table']

/** A markdown block that carries its source position, a + button, and the comments anchored to it. */
function blockOf(tag: BlockTag) {
  const Block = ({ node, children, className, ...rest }: HTMLAttributes<HTMLElement> & ExtraProps) => {
    const ctx = useContext(PlanCtx)
    const t = targetOf(node)
    if (!ctx || !t) return createElement(tag, { className, ...rest }, children)
    const mine = ctx.comments.filter((c) => c.at === t.at)
    const editing = ctx.open && ctx.open.at === t.at ? ctx.open : null
    const cls = ['pl-block', mine.length > 0 && 'has-cm', className].filter(Boolean).join(' ')
    const plus = (
      <button type="button" className="pl-add" aria-label="Comment on this block" title="Comment on this block" onClick={() => ctx.start(t)}>
        <Icon name="plus" size={12} />
      </button>
    )
    const after = (mine.length > 0 || editing) && (
      <div className="pl-cms">
        {mine.map((c) => (
          <div className="cm" key={c.id}>
            <span className="cm-text">{c.text}</span>
            <button type="button" className="icon-btn" aria-label="Delete comment" title="Delete comment" onClick={() => ctx.remove(c.id)}>
              <Icon name="x" size={14} />
            </button>
          </div>
        ))}
        {editing && <CommentForm key={editing.quote} target={editing} onAdd={ctx.add} onCancel={ctx.cancel} />}
      </div>
    )
    const anchor = { 'data-at': t.at, 'data-line': t.line }
    if (tag === 'table') {
      return (
        <div className={cls} {...anchor}>
          {plus}
          <table className={className} {...rest}>{children}</table>
          {after}
        </div>
      )
    }
    if (tag === 'li') {
      return (
        <li className={cls} {...anchor} {...rest}>
          {plus}
          {children}
          {after}
        </li>
      )
    }
    return (
      <>
        {createElement(tag, { className: cls, ...anchor, ...rest }, plus, children)}
        {after}
      </>
    )
  }
  return Block
}

const components = {
  ...Object.fromEntries(blockTags.map((t) => [t, blockOf(t)])),
  a: ({ href, children }: AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a href={href} target="_blank" rel="noreferrer">
      {children}
    </a>
  ),
} as Components

const remarkPlugins = [remarkGfm]

function CommentForm({ target, onAdd, onCancel }: { target: Target; onAdd: (text: string) => void; onCancel: () => void }) {
  const [draft, setDraft] = useState('')
  const save = () => {
    if (draft.trim()) onAdd(draft.trim())
  }
  return (
    <form
      className="cm-form"
      onSubmit={(e) => {
        e.preventDefault()
        save()
      }}
    >
      <div className="cm-quote">{quoteOf(target.quote)}</div>
      <textarea
        className="textarea"
        aria-label="Comment"
        placeholder="Comment"
        value={draft}
        autoFocus
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
            e.preventDefault()
            save()
          }
          if (e.key === 'Escape') onCancel()
        }}
      />
      <div className="cm-actions">
        <button type="button" className="btn" onClick={onCancel}>Cancel</button>
        <button type="submit" className="btn primary" disabled={!draft.trim()}>Add comment</button>
      </div>
    </form>
  )
}

function PlanBody({ cardKey, doc, back }: { cardKey: string; doc: PlanDoc; back: string }) {
  const hash = planHash(doc.plan)
  const [comments, setComments] = useStored<PlanComment[]>(`deck.plan.${cardKey}.${hash}.comments`, [])
  const [general, setGeneral] = useStored<string>(`deck.plan.${cardKey}.${hash}.general`, '')
  const [open, setOpen] = useState<Target | null>(null)
  const [pick, setPick] = useState<(Target & { top: number; left: number }) | null>(null)
  const docRef = useRef<HTMLDivElement>(null)
  // Parsed once per plan; blocks read comments through the context.
  const rendered = useMemo(() => <Markdown remarkPlugins={remarkPlugins} components={components}>{doc.plan}</Markdown>, [doc.plan])

  const remove = (id: string) => setComments(comments.filter((c) => c.id !== id))
  const ctx: PlanCtxValue = {
    comments,
    open,
    start: (t) => {
      setOpen(t)
      setPick(null)
    },
    cancel: () => setOpen(null),
    add: (text) => {
      if (!open) return
      setComments([...comments, newComment(open.line, open.at, open.quote, text)])
      setOpen(null)
    },
    remove,
  }

  useEffect(() => {
    const onChange = () => {
      if (document.getSelection()?.isCollapsed !== false) setPick(null)
    }
    document.addEventListener('selectionchange', onChange)
    return () => document.removeEventListener('selectionchange', onChange)
  }, [])

  // A text selection in the plan offers a Comment button anchored to the block where it starts.
  const onSelect = () => {
    const sel = document.getSelection()
    const docEl = docRef.current
    if (!sel || sel.isCollapsed || sel.rangeCount === 0 || !docEl) return
    const quote = sel.toString().trim()
    const range = sel.getRangeAt(0)
    const from = range.startContainer instanceof Element ? range.startContainer : range.startContainer.parentElement
    const blockEl = from?.closest<HTMLElement>('.pl-md [data-at]')
    if (!quote || !blockEl || !docEl.contains(blockEl) || from?.closest('.pl-cms')) return
    const r = range.getBoundingClientRect()
    const d = docEl.getBoundingClientRect()
    setPick({
      at: blockEl.dataset.at ?? '',
      line: Number(blockEl.dataset.line),
      quote,
      top: Math.max(0, r.top - d.top + docEl.scrollTop - 34),
      left: Math.max(0, r.left - d.left + docEl.scrollLeft),
    })
  }

  return (
    <div className="rv-body">
      <div className="pl-doc" ref={docRef} onMouseUp={onSelect} onKeyUp={onSelect}>
        <p className="muted pl-meta">Submitted {relAge(doc.at)} ago · select text, or use + beside a block, to comment</p>
        <PlanCtx.Provider value={ctx}>
          <div className="pl-md">{rendered}</div>
        </PlanCtx.Provider>
        {pick && (
          <button
            type="button"
            className="btn pl-pick"
            style={{ top: pick.top, left: pick.left }}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              ctx.start(pick)
              document.getSelection()?.removeAllRanges()
            }}
          >
            <Icon name="chat" size={14} />
            Comment
          </button>
        )}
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
        <p className="muted rv-hint">Select text in the plan, or use + beside a block, to comment on it.</p>
      ) : (
        <ul className="rv-clist">
          {sorted.map((c) => (
            <li key={c.id}>
              <button
                type="button"
                className="rv-cloc"
                title="Show in the plan"
                onClick={() => document.querySelector(`.pl-md [data-at="${c.at ?? ''}"]`)?.scrollIntoView({ block: 'center', behavior: 'smooth' })}
              >
                {quoteOf(c.quote)}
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
