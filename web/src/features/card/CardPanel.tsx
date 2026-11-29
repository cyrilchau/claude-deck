import { useEffect, useState } from 'react'
import { useCard } from '../../api/queries'
import type { BoardIssue } from '../../api/types'
import { Icon } from '../../components/Icon'
import { PriorityIcon, StatusIcon, TypeIcon } from '../../components/JiraIcons'
import { relAge } from '../../lib/time'
import { closeCard } from '../../lib/route'
import { ErrorBanner } from '../board/ErrorBanner'

type Tab = 'overview' | 'compose'

export function CardPanel({ issueKey, boardIssue, category }: {
  issueKey: string
  boardIssue: BoardIssue | undefined
  category: string | undefined
}) {
  const card = useCard(issueKey)
  const [tab, setTab] = useState<Tab>('overview')

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closeCard()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const issue = card.data?.issue
  const type = issue?.type ?? boardIssue?.type ?? ''
  const url = issue?.url ?? boardIssue?.url
  const summary = issue?.summary ?? boardIssue?.summary

  return (
    <div className="drawer" role="dialog" aria-label={issueKey}>
      <div className="d-bar">
        <div className="crumb">
          {type && <TypeIcon type={type} size={16} />}
          <b>{issueKey}</b>
        </div>
        <span className="sp" />
        {url && (
          <a className="icon-btn" href={url} target="_blank" rel="noreferrer" aria-label="Open in Jira" title="Open in Jira">
            <Icon name="ext" />
          </a>
        )}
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
          <dl className="props">
            <dt>Status</dt>
            <dd>
              {issue ? (
                <>
                  <StatusIcon category={category ?? 'new'} size={14} />
                  {issue.status}
                </>
              ) : (
                <span className="muted">—</span>
              )}
            </dd>
            <dt>Type</dt>
            <dd>
              {type ? (
                <>
                  <TypeIcon type={type} />
                  {type}
                </>
              ) : (
                <span className="muted">—</span>
              )}
            </dd>
            <dt>Priority</dt>
            <dd>
              {boardIssue?.priority ? (
                <>
                  <PriorityIcon priority={boardIssue.priority} />
                  {boardIssue.priority}
                </>
              ) : (
                <span className="muted">—</span>
              )}
            </dd>
            <dt>Updated</dt>
            <dd>{boardIssue ? `${relAge(boardIssue.updated)} ago` : <span className="muted">—</span>}</dd>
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
            ) : issue?.description ? (
              <div className="desc">{issue.description}</div>
            ) : (
              issue && <p className="muted">No description.</p>
            )
          ) : (
            <p className="muted">Compose and Execute arrive in the next step</p>
          )}
        </div>
      </div>
    </div>
  )
}
