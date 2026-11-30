import type { BoardIssue, Session } from '../../api/types'
import { Icon } from '../../components/Icon'
import { useConfig } from '../../api/queries'
import { Tag } from '../../components/Tag'
import { accountLabel } from '../../lib/workspace'
import { relAge } from '../../lib/time'
import { cardHref } from '../../lib/route'

export type Waiting = BoardIssue & { session: Session }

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
          <span className="key">{is.key}</span>
          <span className="title">{is.summary}</span>
          <span className="ask">{is.session.detail}</span>
          <span>
            {is.session.workspaceId && <Tag>{is.session.workspaceId}</Tag>}{' '}
            {is.session.accountId && accountLabel(cfg, is.session.accountId) && <Tag>{accountLabel(cfg, is.session.accountId)}</Tag>}
          </span>
          <span className="when">{relAge(is.session.startedAt)}</span>
          <a className="btn" href={cardHref(is.key)}>
            Open
          </a>
        </div>
      ))}
    </div>
  )
}

