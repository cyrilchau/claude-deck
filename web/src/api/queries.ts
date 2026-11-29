import { useEffect } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client'
import type { Auth, Board, CardDetail, DeckConfig, Preview, SessionRow } from './types'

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

export function usePreview(key: string, enabled: boolean) {
  return useQuery({
    queryKey: ['preview', key],
    queryFn: () => api<Preview>(`/api/cards/${encodeURIComponent(key)}/preview`),
    enabled,
  })
}

/** Invalidates board, card and session queries on server `card` / `session` events. */
export function useDeckEvents() {
  const qc = useQueryClient()
  useEffect(() => {
    const es = new EventSource('/api/events')
    const refresh = () => {
      qc.invalidateQueries({ queryKey: ['board'] })
      qc.invalidateQueries({ queryKey: ['card'] })
      qc.invalidateQueries({ queryKey: ['sessions'] })
    }
    es.addEventListener('card', refresh)
    es.addEventListener('session', refresh)
    return () => es.close()
  }, [qc])
}
