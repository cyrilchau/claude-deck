import { useState } from 'react'
import type { Sprint } from '../../api/types'
import { Icon } from '../../components/Icon'
import type { SprintFilter as Filter } from './filter'

export function SprintFilter({ sprints, value, onChange }: { sprints: Sprint[]; value: Filter; onChange: (f: Filter) => void }) {
  const [open, setOpen] = useState(false)
  const active = sprints.filter((s) => s.state === 'active')
  const options: { value: Filter; label: string }[] = []
  const [first, ...others] = active
  if (first) options.push({ value: 'current', label: others.length === 0 ? first.name : 'Current sprint' })
  for (const s of sprints) if (s.state === 'future') options.push({ value: `sprint:${s.id}`, label: s.name })
  options.push({ value: 'backlog', label: 'Backlog' }, { value: 'all', label: 'All tickets' })
  const label = options.find((o) => o.value === value)?.label ?? 'All tickets'
  return (
    <span
      className="picker"
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false)
      }}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && open) {
          e.stopPropagation()
          setOpen(false)
        }
      }}
    >
      <button className="filter" aria-haspopup="listbox" aria-expanded={open} title="Sprint" onClick={() => setOpen(!open)}>
        {label}
        <Icon name="chev" size={14} />
      </button>
      {open && (
        <div className="menu" role="listbox" aria-label="Sprint">
          {options.map((o) => (
            <button
              key={o.value}
              type="button"
              role="option"
              aria-selected={o.value === value}
              className={o.value === value ? 'menu-item on' : 'menu-item'}
              onClick={() => {
                setOpen(false)
                onChange(o.value)
              }}
            >
              {o.label}
            </button>
          ))}
        </div>
      )}
    </span>
  )
}
