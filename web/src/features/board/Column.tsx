import type { CSSProperties } from 'react'
import type { BoardColumn } from '../../api/types'
import { StatusIcon } from '../../components/JiraIcons'
import { IssueCard } from './IssueCard'

export function Column({ column, index, selected }: { column: BoardColumn; index: number; selected: string | null }) {
  const n = (index % 4) + 1
  const tint = { '--c': `var(--col-${n})`, '--col-bg': `var(--col-${n}-bg)` } as CSSProperties
  return (
    <div className="col" style={tint}>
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
