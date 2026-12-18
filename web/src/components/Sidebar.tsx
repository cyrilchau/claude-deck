import { useState } from 'react'
import { useConfig, useSessions } from '../api/queries'
import { NewChatDialog } from '../features/chat/NewChatDialog'
import { NewDebugDialog } from '../features/debug/NewDebugDialog'
import { AddWorkspaceDialog } from '../features/workspaces/AddWorkspaceDialog'
import { WorkspaceRow } from '../features/workspaces/WorkspaceRow'
import type { Auth } from '../api/types'
import { patternsHref, sessionsHref, useWorkspaceRoute, type View } from '../lib/route'
import { noHooksHint, workspaceColor } from '../lib/workspace'
import { Icon } from './Icon'
import { RollingNumber } from './RollingNumber'
import { StopDeck } from './StopDeck'

function initials(name: string) {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  const first = parts[0]?.[0] ?? '?'
  const last = parts.length > 1 ? (parts[parts.length - 1]?.[0] ?? '') : ''
  return (first + last).toUpperCase()
}

function liveCounts(ids: string[]) {
  const m = new Map<string, number>()
  for (const id of ids) m.set(id, (m.get(id) ?? 0) + 1)
  return m
}

export function Sidebar({ auth, ticketCount, view, hidden, onToggle }: {
  auth: Auth | undefined
  ticketCount: number | null
  view: View
  /** Hidden shrinks the sidebar to a rail of nav icons. */
  hidden: boolean
  onToggle: () => void
}) {
  const cfg = useConfig().data
  const live = (useSessions().data ?? []).filter((s) => s.status !== 'done')
  const waiting = live.filter((s) => s.status === 'waiting').length
  const byWorkspace = liveCounts(live.map((s) => s.workspaceId))
  const byAccount = liveCounts(live.map((s) => s.accountId))
  const waitingIn = new Set(live.filter((s) => s.status === 'waiting').flatMap((s) => [`w:${s.workspaceId}`, `a:${s.accountId}`]))
  const running = live.some((s) => s.status === 'running' || s.status === 'starting')
  const wsView = useWorkspaceRoute()?.id ?? null
  const [newChat, setNewChat] = useState(false)
  const [addWs, setAddWs] = useState(false)
  const [newDebug, setNewDebug] = useState(false)
  const chatDialog = newChat && <NewChatDialog workspace={wsView} onClose={() => setNewChat(false)} />
  const debugOn = (cfg?.debug.services.length ?? 0) > 0

  if (hidden) {
    const sessionsTitle = waiting > 0 ? `Sessions: ${waiting} need you` : 'Sessions'
    return (
      <aside className="side rail">
        <button className="icon-btn" aria-label="Show sidebar" title="Show sidebar" onClick={onToggle}>
          <Icon name="sidebar" />
        </button>
        <nav className="rail-nav">
          <a href="#/" className={view === 'board' ? 'icon-btn on' : 'icon-btn'} aria-label="My tickets" title="My tickets">
            <Icon name="board" />
          </a>
          <a href={sessionsHref} className={view === 'sessions' ? 'icon-btn on' : 'icon-btn'} aria-label={sessionsTitle} title={sessionsTitle}>
            <Icon name="term" />
            {waiting > 0 && <i className="dot beat" />}
          </a>
          <button className="icon-btn" aria-label="New chat" title="New chat" onClick={() => setNewChat(true)}>
            <Icon name="plus" />
          </button>
        </nav>
        {chatDialog}
      </aside>
    )
  }

  return (
    <aside className="side">
      <div className="brand">
        <span className={running ? 'brand-mark live' : 'brand-mark'} title={running ? 'A session is running' : undefined}>
          cd
        </span>
        claude-deck
        <button className="icon-btn" aria-label="Hide sidebar" title="Hide sidebar" onClick={onToggle}>
          <Icon name="sidebar" />
        </button>
      </div>
      <nav className="nav">
        <a href="#/" className={view === 'board' ? 'on' : undefined}>
          <Icon name="board" />
          My tickets
          {ticketCount !== null && <RollingNumber className="count" value={ticketCount} />}
        </a>
        <a href={sessionsHref} className={view === 'sessions' && !wsView ? 'on' : undefined}>
          <Icon name="term" />
          Sessions
          {waiting > 0 ? (
            <span className="count warn">
              <RollingNumber value={waiting} /> need you
            </span>
          ) : (
            <RollingNumber className="count" value={live.length} />
          )}
        </a>
        <button className="item sub" onClick={() => setNewChat(true)}>
          <Icon name="plus" size={14} />
          New chat
        </button>
        {debugOn && (
          <>
            <button className="item sub" onClick={() => setNewDebug(true)}>
              <Icon name="bug" size={14} />
              New debug
            </button>
            <a href={patternsHref()} className={view === 'patterns' ? 'sub on' : 'sub'}>
              <Icon name="file" size={14} />
              Debug patterns
            </a>
          </>
        )}
        {chatDialog}
        {newDebug && <NewDebugDialog onClose={() => setNewDebug(false)} />}
      </nav>
      {cfg && (
        <>
          <h4 className="ws-h">
            Workspaces
            <button className="icon-btn" aria-label="Add workspace" title="Add workspace" onClick={() => setAddWs(true)}>
              <Icon name="plus" size={14} />
            </button>
          </h4>
          {cfg.workspaces.map((w) => (
            <WorkspaceRow
              key={w.id}
              ws={w}
              color={workspaceColor(cfg, w.id)}
              live={byWorkspace.get(w.id) ?? 0}
              waiting={waitingIn.has(`w:${w.id}`)}
              on={wsView === w.id}
            />
          ))}
          {addWs && <AddWorkspaceDialog onClose={() => setAddWs(false)} />}
        </>
      )}
      {cfg && cfg.accounts.length > 0 && (
        <>
          <h4>Accounts</h4>
          {cfg.accounts.map((a) => (
            <div className="ws" key={a.id} title={a.email}>
              <span className="name">{a.label || a.id}</span>
              {a.hooks ? (
                <span className="count">
                  {(byAccount.get(a.id) ?? 0) > 0 && <i className={waitingIn.has(`a:${a.id}`) ? 'live-dot waiting beat' : 'live-dot beat'} />}
                  <RollingNumber value={byAccount.get(a.id) ?? 0} /> live
                </span>
              ) : (
                <span className="count warn" title={noHooksHint}>no hooks</span>
              )}
            </div>
          ))}
        </>
      )}
      <div className="me">
        {auth?.ok ? (
          <>
            <span className="avatar">{initials(auth.displayName)}</span>
            <div title={auth.email}>
              {auth.displayName}
              <small>Jira connected</small>
            </div>
          </>
        ) : (
          <>
            <span className="avatar">?</span>
            <div>
              Jira not connected
              <small>{auth ? auth.reason : 'Checking…'}</small>
            </div>
          </>
        )}
        <StopDeck />
      </div>
    </aside>
  )
}
