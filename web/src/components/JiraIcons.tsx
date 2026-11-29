import { Icon, type IconName } from './Icon'

const types: Record<string, [IconName, string]> = {
  bug: ['bug', '#DC2626'],
  story: ['story', '#16A34A'],
  task: ['task', '#2563EB'],
  epic: ['epic', '#7C3AED'],
}

export function TypeIcon({ type, size = 14 }: { type: string; size?: number }) {
  const [name, color] = types[type.toLowerCase()] ?? ['task', 'var(--text-3)']
  return <Icon name={name} size={size} color={color} />
}

export function StatusIcon({ category, size }: { category: string; size?: number }) {
  if (category === 'indeterminate') return <Icon name="prog" size={size} color="#D97706" />
  if (category === 'done') return <Icon name="done" size={size} color="var(--done)" />
  return <Icon name="todo" size={size} color="var(--text-3)" />
}

export function PriorityIcon({ priority }: { priority: string }) {
  const p = priority.toLowerCase()
  if (p === 'highest' || p === 'high') return <Icon name="up" size={14} className="prio" color="#DC2626" />
  if (p === 'low' || p === 'lowest') return <Icon name="down" size={14} className="prio" />
  if (p === 'medium') return <Icon name="eq" size={14} className="prio" />
  return null
}
