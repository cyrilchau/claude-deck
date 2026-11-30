import type { BoardIssue } from '../../api/types'
import { PriorityIcon, TypeIcon } from '../../components/JiraIcons'
import { StatePill } from '../../components/StatePill'
import { useConfig } from '../../api/queries'
import { Tag } from '../../components/Tag'
import { accountLabel } from '../../lib/workspace'
import { relAge } from '../../lib/time'
import { cardHref } from '../../lib/route'
import { ReadyForTest } from './ReadyForTest'

export function IssueCard({ issue, column, selected }: { issue: BoardIssue; column: string; selected: boolean }) {
  const s = issue.session
  const cfg = useConfig().data
  const [only, ...more] = issue.subtasks
  const action = column === 'Developing'
  const card = (
    <a href={cardHref(issue.key)} className={selected ? 'card sel' : 'card'}>
      <div className="card-top">
        <TypeIcon type={issue.type} />
        <span className="key">{issue.key}</span>
        {!issue.mine && issue.subtasks.length > 0 && <span className="tag parent-tag">Parent</span>}
        {issue.status && issue.status.toLowerCase() !== column.toLowerCase() && <span className="tag status-tag">{issue.status}</span>}
        {s?.planPending && s.status === 'waiting' && <span className="tag plan-tag">Plan to review</span>}
        {s && <StatePill status={s.status} />}
      </div>
      <div className="card-title">{issue.summary}</div>
      {only && (
        <div className="card-subs">
          {more.length === 0 ? `${only.key} · ${only.status}` : `${issue.subtasks.length} of your sub-tasks`}
        </div>
      )}
      <div className="card-foot">
        {s && (s.workspaceId || s.accountId) ? (
          <>
            {s.workspaceId && <Tag>{s.workspaceId}</Tag>}
            {s.accountId && accountLabel(cfg, s.accountId) && <Tag>{accountLabel(cfg, s.accountId)}</Tag>}
          </>
        ) : (
          issue.priority && (
            <>
              <PriorityIcon priority={issue.priority} />
              {issue.priority}
            </>
          )
        )}
        {!action && <span className="elapsed">{relAge(issue.updated)}</span>}
      </div>
    </a>
  )
  if (!action) return card
  // The button sits over the card, outside the link, so clicking it never opens the drawer.
  return (
    <div className="card-wrap">
      {card}
      <ReadyForTest issueKey={issue.key} className="btn sm card-action" />
    </div>
  )
}
