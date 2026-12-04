import { lazy, Suspense, useState } from 'react'
import { api, ApiError } from '../../api/client'
import { useSessionTail } from '../../api/queries'
import type { Session, SessionRow } from '../../api/types'
import { useApplySession } from '../../api/useApplySession'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Icon } from '../../components/Icon'
import { StatePill } from '../../components/StatePill'
import { permissionModeLabel } from '../../lib/permissionMode'
import { planHref, reviewHref } from '../../lib/route'
import { StartAgainDialog } from '../sessions/StartAgainDialog'
import { SessionTail } from './SessionTail'
import type { TermState } from './Terminal'

const Terminal = lazy(() => import('./Terminal').then((m) => ({ default: m.Terminal })))

export function TerminalPane({ cardKey, session, onExecute, inDrawer = false }: {
  cardKey: string
  session: Session | null
  onExecute?: () => void
  /** The card drawer's header already has Review and Open in Terminal. */
  inDrawer?: boolean
}) {
  const apply = useApplySession(cardKey)
  const [termState, setTermState] = useState<TermState>('connecting')
  const [gen, setGen] = useState(0)
  const [confirmStop, setConfirmStop] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [startAgain, setStartAgain] = useState(false)

  const done = session?.status === 'done'
  const tail = useSessionTail(session?.id ?? '', !!session && done)
  const neverStarted = tail.data?.started === false
  const tmuxName = `deck-${cardKey}`
  const modeLabel = permissionModeLabel(session?.permissionMode ?? '')

  // Claude sits at an empty prompt only after a Stop hook; any dialog would swallow the typed /exit.
  const idle = session?.status === 'waiting' && session.detail === 'Your turn'

  const run = async (action: 'stop' | 'resume') => {
    if (!session) return
    setBusy(true)
    setError(null)
    try {
      const row = await api<SessionRow>(`/api/sessions/${encodeURIComponent(session.id)}/${action}`, { method: 'POST' })
      apply(row)
      setConfirmStop(false)
      if (action === 'resume') setGen((g) => g + 1)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  // Stop ends an idle Claude cleanly with /exit; a busy one, or one that got busy meanwhile, is killed after a confirm.
  const stop = async () => {
    setError(null)
    if (!session || !idle) {
      setConfirmStop(true)
      return
    }
    setBusy(true)
    try {
      apply(await api<SessionRow>(`/api/sessions/${encodeURIComponent(session.id)}/end`, { method: 'POST' }))
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) setConfirmStop(true)
      else setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const [itermBusy, setItermBusy] = useState(false)
  const [itermError, setItermError] = useState<string | null>(null)
  const openITerm = async () => {
    setItermBusy(true)
    setItermError(null)
    try {
      await api(`/api/cards/${encodeURIComponent(cardKey)}/open-iterm`, { method: 'POST' })
    } catch (e) {
      setItermError(e instanceof Error ? e.message : String(e))
    } finally {
      setItermBusy(false)
    }
  }

  const empty = termState === 'nosession' || termState === 'lost'

  return (
    <div className="term-wrap">
      <div className="term-bar">
        {session && <StatePill status={session.status} />}
        <span className="mono" style={{ fontSize: 12 }}>{tmuxName}</span>
        {modeLabel && <span className="term-chip" title="Permission mode">{modeLabel}</span>}
        <span className="sp" />
        {itermError && <span className="err" title={itermError}>{itermError}</span>}
        {error && !confirmStop && !empty && <span className="err" title={error}>{error}</span>}
        {session?.hasPlan && (
          <a
            className={session.planPending && session.status === 'waiting' ? 'term-btn plan-due' : 'term-btn'}
            href={planHref(cardKey)}
            title="Read the plan and comment on it"
          >
            <Icon name="file" size={14} />
            Plan
          </a>
        )}
        {!inDrawer && (
          <a className="term-btn" href={reviewHref(cardKey)}>
            <Icon name="diff" size={14} />
            Review
          </a>
        )}
        {!inDrawer && termState === 'live' && (
          <button className="term-btn" onClick={openITerm} disabled={itermBusy}>
            <Icon name="iterm" size={14} />
            Open in iTerm
          </button>
        )}
        {session && !done && (
          <button
            className="term-btn"
            onClick={() => void stop()}
            disabled={busy}
            title={idle ? 'Claude exits cleanly with /exit; you can resume later' : 'Claude is busy or asking something: kills it after a confirm; you can resume later'}
          >
            <Icon name="stop" size={14} />
            {busy ? 'Stopping…' : 'Stop'}
          </button>
        )}
        {session && done && !neverStarted && (
          <button className="term-btn" onClick={() => run('resume')} disabled={busy}>
            <Icon name="play" size={14} />
            {busy ? 'Resuming…' : 'Resume'}
          </button>
        )}
        {session && done && !inDrawer && (
          <button className="term-btn" onClick={() => setStartAgain(true)} disabled={busy}>
            <Icon name="refresh" size={14} />
            Start again
          </button>
        )}
      </div>
      <div className="term-box">
        <Suspense fallback={null}>
          <Terminal
            key={`${gen}-${session?.id ?? 'none'}-${done ? 'done' : 'live'}`}
            cardKey={cardKey}
            status={session?.status ?? null}
            onState={setTermState}
          />
        </Suspense>
        {/* remain-on-exit keeps a dead pane after claude exits, so the socket can still attach to an ended session. */}
        {session && done && termState !== 'connecting' ? (
          <div className="term-empty term-ended">
            <SessionTail tail={tail.data} loading={tail.isPending} error={tail.error ? tail.error.message : null} />
            <div className="term-ended-actions">
              {error && !confirmStop && <span className="err">{error}</span>}
              {!neverStarted && (
                <button className="term-btn" onClick={() => run('resume')} disabled={busy}>
                  <Icon name="play" size={14} />
                  {busy ? 'Resuming…' : 'Resume'}
                </button>
              )}
              {!inDrawer && (
                <button className="term-btn" onClick={() => setStartAgain(true)} disabled={busy}>
                  <Icon name="refresh" size={14} />
                  Start again
                </button>
              )}
              {inDrawer && neverStarted && onExecute && (
                <button className="term-btn" onClick={onExecute}>
                  <Icon name="play" size={14} />
                  Execute
                </button>
              )}
            </div>
          </div>
        ) : empty && (
          <div className="term-empty">
            <b>{termState === 'lost' ? 'Connection lost' : 'No live session'}</b>
            <span>
              {termState === 'lost'
                ? 'The terminal stopped answering after several tries.'
                : `tmux has no session named ${tmuxName}.`}
            </span>
            {error && !confirmStop && <span className="err">{error}</span>}
            {termState === 'lost' ? (
              <button className="term-btn" onClick={() => setGen((g) => g + 1)}>Reconnect</button>
            ) : session ? (
              <button className="term-btn" onClick={() => run('resume')} disabled={busy}>
                <Icon name="play" size={14} />
                {busy ? 'Resuming…' : 'Resume'}
              </button>
            ) : onExecute && (
              <button className="term-btn" onClick={onExecute}>
                <Icon name="play" size={14} />
                Execute
              </button>
            )}
          </div>
        )}
      </div>
      {startAgain && (
        <StartAgainDialog
          cardKey={cardKey}
          chat={cardKey.startsWith('CHAT-')}
          onClose={() => setStartAgain(false)}
          onStarted={() => setGen((g) => g + 1)}
        />
      )}
      {confirmStop && session && (
        <ConfirmDialog
          title={`Stop ${cardKey}?`}
          confirmLabel="Stop session"
          busy={busy}
          error={error}
          onConfirm={() => run('stop')}
          onCancel={() => setConfirmStop(false)}
        >
          This kills the tmux session <span className="mono">{tmuxName}</span> and Claude stops right away. You can
          resume the conversation later.
        </ConfirmDialog>
      )}
    </div>
  )
}
