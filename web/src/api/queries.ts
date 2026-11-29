import { useQuery } from '@tanstack/react-query'
import { api } from './client'
import type { Auth, Board } from './types'

export function useAuth() {
  return useQuery({ queryKey: ['auth'], queryFn: () => api<Auth>('/api/auth') })
}

export function useBoard(enabled: boolean) {
  return useQuery({ queryKey: ['board'], queryFn: () => api<Board>('/api/board'), enabled })
}
