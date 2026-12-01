import { useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { ApiError, api } from '../../api/client'
import { useCard, useConfig, usePreview } from '../../api/queries'
import type { BoardIssue, SessionRow, Subtask } from '../../api/types'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Icon } from '../../components/Icon'
import { StatusIcon, TypeIcon } from '../../components/JiraIcons'
import { bypassMode, bypassWarning } from '../../lib/permissionMode'
import { closeCard, reviewHref } from '../../lib/route'
import { accountOption, workspaceColor } from '../../lib/workspace'
import { ErrorBanner } from '../board/ErrorBanner'
import { TerminalPane } from '../terminal/TerminalPane'
import { useApplySession } from '../../api/useApplySession'
import { ComposeTab } from './ComposeTab'
import { MoveTo } from './MoveTo'
import { boardColumnOf, moveOnBoard } from '../board/moveCard'
import { ReadyForTest } from '../board/ReadyForTest'
import { DeleteSessionsDialog } from '../sessions/DeleteSessionsDialog'
import { showToast } from '../../lib/toast'
import { NoHooksNote } from '../../components/NoHooksNote'
import { SessionState } from './SessionState'
import { useCardDraft } from './useCardDraft'

type Tab = 'overview' | 'compose'

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e))

export function CardPanel({ issueKey, boardIssue, category, column }: {
  issueKey: string
  boardIssue: BoardIssue | undefined
  category: string | undefined
  /** Board column holding the card; undefined for chats and cards off the board. */
  column: string | undefined
}) {
  const card = useCard(issueKey)
  const config = useConfig()
  const cfg = config.data
  const d = useCardDraft(issueKey, card.data, cfg)
  const draft = d.draft
  const preview = usePreview(issueKey, card.isSuccess)
  const apply = useApplySession(issueKey)
  const qc = useQueryClient()
  const [tab, setTab] = useState<Tab>('compose')
  const [wideOverride, setWide] = useState<boolean | null>(null)
  const [executing, setExecuting] = useState(false)
  const [executeError, setExecuteError] = useState<string | null>(null)
  const [showRequired, setShowRequired] = useState(false)
  const [openError, setOpenError] = useState<string | null>(null)
  const [confirmBypass, setConfirmBypass] = useState(false)
  const [confirmRestart, setConfirmRestart] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)

  const openIn = async (app: 'vscode' | 'terminal') => {
    setOpenError(null)
    try {
      await api(`/api/cards/${encodeURIComponent(issueKey)}/open`, { method: 'POST', body: JSON.stringify({ app }) })
    } catch (e) {
      setOpenError(errText(e))
    }
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // Escape belongs to claude inside the terminal.
      if (e.key === 'Escape' && !(e.target instanceof Element && e.target.closest('.term-wrap'))) closeCard()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const issue = card.data?.issue
  const session = card.data ? card.data.session : (boardIssue?.session ?? null)
  const wide = wideOverride ?? session !== null
  const type = issue?.type ?? boardIssue?.type ?? ''
  const url = issue?.url ?? boardIssue?.url
  const summary = issue?.summary ?? boardIssue?.summary
  const missingWorkspace = draft !== null && !draft.workspaceId
  const missingAccount = draft !== null && cfg !== undefined && !cfg.accounts.some((a) => a.id === draft.accountId)

  const live = session !== null && session.status !== 'done'
  const bypass = draft?.permissionMode === bypassMode

  const requestExecute = () => {
    if (live) {
      setTab('compose')
      setConfirmRestart(true)
      return
    }
    if (bypass) {
      setTab('compose')
      setConfirmBypass(true)
      return
    }
    void execute()
  }

  const execute = async (restart = false) => {
    setConfirmBypass(false)
    setConfirmRestart(false)
    setTab('compose')
    setExecuteError(null)
    if (!draft) return
    if (missingWorkspace || missingAccount) {
      setShowRequired(true)
      setExecuteError(missingWorkspace ? 'Pick a workspace before executing.' : 'Pick an account before executing.')
      return
    }
    setExecuting(true)
    // Execute moves a Todo ticket to Developing in Jira; the card moves first and returns if Jira refuses.
    const fromTodo = boardColumnOf(qc, issueKey) === 'Todo'
    if (fromTodo) moveOnBoard(qc, issueKey, 'Developing', 'Developing')
    try {
      await d.flush(true)
      const row = await api<SessionRow & { jiraError?: string }>(`/api/cards/${encodeURIComponent(issueKey)}/execute`, {
        method: 'POST',
        body: JSON.stringify({ restart }),
      })
      apply(row)
      setWide(true)
      if (row.jiraError) showToast(`Couldn't move ${issueKey} to Developing: ${row.jiraError}`, true)
    } catch (e) {
      if (fromTodo) qc.invalidateQueries({ queryKey: ['board'] })
      if (e instanceof ApiError && e.status === 409) {
        setExecuteError('A session is already running for this card')
        setWide(true)
      } else {
        setExecuteError(errText(e))
      }
    } finally {
      setExecuting(false)
      qc.invalidateQueries({ queryKey: ['worktrees', issueKey] })
    }
  }

  return (
    <div className={wide ? 'drawer wide' : 'drawer'} role="dialog" aria-label={issueKey}>
      <div className="d-bar">
        <div className="crumb">
          {type && <TypeIcon type={type} size={16} />}
          <b>{issueKey}</b>
        </div>
        <span className="sp" />
        {openError && (
          <span className="err" role="alert" title={openError}>
            {openError}
          </span>
        )}
        <a className="icon-btn" href={reviewHref(issueKey)} aria-label="Review changes" title="Review changes">
          <Icon name="diff" />
        </a>
        <button className="icon-btn" aria-label="Open in VS Code" title="Open in VS Code" onClick={() => void openIn('vscode')}>
          <Icon name="code" />
        </button>
        <button className="icon-btn" aria-label="Open in Terminal" title="Open in Terminal" onClick={() => void openIn('terminal')}>
          <Icon name="term" />
        </button>
        {url && (
          <a className="icon-btn" href={url} target="_blank" rel="noreferrer" aria-label="Open in Jira" title="Open in Jira">
            <Icon name="ext" />
          </a>
        )}
        <button
          className="icon-btn"
          aria-label={wide ? 'Hide terminal' : 'Show terminal'}
          title={wide ? 'Hide terminal' : 'Show terminal'}
          aria-pressed={wide}
          onClick={() => setWide(!wide)}
        >
          <Icon name="expand" />
        </button>
        <button className="icon-btn" aria-label="Close" title="Close" onClick={closeCard}>
          <Icon name="x" />
        </button>
      </div>
      <div className="d-body">
        <div className="d-left">
          {summary ? (
            <h2 className="d-title">{summary}</h2>
          ) : (
            <span className="skel" style={{ width: '70%', height: 18, marginBottom: 14 }} />
          )}
          {card.error && <ErrorBanner message={card.error.message} onRetry={() => card.refetch()} />}
          {config.error && <ErrorBanner message={`Config: ${config.error.message}`} onRetry={() => config.refetch()} />}
          <dl className="props">
            <dt>Status</dt>
            <dd>
              {issue ? (
                <span className="status-row">
                  <MoveTo issueKey={issueKey} status={issue.status} category={issue.statusCategory || category || 'new'} />
                  {column === 'Developing' && <ReadyForTest issueKey={issueKey} />}
                </span>
              ) : (
                <span className="muted">—</span>
              )}
            </dd>
            <dt>Session</dt>
            <dd>
              <SessionState session={session} rows={card.data?.sessions ?? []} />
              {session && !issueKey.startsWith('CHAT-') && (
                <button className="link" onClick={() => setConfirmDelete(true)}>Delete</button>
              )}
            </dd>
            <dt>Account</dt>
            <dd>
              {draft && cfg ? (
                cfg.accounts.length === 0 ? (
                  <span className="err">No accounts in config.json</span>
                ) : (
                  <>
                    <span className="select">
                      <select
                        aria-label="Account"
                        value={draft.accountId}
                        onChange={(e) => d.update({ accountId: e.target.value })}
                      >
                        {missingAccount && <option value={draft.accountId}>Pick an account</option>}
                        {cfg.accounts.map((a) => (
                          <option key={a.id} value={a.id} title={a.email}>{accountOption(a)}</option>
                        ))}
                      </select>
                      <Icon name="chev" size={14} className="chev" />
                    </span>
                    {showRequired && missingAccount && <span className="err">Required</span>}
                    {cfg.accounts.find((a) => a.id === draft.accountId)?.hooks === false && <NoHooksNote />}
                  </>
                )
              ) : (
                <span className="muted">—</span>
              )}
            </dd>
            <dt>Workspace</dt>
            <dd>
              {draft && cfg ? (
                cfg.workspaces.length === 0 ? (
                  <span className="err">No workspaces in config.json</span>
                ) : (
                  <>
                    <span className="select">
                      {draft.workspaceId && <i className="sw" style={{ background: workspaceColor(cfg, draft.workspaceId) }} />}
                      <select
                        aria-label="Workspace"
                        aria-invalid={missingWorkspace}
                        value={draft.workspaceId}
                        onChange={(e) => {
                          const id = e.target.value
                          if (id === draft.workspaceId) return
                          d.update({ workspaceId: id, repos: [] })
                          setExecuteError(null)
                        }}
                      >
                        {!draft.workspaceId && <option value="">Pick a workspace</option>}
                        {cfg.workspaces.map((w) => (
                          <option key={w.id} value={w.id}>{w.id}</option>
                        ))}
                      </select>
                      <Icon name="chev" size={14} className="chev" />
                    </span>
                    {missingWorkspace && (
                      <span className={showRequired ? 'err' : 'muted'}>Required to execute</span>
                    )}
                  </>
                )
              ) : (
                <span className="muted">—</span>
              )}
            </dd>
            <dt>Branch</dt>
            <dd>
              {preview.data?.branch ? (
                <span className="chip mono" title={preview.data.branch}>
                  <Icon name="branch" size={13} />
                  <span>{preview.data.branch}</span>
                </span>
              ) : (
                <span className="muted">—</span>
              )}
            </dd>
          </dl>
          <div className="tabs" role="tablist">
            <button className={tab === 'overview' ? 'tab on' : 'tab'} role="tab" aria-selected={tab === 'overview'} onClick={() => setTab('overview')}>
              Overview
            </button>
            <button className={tab === 'compose' ? 'tab on' : 'tab'} role="tab" aria-selected={tab === 'compose'} onClick={() => setTab('compose')}>
              Compose
            </button>
          </div>
          {tab === 'overview' ? (
            card.isPending ? (
              <div aria-busy="true">
                <span className="skel" style={{ width: '95%', marginBottom: 8 }} />
                <span className="skel" style={{ width: '85%', marginBottom: 8 }} />
                <span className="skel" style={{ width: '60%' }} />
              </div>
            ) : (
              <>
                {issue && issue.subtasks.length > 0 && <YourSubtasks subtasks={issue.subtasks} url={issue.url} />}
                {issue?.description ? (
                  <div className="desc">{issue.description}</div>
                ) : (
                  issue && <p className="muted">No description.</p>
                )}
              </>
            )
          ) : card.data && cfg && draft ? (
            <ComposeTab
              cardKey={issueKey}
              card={card.data}
              cfg={cfg}
              draft={d}
              preview={preview.data}
              previewError={preview.error ? preview.error.message : null}
              onExecute={requestExecute}
              restart={live}
              executing={executing}
              executeError={executeError}
            />
          ) : (
            !card.error && !config.error && (
              <div aria-busy="true">
                <span className="skel" style={{ width: '60%', marginBottom: 8 }} />
                <span className="skel" style={{ width: '90%', marginBottom: 8 }} />
              </div>
            )
          )}
        </div>
        {wide && <TerminalPane cardKey={issueKey} session={session} onExecute={requestExecute} inDrawer />}
      </div>
      {confirmRestart && (
        <ConfirmDialog
          title={`Restart ${issueKey}?`}
          confirmLabel="Restart"
          busy={executing}
          error={null}
          onConfirm={() => void execute(true)}
          onCancel={() => setConfirmRestart(false)}
        >
          Claude stops right away and a new session starts with the prompt in Compose. The old conversation stays in
          Claude&apos;s history.
          {bypass && (
            <>
              <br />
              <br />
              <b>Bypass permissions:</b> {bypassWarning}
            </>
          )}
        </ConfirmDialog>
      )}
      {confirmDelete && <DeleteSessionsDialog cardKey={issueKey} live={live} onClose={() => setConfirmDelete(false)} />}
      {confirmBypass && (
        <ConfirmDialog
          title="Execute with Bypass permissions?"
          confirmLabel="Execute"
          busy={executing}
          error={null}
          onConfirm={() => void execute()}
          onCancel={() => setConfirmBypass(false)}
        >
          {bypassWarning}
        </ConfirmDialog>
      )}
    </div>
  )
}

function YourSubtasks({ subtasks, url }: { subtasks: Subtask[]; url: string }) {
  const browse = url.slice(0, url.lastIndexOf('/') + 1)
  return (
    <div className="subtasks">
      <div className="subtasks-h">Your sub-tasks</div>
      {subtasks.map((st) => (
        <div className="subtask" key={st.key}>
          <a className="key" href={browse + st.key} target="_blank" rel="noreferrer">
            {st.key}
          </a>
          <span className="subtask-title">{st.summary}</span>
          <span className="subtask-status">
            <StatusIcon category={st.statusCategory} size={14} />
            {st.status}
          </span>
        </div>
      ))}
    </div>
  )
}
