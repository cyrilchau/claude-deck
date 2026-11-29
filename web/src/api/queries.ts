import { useEffect } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client'
import type { Auth, Board, CardDetail } from './types'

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

/** Invalidates board and card queries on server `card` / `session` events. */
export function useDeckEvents() {
  const qc = useQueryClient()
  useEffect(() => {
    const es = new EventSource('/api/events')
    const refresh = () => {
      qc.invalidateQueries({ queryKey: ['board'] })
      qc.invalidateQueries({ queryKey: ['card'] })
    }
    es.addEventListener('card', refresh)
    es.addEventListener('session', refresh)
    return () => es.close()
  }, [qc])
}
