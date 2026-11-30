import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import type { CardDetail, CardSettings, DeckConfig, Link } from '../../api/types'

export interface Draft {
  accountId: string
  workspaceId: string
  repos: string[]
  extraInfo: string
  baseBranch: string
  baseTouched: boolean
  branch: string
  branchTouched: boolean
  links: Link[]
  isolate: boolean
  permissionMode: string
}

const saveDelay = 400

/** Root branch default: the first selected repo's default branch, else master. */
export function defaultBase(cfg: DeckConfig, workspaceId: string, repos: string[]): string {
  const ws = cfg.workspaces.find((w) => w.id === workspaceId)
  const first = ws?.repos.find((r) => r.rel === repos[0])
  return first?.defaultBranch || 'master'
}

function initDraft(card: CardDetail, cfg: DeckConfig): Draft {
  const s = card.settings
  const workspaceId = cfg.workspaces.some((w) => w.id === s.workspaceId) ? s.workspaceId : ''
  return {
    accountId: s.accountId || cfg.defaultAccount,
    workspaceId,
    repos: s.repos,
    extraInfo: s.extraInfo,
    baseBranch: s.baseBranch,
    baseTouched: s.baseBranch !== '' && s.baseBranch !== defaultBase(cfg, workspaceId, s.repos),
    branch: s.branch,
    branchTouched: s.branch !== '',
    links: card.knowledge.filter((k) => k.kind === 'link').map((k) => ({ label: k.label, url: k.pathOrUrl })),
    isolate: s.isolate ?? true,
    permissionMode: s.permissionMode ?? '',
  }
}

/** Card settings edited in the panel, saved with a debounced `PUT /api/cards/{key}`. */
export function useCardDraft(key: string, card: CardDetail | undefined, cfg: DeckConfig | undefined) {
  const qc = useQueryClient()
  const [draft, setDraft] = useState<Draft | null>(null)
  const [saveError, setSaveError] = useState<string | null>(null)
  const latest = useRef<Draft | null>(null)
  const dirty = useRef(false)
  const timer = useRef<number | undefined>(undefined)
  const chain = useRef<Promise<void>>(Promise.resolve())

  // Initialise once; later card refetches must not overwrite what the user is typing.
  if (!draft && card && cfg) setDraft(initDraft(card, cfg))

  const autoBase = draft && cfg ? defaultBase(cfg, draft.workspaceId, draft.repos) : 'master'
  const baseValue = draft?.baseTouched ? draft.baseBranch : autoBase

  const body = useCallback((d: Draft): CardSettings & { links: Link[] } => ({
    accountId: d.accountId,
    workspaceId: d.workspaceId,
    baseBranch: d.baseTouched && d.baseBranch.trim() ? d.baseBranch.trim() : cfg ? defaultBase(cfg, d.workspaceId, d.repos) : 'master',
    branch: d.branchTouched ? d.branch.trim() : '',
    repos: d.repos,
    extraInfo: d.extraInfo,
    isolate: d.isolate,
    permissionMode: d.permissionMode,
    links: d.links,
  }), [cfg])

  const save = useCallback((): Promise<void> => {
    const d = latest.current
    if (!d) return chain.current
    dirty.current = false
    const payload = body(d)
    const next = chain.current.then(async () => {
      try {
        await api(`/api/cards/${encodeURIComponent(key)}`, { method: 'PUT', body: JSON.stringify(payload) })
        setSaveError(null)
      } catch (e) {
        setSaveError(e instanceof Error ? e.message : String(e))
        throw e
      } finally {
        qc.invalidateQueries({ queryKey: ['preview', key] })
      }
    })
    chain.current = next.catch(() => undefined)
    return next
  }, [body, key, qc])

  /** Saves pending edits now; `force` saves even when nothing changed (Execute). */
  const flush = useCallback((force = false): Promise<void> => {
    window.clearTimeout(timer.current)
    if (dirty.current || force) return save()
    return chain.current
  }, [save])

  useEffect(() => {
    latest.current = draft
    if (!dirty.current) return
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => {
      save().catch(() => undefined)
    }, saveDelay)
  }, [draft, save])

  // Unsaved edits still go out when the panel closes.
  useEffect(() => () => {
    window.clearTimeout(timer.current)
    if (dirty.current) save().catch(() => undefined)
  }, [save])

  const update = useCallback((patch: Partial<Draft>) => {
    dirty.current = true
    setDraft((d) => (d ? { ...d, ...patch } : d))
  }, [])

  return { draft, update, flush, baseValue, defaultBase: autoBase, saveError }
}

export type CardDraft = ReturnType<typeof useCardDraft>
