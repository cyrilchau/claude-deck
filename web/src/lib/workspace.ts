import type { DeckConfig } from '../api/types'

const palette = ['#6366F1', '#0EA5E9', '#14B8A6', '#A855F7']

/** Colour square for a workspace, fixed by its position in config. */
export function workspaceColor(cfg: DeckConfig | undefined, id: string): string {
  const i = cfg?.workspaces.findIndex((w) => w.id === id) ?? -1
  return i < 0 ? 'var(--idle)' : (palette[i % palette.length] ?? 'var(--idle)')
}

/** Empty until the config has loaded, so a raw account id never flashes in the UI. */
export function accountLabel(cfg: DeckConfig | undefined, id: string): string {
  if (!cfg) return ''
  return cfg.accounts.find((a) => a.id === id)?.label || id
}
