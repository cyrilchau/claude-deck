export type Auth =
  | { ok: true; email: string; displayName: string; accountId: string }
  | { ok: false; reason: string }

export type SessionStatus = 'starting' | 'running' | 'waiting' | 'done'

/** Session badge as sent on board issues and `GET /api/cards/{key}` → `session`. */
export interface Session {
  id: string
  status: SessionStatus
  detail: string
  startedAt: string
  accountId: string
  workspaceId: string
  /** Mode the session was last (re)started with; empty = account default. */
  permissionMode: string
  /** Claude waits for approval of the plan it submitted (only meaningful while `waiting`). */
  planPending: boolean
  hasPlan: boolean
}

/** `GET /api/cards/{key}/plan`: the latest session's submitted plan. */
export interface PlanDoc {
  sessionId: string
  plan: string
  at: string
  /** The approval dialog is open, so feedback can be sent. */
  pending: boolean
  summary: string
  kind: SessionKind
}

/** `chat` and `debug` are local cards (`CHAT-<n>`, `DEBUG-<n>`) that never reach Jira. */
export type SessionKind = 'chat' | 'debug' | 'ticket'

/** Full session row from `GET /api/sessions`, execute, resume and stop. */
export interface SessionRow extends Session {
  cardKey: string
  summary: string
  kind: SessionKind
  debugService?: string
  debugEnv?: DebugEnv
  tmuxName: string
  cwd: string
  lastEventAt: string
  endedAt: string
  resumedFrom: string
}

/** `GET /api/sessions/{id}/tail`: last text messages of the session's transcript. */
export interface SessionTail {
  /** False when Claude never wrote a transcript, so there is nothing to resume. */
  started: boolean
  messages: { role: 'user' | 'assistant'; text: string }[]
}

export interface BoardIssue {
  key: string
  summary: string
  type: string
  priority: string
  /** Jira status name; the column groups several (Testing holds Ready for Test and Testing). */
  status: string
  statusCategory: string
  url: string
  updated: string
  session: Session | null
  /** Assigned to the user directly; false for a parent shown only for the user's sub-tasks. */
  mine: boolean
  subtasks: Subtask[]
  sprint: Sprint | null
}

export interface Subtask {
  key: string
  summary: string
  status: string
  statusCategory: string
}

/** A sub-task row to create; `[QE]` rows default to unassigned. */
export interface SubtaskDraft {
  summary: string
  description: string
  assignToMe: boolean
}

/** `POST /api/cards/{key}/subtasks/propose`. */
export interface SubtaskProposal {
  existing: { key: string; summary: string; status: string }[]
  proposals: SubtaskDraft[]
}

/** `POST /api/cards/{key}/subtasks`; `error` is set when Jira stopped the run. */
export interface SubtasksCreated {
  created: { key: string; summary: string }[]
  error?: string
}

export interface Sprint {
  id: number
  name: string
  state: 'active' | 'future' | 'closed'
}

export interface BoardColumn {
  name: string
  category: string
  issues: BoardIssue[]
}

export interface Board {
  columns: BoardColumn[]
  /** Active sprints first, then future ones by id. */
  sprints: Sprint[]
  fetchedAt: string
}

export interface CardSettings {
  accountId: string
  workspaceId: string
  baseBranch: string
  branch: string
  repos: string[]
  extraInfo: string
  isolate: boolean
  /** `claude --permission-mode`; empty = account default. */
  permissionMode: string
}

export interface Link {
  label: string
  url: string
}

export interface Knowledge {
  id: number
  cardKey: string
  kind: 'file' | 'link'
  label: string
  pathOrUrl: string
  createdAt: string
}

export interface CardDetail {
  issue: {
    key: string
    summary: string
    status: string
    statusCategory: string
    type: string
    url: string
    description: string
    subtasks: Subtask[]
  }
  card: { cardDir: string }
  settings: CardSettings
  session: Session | null
  sessions: SessionRow[]
  knowledge: Knowledge[]
}

export interface Preview {
  prompt: string
  command: string
  branch: string
  cwd: string
  /** Card dir the session runs in; empty when isolation does not apply. */
  cardDir: string
}

export interface Worktree {
  rel: string
  path: string
  branch: string
  dirty: boolean
  upstream: string
  ahead: number
  error?: string
}

export interface Worktrees {
  cardDir: string
  worktrees: Worktree[]
}

export interface CleanupReport {
  results: { rel: string; removed: boolean; reason: string }[]
  cardDirRemoved: boolean
  kept?: string
}

export interface Account {
  id: string
  label: string
  email?: string
  /** False until the account's settings.json has the deck's hooks; its sessions never leave Starting without them. */
  hooks: boolean
}

export interface Repo {
  rel: string
  name: string
  realPath: string
  defaultBranch: string
}

export interface Workspace {
  id: string
  path: string
  branchTemplate: string
  repos: Repo[]
  error?: string
}

export interface WorkspacePreview {
  path: string
  exists: boolean
  isDir: boolean
  suggestedId: string
  repos: Repo[]
}

export interface WorkspaceSuggestion {
  path: string
  suggestedId: string
  repoCount: number
}

export interface DeckConfig {
  accounts: Account[]
  workspaces: Workspace[]
  defaultAccount: string
  debug: DebugConfig
}

export type DebugEnv = 'test' | 'prod'

export interface DebugService {
  id: string
  cluster: string
  workspace: string
}

/** Debug mode settings; no services means it is off. Profiles hold variable names only. */
export interface DebugConfig {
  services: DebugService[]
  envs: DebugEnv[]
  envFile: string
  /** `<cluster>/<env>` → variable names after the prefix is stripped. */
  profiles: Record<string, string[]>
  error?: string
}

/** `GET /api/debugs/{key}/report`. */
export interface DebugReport {
  key: string
  path: string
  exists: boolean
  markdown: string
  modifiedAt?: string
}

export interface DebugPattern {
  cluster: string
  slug: string
  title: string
  services: string[] | null
  symptoms: string[] | null
  firstSeen: string
  lastSeen: string
  seenIn: string[] | null
}

export interface Project {
  key: string
  name: string
}

export interface IssueType {
  id: string
  name: string
}

export interface ChatCreated {
  card: { key: string; summary: string }
  session: SessionRow
}

export interface Transition {
  id: string
  name: string
  to: { name: string; category: string }
}

export interface ReviewCommit {
  sha: string
  subject: string
  author: string
  date: string
}

export interface ReviewFile {
  path: string
  oldPath?: string
  status: 'A' | 'M' | 'D' | 'R'
  additions: number
  deletions: number
  binary: boolean
  truncated: boolean
  patch: string
}

export interface ReviewRepo {
  rel: string
  path: string
  branch: string
  base: string
  mergeBase: string
  /** Where the diff starts: the merge base, or where the branch meets its upstream in the unpushed scope. */
  start: string
  /** Remote branch the unpushed scope compares against, e.g. origin/feature/x. */
  upstream?: string
  ahead: number
  behind: number
  uncommitted: boolean
  commits: ReviewCommit[]
  files: ReviewFile[]
  notes: string[]
}

export type ReviewScope = 'unpushed' | 'branch'

/** `GET /api/cards/{key}/review`; `note` is set when the card has no repos. */
export interface Review {
  scope: ReviewScope
  key: string
  summary: string
  cardDir?: string
  note?: string
  /** The card's tmux session was alive when the review was loaded. */
  alive: boolean
  repos: ReviewRepo[]
}
