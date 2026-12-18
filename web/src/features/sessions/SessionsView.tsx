import { Fragment, useEffect, useState, type MouseEvent, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { LayoutGroup } from 'motion/react'
import * as m from 'motion/react-m'
import { api } from '../../api/client'
import { useConfig, useSessions } from '../../api/queries'
import type { SessionRow } from '../../api/types'
import { useApplySession } from '../../api/useApplySession'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Icon } from '../../components/Icon'
import { StateMark, type StateCls } from '../../components/StatePill'
import { Tag } from '../../components/Tag'
import { selectSession, sessionsHref, useSessionRoute, useWorkspaceRoute } from '../../lib/route'
import { relAge } from '../../lib/time'
import { workspaceColor } from '../../lib/workspace'
import { NewChatDialog } from '../chat/NewChatDialog'
import { NewDebugDialog } from '../debug/NewDebugDialog'
import { TerminalPane } from '../terminal/TerminalPane'
import { DeleteSessionsDialog } from './DeleteSessionsDialog'
import { StartAgainDialog } from './StartAgainDialog'

type Mode = 'tabs' | 'grid'

const activity = (s: SessionRow) => Date.parse(s.lastEventAt || s.startedAt) || 0

/** One row per card: the card's tmux session belongs to its most recently active session. */
function latestPerCard(list: SessionRow[]): SessionRow[] {
  const byCard = new Map<string, SessionRow>()
  for (const s of list) {
    const cur = byCard.get(s.cardKey)
    if (!cur || activity(s) > activity(cur)) byCard.set(s.cardKey, s)
  }
  return [...byCard.values()].sort((a, b) => b.startedAt.localeCompare(a.startedAt))
}

const label = (s: SessionRow) => (s.kind !== 'ticket' ? s.summary || s.cardKey : s.cardKey)

const dot = (s: SessionRow) => (s.status === 'waiting' ? 'var(--waiting-dot)' : 'var(--running)')

function stateLine(s: SessionRow): { cls: StateCls; text: string } {
  switch (s.status) {
    case 'waiting':
      return { cls: 'waiting', text: `${s.detail || 'Waiting'} · ${relAge(s.lastEventAt || s.startedAt)}` }
    case 'done':
      return { cls: 'done', text: `Ended ${relAge(s.endedAt || s.lastEventAt)} ago` }
    default:
      return { cls: 'running', text: `${s.status === 'starting' ? 'Starting' : 'Running'} ${relAge(s.startedAt)}` }
  }
}

function ChatName({ s, onDone }: { s: SessionRow; onDone: () => void }) {
  const qc = useQueryClient()
  const [name, setName] = useState(s.summary)
  const [error, setError] = useState<string | null>(null)
  const save = async () => {
    const next = name.trim()
    if (!next || next === s.summary) return onDone()
    try {
      await api(`/api/chats/${encodeURIComponent(s.cardKey)}`, { method: 'PATCH', body: JSON.stringify({ name: next }) })
      await qc.invalidateQueries({ queryKey: ['sessions'] })
      onDone()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }
  return (
    <>
      <input
        className="input t-edit"
        aria-label="Chat name"
        value={name}
        maxLength={255}
        autoFocus
        onFocus={(e) => e.target.select()}
        onClick={(e) => e.stopPropagation()}
        onChange={(e) => setName(e.target.value)}
        onBlur={() => void save()}
        onKeyDown={(e) => {
          e.stopPropagation()
          if (e.key === 'Enter') void save()
          else if (e.key === 'Escape') onDone()
        }}
      />
      {error && <div className="err">{error}</div>}
    </>
  )
}

function Row({ s, on, showWorkspace, onSelect }: {
  s: SessionRow
  on: boolean
  showWorkspace: boolean
  onSelect: () => void
}) {
  const qc = useQueryClient()
  const apply = useApplySession(s.cardKey)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [renaming, setRenaming] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)
  const [startAgain, setStartAgain] = useState(false)
  const chat = s.kind !== 'ticket'
  const line = stateLine(s)
  const resume = async (e: MouseEvent) => {
    e.stopPropagation()
    onSelect()
    setBusy(true)
    setError(null)
    try {
      apply(await api<SessionRow>(`/api/sessions/${encodeURIComponent(s.id)}/resume`, { method: 'POST' }))
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }
  const acts: ReactNode[] = []
  if (s.status === 'done') {
    acts.push(
      <button className="link" onClick={resume} disabled={busy}>{busy ? 'Resuming…' : 'Resume'}</button>,
      <button
        className="link"
        onClick={(e) => {
          e.stopPropagation()
          onSelect()
          setStartAgain(true)
        }}
      >
        Start again
      </button>,
    )
  }
  if (chat && !renaming) {
    acts.push(
      <button
        className="link"
        onClick={(e) => {
          e.stopPropagation()
          setRenaming(true)
        }}
      >
        Rename
      </button>,
    )
  }
  if (!renaming) {
    acts.push(
      <button
        className="link"
        onClick={(e) => {
          e.stopPropagation()
          setDeleteError(null)
          setConfirmDelete(true)
        }}
      >
        Delete
      </button>,
    )
  }
  const remove = async () => {
    setDeleting(true)
    setDeleteError(null)
    try {
      await api(`/api/chats/${encodeURIComponent(s.cardKey)}`, { method: 'DELETE' })
      setConfirmDelete(false)
      await qc.invalidateQueries({ queryKey: ['sessions'] })
    } catch (err) {
      setDeleteError(err instanceof Error ? err.message : String(err))
    } finally {
      setDeleting(false)
    }
  }
  return (
    <m.div
      className={`sess-item${on ? ' on' : ''}`}
      data-state={s.status}
      layout="position"
      layoutId={`sess-${s.cardKey}`}
      transition={{ layout: { type: 'spring', stiffness: 380, damping: 32 } }}
      role="button"
      tabIndex={0}
      onClick={onSelect}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault()
          onSelect()
        }
      }}
    >
      {chat ? (
        <span className="chat-tags">
          {s.kind === 'debug' ? (
            <>
              <Tag>
                <Icon name="bug" size={12} />
                Debug
              </Tag>
              {s.debugEnv && <span className={s.debugEnv === 'prod' ? 'tag prod' : 'tag'}>{s.debugEnv}</span>}
            </>
          ) : (
            <Tag>
              <Icon name="chat" size={12} />
              Chat
            </Tag>
          )}
          {showWorkspace && s.workspaceId && <Tag>{s.workspaceId}</Tag>}
        </span>
      ) : (
        <span className="key">{s.cardKey}</span>
      )}
      {renaming ? (
        <ChatName s={s} onDone={() => setRenaming(false)} />
      ) : (
        <div className="t">{s.summary || s.cardKey}</div>
      )}
      <div className={`s ${line.cls}`} title={s.detail || undefined}>
        <StateMark cls={line.cls} />
        <span className="txt">{line.text}</span>
      </div>
      {acts.length > 0 && (
        <div className="s acts">
          {acts.map((a, i) => (
            <Fragment key={i}>
              {i > 0 && ' · '}
              {a}
            </Fragment>
          ))}
        </div>
      )}
      {error && <div className="err">{error}</div>}
      {startAgain && (
        <span onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
          <StartAgainDialog cardKey={s.cardKey} chat={chat} onClose={() => setStartAgain(false)} />
        </span>
      )}
      {confirmDelete && (
        <span onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
          {chat ? (
            <ConfirmDialog
              title="Delete chat?"
              confirmLabel="Delete chat"
              busy={deleting}
              error={deleteError}
              onConfirm={() => void remove()}
              onCancel={() => setConfirmDelete(false)}
            >
              {s.status !== 'done' && 'The running chat is stopped first. '}
              Delete chat <b>{s.summary || s.cardKey}</b>? The conversation transcript stays in Claude&apos;s history.
            </ConfirmDialog>
          ) : (
            <DeleteSessionsDialog cardKey={s.cardKey} live={s.status !== 'done'} onClose={() => setConfirmDelete(false)} />
          )}
        </span>
      )}
    </m.div>
  )
}

function Group({ title, tone, rows, current, showWorkspace, onSelect }: {
  title: string
  tone: StateCls
  rows: SessionRow[]
  current: SessionRow | null
  showWorkspace: boolean
  onSelect: (key: string) => void
}) {
  if (rows.length === 0) return null
  return (
    <>
      <div className={`sess-group tone-${tone}`}>{title}</div>
      {rows.map((s) => (
        <Row
          key={s.cardKey}
          s={s}
          on={current?.cardKey === s.cardKey}
          showWorkspace={showWorkspace}
          onSelect={() => onSelect(s.cardKey)}
        />
      ))}
    </>
  )
}

export function SessionsView() {
  const sessions = useSessions()
  const cfg = useConfig().data
  const ws = useWorkspaceRoute()
  const wsId = ws?.id ?? null
  const sessionKey = useSessionRoute()
  const selected = ws ? ws.key : sessionKey
  const setSelected = (key: string) => selectSession(key, wsId)
  const [mode, setMode] = useState<Mode>('tabs')
  const [newChat, setNewChat] = useState(false)
  const [newDebug, setNewDebug] = useState(false)
  const debugOn = (cfg?.debug.services.length ?? 0) > 0

  const rows = latestPerCard(sessions.data ?? []).filter((s) => !wsId || s.workspaceId === wsId)
  const waiting = rows.filter((s) => s.status === 'waiting')
  const running = rows.filter((s) => s.status === 'starting' || s.status === 'running')
  const ended = rows.filter((s) => s.status === 'done')
  const live = [...waiting, ...running]
  const current = rows.find((s) => s.cardKey === selected) ?? live[0] ?? ended[0] ?? null
  const single = mode === 'tabs' || current?.status === 'done'
  const currentKey = current?.cardKey
  // Pin the fallback pick, or answering it moves it out of "Needs you" and the view jumps to the next waiting session.
  useEffect(() => {
    if (!selected && currentKey) selectSession(currentKey, wsId, true)
  }, [selected, currentKey, wsId])

  return (
    <div className="sess">
      <m.div className="sess-list" layoutScroll>
        <div className="bar">
          {wsId ? (
            <h1 className="ws-title">
              <i style={{ background: workspaceColor(cfg, wsId) }} />
              {wsId}
              <span>{rows.length}</span>
            </h1>
          ) : (
            <h1>Sessions<span>{rows.length}</span></h1>
          )}
          <button className="btn primary new-chat" onClick={() => setNewChat(true)}>
            <Icon name="plus" />
            New chat
          </button>
          {debugOn && !wsId && (
            <button className="btn new-debug" onClick={() => setNewDebug(true)} title="New debug" aria-label="New debug">
              <Icon name="bug" />
            </button>
          )}
          {newChat && <NewChatDialog workspace={wsId} onClose={() => setNewChat(false)} />}
          {newDebug && <NewDebugDialog onClose={() => setNewDebug(false)} />}
        </div>
        {sessions.error && <div className="sess-group err">{sessions.error.message}</div>}
        {wsId && (
          <div className="sess-group">
            <a className="sess-all" href={sessionsHref}>All sessions</a>
          </div>
        )}
        <LayoutGroup>
          <Group title="Needs you" tone="waiting" rows={waiting} current={current} showWorkspace={!wsId} onSelect={setSelected} />
          <Group title="Running" tone="running" rows={running} current={current} showWorkspace={!wsId} onSelect={setSelected} />
          <Group title="Ended" tone="done" rows={ended} current={current} showWorkspace={!wsId} onSelect={setSelected} />
        </LayoutGroup>
        {sessions.data && rows.length === 0 && (
          <div className="sess-group">{wsId ? `No sessions in ${wsId} yet.` : 'No sessions yet.'}</div>
        )}
      </m.div>
      <div className="sess-main">
        <div className="stabs">
          {live.map((s) => (
            <button
              key={s.cardKey}
              className={`stab${single && current?.cardKey === s.cardKey ? ' on' : ''}`}
              onClick={() => {
                setSelected(s.cardKey)
                setMode('tabs')
              }}
            >
              <i style={{ background: dot(s) }} />
              {label(s)}
            </button>
          ))}
          <div className="seg">
            <button className={mode === 'tabs' ? 'on' : undefined} onClick={() => setMode('tabs')}>Tabs</button>
            <button className={mode === 'grid' ? 'on' : undefined} onClick={() => setMode('grid')}>Grid</button>
          </div>
        </div>
        {single ? (
          current ? (
            <div className="sess-one">
              <TerminalPane key={current.cardKey} cardKey={current.cardKey} session={current} />
            </div>
          ) : (
            <div className="sess-one">
              <div className="term-empty">
                <b>No sessions</b>
                <span>Execute a card from the board or start a new chat.</span>
              </div>
            </div>
          )
        ) : (
          <div className="sgrid">
            {live.map((s) => (
              <div className="tile" key={s.cardKey}>
                <TerminalPane cardKey={s.cardKey} session={s} />
              </div>
            ))}
            {live.length === 0 && (
              <div className="tile">
                <div className="term-empty">
                  <b>No live sessions</b>
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
