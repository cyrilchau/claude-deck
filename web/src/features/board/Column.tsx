import type { BoardColumn } from '../../api/types'
import { StatusIcon } from '../../components/JiraIcons'
import { IssueCard } from './IssueCard'

export function Column({ column, selected }: { column: BoardColumn; selected: string | null }) {
  return (
    <div className="col">
      <div className="col-h">
        <StatusIcon category={column.category} />
        {column.name} <span className="count">{column.issues.length}</span>
      </div>
      {column.issues.length === 0 ? (
        <div className="empty-col">No tickets in {column.name.toLowerCase()}</div>
      ) : (
        column.issues.map((is) => <IssueCard key={is.key} issue={is} column={column.name} selected={is.key === selected} />)
      )}
    </div>
  )
}
