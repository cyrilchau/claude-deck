import { useEffect } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client'
import type { Auth, Board, CardDetail, DebugPattern, DebugReport, DeckConfig, IssueType, PlanDoc, Preview, Project, Review, ReviewScope, Session, SessionRow, SessionTail, Transition, Worktrees } from './types'

export function useAuth() {
  return useQuery({ queryKey: ['auth'], queryFn: () => api<Auth>('/api/auth') })
}

export function useBoard(enabled: boolean) {
  return useQuery({ queryKey: ['board'], queryFn: () => api<Board>('/api/board'), enabled })
}

export function useCard(key: string) {
  return useQuery({
    queryKey: ['card', key],
    queryFn: () => api<CardDetail>(`/api/cards/${encodeURIComponent(key)}`),
  })
}

export function useConfig() {
  return useQuery({ queryKey: ['config'], queryFn: () => api<DeckConfig>('/api/config'), staleTime: 60_000 })
}

export function useSessions() {
  return useQuery({
    queryKey: ['sessions'],
    queryFn: () => api<{ sessions: SessionRow[] }>('/api/sessions'),
    select: (d) => d.sessions,
  })
}

export function useSessionTail(id: string, enabled: boolean) {
  return useQuery({
    queryKey: ['tail', id],
    queryFn: () => api<SessionTail>(`/api/sessions/${encodeURIComponent(id)}/tail`),
    enabled,
  })
}

export function usePreview(key: string, enabled: boolean) {
  return useQuery({
    queryKey: ['preview', key],
    queryFn: () => api<Preview>(`/api/cards/${encodeURIComponent(key)}/preview`),
    enabled,
  })
}

export function useWorktrees(key: string, enabled: boolean) {
  return useQuery({
    queryKey: ['worktrees', key],
    queryFn: () => api<Worktrees>(`/api/cards/${encodeURIComponent(key)}/worktrees`),
    enabled,
  })
}

export function useProjects(enabled: boolean) {
  return useQuery({
    queryKey: ['jira', 'projects'],
    queryFn: () => api<{ projects: Project[] }>('/api/jira/projects'),
    select: (d) => d.projects,
    enabled,
    staleTime: 5 * 60_000,
  })
}

export function useIssueTypes(project: string) {
  return useQuery({
    queryKey: ['jira', 'issuetypes', project],
    queryFn: () => api<{ issueTypes: IssueType[] }>(`/api/jira/projects/${encodeURIComponent(project)}/issuetypes`),
    select: (d) => d.issueTypes,
    enabled: project !== '',
    staleTime: 5 * 60_000,
  })
}

export function useTransitions(key: string, enabled: boolean) {
  return useQuery({
    queryKey: ['transitions', key],
    queryFn: () => api<{ transitions: Transition[] }>(`/api/cards/${encodeURIComponent(key)}/transitions`),
    select: (d) => d.transitions,
    enabled,
    staleTime: 0,
  })
}

const badge = (r: SessionRow): Session => ({
  id: r.id, status: r.status, detail: r.detail, startedAt: r.startedAt, accountId: r.accountId, workspaceId: r.workspaceId,
  permissionMode: r.permissionMode, planPending: r.planPending, hasPlan: r.hasPlan,
})

/**
 * Refreshes queries on server `card` / `session` / `config` events. Session events patch the board and card
 * caches in place, since refetching those would call Jira on every hook transition.
 */
export function useDeckEvents() {
  const qc = useQueryClient()
  useEffect(() => {
    const es = new EventSource('/api/events')
    es.addEventListener('config', () => {
      qc.invalidateQueries({ queryKey: ['config'] })
    })
    es.addEventListener('card', () => {
      qc.invalidateQueries({ queryKey: ['board'] })
      qc.invalidateQueries({ queryKey: ['card'] })
      qc.invalidateQueries({ queryKey: ['sessions'] })
    })
    es.addEventListener('session', (ev: MessageEvent<string>) => {
      qc.invalidateQueries({ queryKey: ['sessions'] })
      let row: SessionRow
      try {
        row = JSON.parse(ev.data) as SessionRow
      } catch {
        return
      }
      if (!row.cardKey) return
      qc.invalidateQueries({ queryKey: ['plan', row.cardKey] })
      const b = badge(row)
      qc.setQueryData<Board>(['board'], (old) =>
        old && {
          ...old,
          columns: old.columns.map((c) => ({
            ...c,
            issues: c.issues.map((is) => (is.key === row.cardKey ? { ...is, session: b } : is)),
          })),
        },
      )
      qc.setQueryData<CardDetail>(['card', row.cardKey], (old) =>
        old && {
          ...old,
          session: b,
          sessions: old.sessions.some((s) => s.id === row.id)
            ? old.sessions.map((s) => (s.id === row.id ? row : s))
            : [row, ...old.sessions],
        },
      )
    })
    return () => es.close()
  }, [qc])
}

export function useReview(key: string, scope: ReviewScope) {
  return useQuery({
    queryKey: ['review', key, scope],
    queryFn: () => api<Review>(`/api/cards/${encodeURIComponent(key)}/review?scope=${scope}`),
    refetchOnWindowFocus: false,
  })
}

export function useDebugReport(key: string) {
  return useQuery({
    queryKey: ['debug-report', key],
    queryFn: () => api<DebugReport>(`/api/debugs/${encodeURIComponent(key)}/report`),
    refetchOnWindowFocus: true,
  })
}

export function usePatterns() {
  return useQuery({
    queryKey: ['patterns'],
    queryFn: () => api<{ patterns: DebugPattern[]; clusters: string[] }>('/api/debug/patterns'),
  })
}

export function usePattern(cluster: string, slug: string) {
  return useQuery({
    queryKey: ['pattern', cluster, slug],
    queryFn: () =>
      api<{ pattern: DebugPattern; markdown: string }>(`/api/debug/patterns/${encodeURIComponent(cluster)}/${encodeURIComponent(slug)}`),
    retry: false,
  })
}

export function usePlan(key: string) {
  return useQuery({
    queryKey: ['plan', key],
    queryFn: () => api<PlanDoc>(`/api/cards/${encodeURIComponent(key)}/plan`),
    refetchOnWindowFocus: false,
    retry: false,
  })
}
