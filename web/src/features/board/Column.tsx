import type { CSSProperties } from 'react'
import type { BoardColumn } from '../../api/types'
import { StatusIcon } from '../../components/JiraIcons'
import { RollingNumber } from '../../components/RollingNumber'
import { IssueCard } from './IssueCard'

/** `cascade` holds each card's rise delay on the board's first render, else null. */
export function Column({ column, index, selected, cascade }: {
  column: BoardColumn
  index: number
  selected: string | null
  cascade: ((i: number) => number) | null
}) {
  const n = (index % 4) + 1
  const tint = { '--c': `var(--col-${n})`, '--col-bg': `var(--col-${n}-bg)` } as CSSProperties
  return (
    <div className="col" style={tint}>
      <div className="col-h">
        <StatusIcon category={column.category} />
        {column.name} <RollingNumber className="count" value={column.issues.length} />
      </div>
      {column.issues.length === 0 ? (
        <div className="empty-col">No tickets in {column.name.toLowerCase()}</div>
      ) : (
        column.issues.map((is, i) => (
          <IssueCard key={is.key} issue={is} column={column.name} selected={is.key === selected} delay={cascade && cascade(i)} />
        ))
      )}
    </div>
  )
}
