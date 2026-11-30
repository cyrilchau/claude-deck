/** Values for `claude --permission-mode`; "" passes no flag (the account default, auto). */
export const permissionModes = [
  { value: '', label: 'Auto (default)' },
  { value: 'manual', label: 'Ask before edits' },
  { value: 'acceptEdits', label: 'Edit automatically' },
  { value: 'plan', label: 'Plan mode' },
  { value: 'bypassPermissions', label: 'Bypass permissions' },
] as const

export const bypassMode = 'bypassPermissions'

export const bypassWarning = 'Claude runs every tool without asking. Use only in an isolated worktree.'

// Modes Claude reports in its hooks that the picker names differently or not at all.
const extra: Record<string, string> = { auto: 'Auto', default: 'Ask before edits', dontAsk: "Don't ask" }

/** Short label for a session's mode; empty for the default. */
export function permissionModeLabel(mode: string): string {
  if (!mode) return ''
  return permissionModes.find((m) => m.value === mode)?.label ?? extra[mode] ?? mode
}
