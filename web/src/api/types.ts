export type Auth =
  | { ok: true; email: string; displayName: string; accountId: string }
  | { ok: false; reason: string }

export interface BoardIssue {
  key: string
  summary: string
  type: string
  priority: string
  url: string
  updated: string
  session: null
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
