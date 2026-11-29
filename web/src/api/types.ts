export type Auth =
  | { ok: true; email: string; displayName: string; accountId: string }
  | { ok: false; reason: string }

export type SessionStatus = 'starting' | 'running' | 'waiting' | 'done'

export interface Session {
  id: string
  status: SessionStatus
  detail: string
  startedAt: string
  accountId: string
  workspaceId: string
}

export interface BoardIssue {
  key: string
  summary: string
  type: string
  priority: string
  url: string
  updated: string
  session: Session | null
}

export interface BoardColumn {
  name: string
  category: string
  issues: BoardIssue[]
}

export interface Board {
  columns: BoardColumn[]
  fetchedAt: string
}

export interface CardDetail {
  issue: {
    key: string
    summary: string
    status: string
    type: string
    url: string
    description: string
  }
  card: unknown
  sessions: Session[]
  knowledge: unknown[]
}
