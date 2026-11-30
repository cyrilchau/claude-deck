import type { Session } from '../../api/types'
import { Icon } from '../../components/Icon'
import { useConfig } from '../../api/queries'
import { Tag } from '../../components/Tag'
import { accountLabel } from '../../lib/workspace'
import { relAge } from '../../lib/time'
import { cardHref, planHref, sessionHref } from '../../lib/route'

/** A waiting session: a board ticket, or a chat that opens in the Sessions view. */
export interface Waiting {
  key: string
  summary: string
  session: Session
  chat: boolean
}

export function NeedsYou({ issues }: { issues: Waiting[] }) {
  const cfg = useConfig().data
  if (issues.length === 0) return null
  return (
    <div className="needs">
      <header>
        <Icon name="term" />
        Needs you <span className="n">{issues.length}</span>
      </header>
      {issues.map((is) => (
        <div className="need" key={is.key}>
          {is.chat ? (
            <span>
              <Tag>
                <Icon name="chat" size={12} />
                Chat
              </Tag>
            </span>
          ) : (
            <span className="key">{is.key}</span>
          )}
          <span className="title">{is.summary}</span>
          <span className="ask">{is.session.detail}</span>
          <span>
            {is.session.workspaceId && <Tag>{is.session.workspaceId}</Tag>}{' '}
            {is.session.accountId && accountLabel(cfg, is.session.accountId) && <Tag>{accountLabel(cfg, is.session.accountId)}</Tag>}
          </span>
          <span className="when">{relAge(is.session.startedAt)}</span>
          {is.session.planPending ? (
            <a className="btn primary" href={planHref(is.key)}>
              Review plan
            </a>
          ) : (
            <a className="btn" href={is.chat ? sessionHref(is.key) : cardHref(is.key)}>
              Open
            </a>
          )}
        </div>
      ))}
    </div>
  )
}
