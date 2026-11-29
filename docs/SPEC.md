# claude-deck — Spec

A local macOS board that turns "terminal tab per Jira ticket" into one browser page: the user's Jira tickets as cards, each card launching and hosting a real interactive Claude Code session (in tmux), with live status from Claude Code hooks.

## 1. Goals

- See every assigned, not-done Jira ticket on one board, grouped by Jira status.
- From a card: pick account + workspace, add context (extra info, files, links), preview the prompt, and launch `claude` running `/savvy-flow:savvy-flow` in one click.
- Type into that session from the board (xterm.js), or open it in iTerm (`tmux -CC attach`). Sessions survive a backend restart.
- Know at a glance which sessions are Running / Waiting for you / Done, with a macOS notification when one starts waiting.
- Create an adhoc Jira ticket from the board and launch it the same way.
- Run two cards of the same workspace in parallel without branch clashes (per-card git worktrees).
- Start automatically at login.

## 2. Non-goals (MVP)

- No multi-user, no remote access, no auth beyond binding to loopback.
- No Jira editing beyond: create issue (adhoc) and status transition — both only on an explicit confirm click.
- No settings UI: accounts, workspaces, branch templates and JQL live in `config.json` (seeded with defaults, edited by hand, reloaded on restart).
- No reimplementation of Claude Code: the deck only launches the real `claude` CLI and reads hook events. No transcript parsing beyond what hooks send.
- No push, no MR creation — that stays inside the Claude sessions.
- Not cross-platform: macOS only (Keychain via `security`, launchd, osascript, iTerm).

## 3. Stack

| Part | Choice |
|------|--------|
| Backend | Go 1.25, `net/http` (1.22+ `ServeMux` patterns), `github.com/creack/pty` v1.1.x, `github.com/coder/websocket` v1.8.x, `modernc.org/sqlite` (pure Go, no cgo), `github.com/google/uuid` |
| Frontend | React 19 + Vite 7 + TypeScript 5.x, `@tanstack/react-query` v5, `@xterm/xterm` v5 + `@xterm/addon-fit`, Tailwind CSS v4 (`@tailwindcss/vite`) |
| Packaging | `web/` builds into `internal/server/dist/`, embedded with `go:embed`; one binary `bin/claude-deck` |
| Runtime | `localhost:7777` (bind `127.0.0.1` only), launchd agent `vn.ghn.claude-deck` |
| External | tmux 3.8, `claude` 2.1.x (`~/.local/bin/claude`), `security`, `osascript`, `git` |

## 4. Paths

| What | Where |
|------|-------|
| Data dir | `~/Library/Application Support/claude-deck/` |
| Config | `<data>/config.json` (seeded on first run) |
| Database | `<data>/deck.db` |
| Launch scripts | `<data>/run/<KEY>-<session-uuid>.sh` |
| Log | `~/Library/Logs/claude-deck.log` |
| Card dirs (B5) | `/Users/ghn/Documents/GHN-projects/.cards/<KEY>/` |
| Knowledge files | `<workspace>/tasks/<KEY>/context/` |
| Workspace memory | `~/.claude/projects/<path-key>/memory`, path-key = workspace abs path with `/` → `-` |

### config.json (defaults)

```json
{
  "port": 7777,
  "jira": {
    "baseUrl": "https://giaohangnhanh.atlassian.net",
    "keychainService": "claude-deck-jira",
    "jql": "assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC"
  },
  "accounts": [
    { "id": "ghn", "label": "GHN", "configDir": "~/.claude-ghn" },
    { "id": "personal", "label": "Personal", "configDir": "~/.claude-personal" }
  ],
  "workspaces": [
    { "id": "aligno", "path": "/Users/ghn/Documents/GHN-projects/workspace/aligno-workspace", "branchTemplate": "feature/<KEY>-<slug>" },
    { "id": "bee", "path": "/Users/ghn/Documents/GHN-projects/workspace/bee-workspace", "branchTemplate": "feature/<KEY>-<slug>" },
    { "id": "candidate", "path": "/Users/ghn/Documents/GHN-projects/workspace/candidate-workspace", "branchTemplate": "feature/<KEY>-<slug>" },
    { "id": "hrm", "path": "/Users/ghn/Documents/GHN-projects/workspace/hrm-workspace", "branchTemplate": "feature/<KEY>-<slug>" }
  ],
  "cardsDir": "/Users/ghn/Documents/GHN-projects/.cards",
  "defaultAccount": "ghn",
  "notify": true
}
```

`<slug>`: summary lower-cased, ASCII-folded (Vietnamese diacritics removed, `đ`→`d`), non-alphanumerics → `-`, trimmed, max 40 chars.

## 5. Architecture

```
browser (React) ──HTTP /api/*──► Go server ──► Jira REST v3 (basic auth, token from Keychain)
      │  ▲                        │  ├──► SQLite deck.db
      │  └──SSE /api/events───────┤  ├──► tmux (new-session / has-session / kill-session)
      └──WS /ws/term/{key}────────┤  └──► git (worktree add/remove, status)  [B5]
                                  │
claude (in tmux) ──hooks── curl POST /hook ─┘ ──► status machine ──► SSE + osascript notification
```

### Go modules (`internal/`)

| Package | Responsibility |
|---------|----------------|
| `config` | Load/seed `config.json`, expand `~`, data/log paths |
| `store` | SQLite open, embedded SQL migrations, typed queries |
| `keychain` | `security find-generic-password -s <svc>` → account (email) + `-w` → token. Never logs the token |
| `jira` | Client: `GET /rest/api/3/myself`, `GET /rest/api/3/search/jql` (enhanced search, `nextPageToken` paging), `GET /rest/api/3/issue/{key}`, create-meta, `POST /rest/api/3/issue`, transitions. ADF → Markdown-ish text |
| `workspace` | Discover repos from symlinks (recurse into plain group dirs like `platforms/`), slug + branch template, memory path-key |
| `composer` | Build the prompt text and the launch argv from card settings |
| `tmux` | Session naming `deck-<KEY>`, write launch script, `new-session`, `has-session`, `kill-session`, list for reconcile |
| `term` | Per websocket: spawn `tmux attach -t deck-<KEY>` under a PTY, pipe bytes both ways, handle resize |
| `hooks` | `POST /hook` handler, status state machine, macOS notifier |
| `events` | In-process pub/sub → SSE stream `/api/events` |
| `isolation` | Card dir, `git worktree add`, symlinks, safe cleanup (B5) |
| `launchd` | `install` / `uninstall` subcommands writing `~/Library/LaunchAgents/vn.ghn.claude-deck.plist` (B6) |
| `server` | Routes, middleware (host check, mutation header), embedded UI |

### HTTP API (all JSON)

| Method + path | Phase | Purpose |
|---------------|-------|---------|
| `GET /api/health` | B1 | `{ok, version}` |
| `GET /api/auth` | B1 | Keychain + `/myself` check → `{ok, email, displayName, accountId}` or `{ok:false, reason}` |
| `GET /api/board` | B1 | Issues from the JQL, grouped into status columns, each with its card's session badge |
| `GET /api/cards/{key}` | B1 | Issue details (description as text), card settings, sessions, knowledge |
| `GET /api/config` | B2 | Accounts, workspaces (with discovered repos), defaults |
| `PUT /api/cards/{key}` | B2 | Save card settings (account, workspace, repos, base branch, extra info, links) |
| `POST /api/cards/{key}/knowledge` | B2 | Multipart upload → `<workspace>/tasks/<KEY>/context/<file>` |
| `DELETE /api/cards/{key}/knowledge/{id}` | B2 | Remove a knowledge entry (and the copied file) |
| `GET /api/cards/{key}/preview` | B2 | Composed prompt + launch command (shell-quoted, for display) |
| `POST /api/cards/{key}/execute` | B2 | Start session (refuse if a live tmux session exists) |
| `POST /api/sessions/{id}/resume` | B3 | `claude --resume <id>` in a fresh tmux session for the card |
| `POST /api/sessions/{id}/stop` | B3 | `tmux kill-session` |
| `GET /api/sessions` | B3 | All sessions with status |
| `GET /api/events` | B3 | SSE: `card`, `session` change events |
| `WS /ws/term/{key}` | B2 | Terminal bridge for the card's live tmux session |
| `POST /hook` | B3 | Claude Code hook payloads |
| `GET /api/jira/projects`, `GET /api/jira/projects/{key}/issuetypes` | B4 | Adhoc form options |
| `POST /api/jira/issues` | B4 | Create issue assigned to `/myself` (UI calls it only after confirm) |
| `GET/POST /api/cards/{key}/transitions` | B4 | List / apply a transition (UI confirm required) |
| `POST /api/cards/{key}/cleanup` | B5 | Safe worktree removal |
| `POST /api/cards/{key}/open-iterm` | B6 | `osascript` → iTerm window running `tmux -CC attach -t deck-<KEY>` |

### Hard constraints (security)

1. Listen on `127.0.0.1:<port>` only.
2. Reject requests whose `Host` is not `localhost:<port>` or `127.0.0.1:<port>` (DNS rebinding).
3. Every non-GET request (including `/hook`) must carry an `X-Deck` header (any value). Browsers cannot send it cross-origin without a CORS preflight, which the server never grants. The UI's fetch wrapper always sets it.
4. WebSocket upgrades keep `coder/websocket`'s default same-origin check.
5. Jira keys are validated against `^[A-Z][A-Z0-9_]+-[0-9]+$` before use in a path, tmux name or shell script. Upload filenames are reduced to their base name and rejected if empty, `.` or `..`.
6. The Jira token is read from the Keychain per request (or cached in memory), never written to disk, logs, responses or the DB.
7. Launch scripts quote every argument with single-quote escaping; no user text is ever interpolated unquoted.

## 6. Data model (SQLite)

```sql
cards (
  key TEXT PRIMARY KEY,              -- BO-1234
  summary TEXT, status TEXT, status_category TEXT, issue_type TEXT, project TEXT,
  url TEXT, updated_at TEXT,         -- Jira mirror, refreshed on board load
  account_id TEXT, workspace_id TEXT,
  base_branch TEXT, branch TEXT,
  repos TEXT,                        -- JSON array of repo rel-paths to isolate (B5)
  extra_info TEXT,
  card_dir TEXT,                     -- B5
  created_at TEXT, modified_at TEXT
)
sessions (
  id TEXT PRIMARY KEY,               -- claude session uuid
  card_key TEXT REFERENCES cards(key),
  tmux_name TEXT, account_id TEXT, workspace_id TEXT, cwd TEXT,
  status TEXT,                       -- starting | running | waiting | done
  status_detail TEXT,                -- last notification message
  started_at TEXT, last_event_at TEXT, ended_at TEXT,
  resumed_from TEXT
)
prompts (id INTEGER PRIMARY KEY, card_key TEXT, session_id TEXT, prompt TEXT, command TEXT, created_at TEXT)
knowledge (id INTEGER PRIMARY KEY, card_key TEXT, kind TEXT,  -- file | link
           label TEXT, path_or_url TEXT, created_at TEXT)
hook_events (id INTEGER PRIMARY KEY, session_id TEXT, event TEXT, payload TEXT, received_at TEXT)  -- capped, debugging
```

## 7. Key flows

### 7.1 Board (B1)
UI calls `/api/auth`; if the Keychain item is missing it shows the setup steps (create token at id.atlassian.com, `security add-generic-password -s claude-deck-jira -a <email> -w`). Otherwise `/api/board` runs the JQL (fields: summary, status, issuetype, project, updated, priority), upserts `cards`, and returns columns ordered by status category (To Do → In Progress → other) then by first appearance. Clicking a card opens the drawer with details.

### 7.2 Compose and execute (B2)
Drawer: account picker (default `defaultAccount`), workspace picker, repos (multi-select from discovery, used in prompt in B2 and for worktrees in B5), base branch (free text, default `master`), ticket branch (from template, editable), extra info textarea, knowledge (file upload + links), live prompt preview. Execute:

1. `uuid := new UUID`; tmux name `deck-<KEY>`; cwd = workspace path (B5: card dir).
2. Write `<data>/run/<KEY>-<uuid>.sh`:
   ```sh
   #!/bin/zsh -il
   export CLAUDE_CONFIG_DIR='/Users/ghn/.claude-ghn'
   export CLAUDE_DECK_CARD='BO-1234'
   cd '/path/to/cwd'
   exec claude --session-id '<uuid>' -n 'BO-1234 · <summary>' [--settings '{"autoMemoryDirectory":"<mem>"}'] '/savvy-flow:savvy-flow <prompt>'
   ```
   (`-il` gives the login PATH under launchd, where `~/.local/bin` is otherwise missing.)
3. `tmux new-session -d -s deck-<KEY> -x 200 -y 50 '<script>'`, then `set-option -t deck-<KEY> remain-on-exit on` and `window-size latest`.
4. Insert `sessions` (status `starting`) and `prompts`.
5. UI opens the terminal panel → `WS /ws/term/<KEY>` → `tmux attach -t deck-<KEY>` under a PTY. Binary frames carry bytes; a JSON text frame `{"type":"resize","cols":N,"rows":M}` resizes the PTY.

Composed prompt (default template):
```
<jira url>
Root branch: <base>. Ticket branch: <branch>.
Workspace: <workspace path>
Repos in scope: <repo1>, <repo2>
Extra context:
<extra info>
Knowledge:
- tasks/<KEY>/context/<file>
- <link>
```
Empty sections are omitted. The launch argument is `"/savvy-flow:savvy-flow " + prompt`.

### 7.3 Status (B3)
Hook command added to `~/.claude/settings.json` (hub) for `SessionStart`, `UserPromptSubmit`, `PostToolUse`, `Notification`, `Stop`, `SessionEnd`, alongside the existing iTerm2 `it2` hooks:

```sh
curl -s -m1 -X POST -H 'Content-Type: application/json' -H "X-Deck: ${CLAUDE_DECK_CARD:-none}" --data-binary @- http://localhost:7777/hook >/dev/null 2>&1 || true
```

`claude-deck hooks install` merges these entries idempotently (never touches other hooks), then runs `~/.claude/bin/sync-claude-accounts.sh` so both accounts get them. The handler matches by payload `session_id`, falling back to the `X-Deck` card key (covers `--resume` if it issues a new id). Unknown sessions are ignored with 204.

| Event | New status |
|-------|------------|
| SessionStart | running |
| UserPromptSubmit, PostToolUse | running |
| Notification | waiting (detail = message) |
| Stop | waiting (detail = "Your turn") |
| SessionEnd, or tmux session gone on reconcile | done |

On a transition into `waiting`, if `notify` is on: `osascript -e 'display notification "<msg>" with title "<KEY> · claude-deck"'`. Every change publishes an SSE event; the UI invalidates queries.

On startup the server reconciles: sessions not `done` whose tmux session is gone → `done`.

### 7.4 Adhoc (B4)
"New ticket" form: project, issue type (from create-meta), summary, description (plain text → ADF paragraphs). Submit shows a confirm dialog listing exactly what will be created; only the confirm click calls `POST /api/jira/issues`, which sets `assignee.accountId` from `/myself`. The new key appears on the board and opens in the drawer. The drawer also offers "Move to…" (transitions), again behind a confirm dialog.

### 7.5 Isolation (B5)
When the card has repos selected and isolation on, Execute first builds `<cardsDir>/<KEY>/` mirroring the workspace:
- each selected repo → `git -C <real repo> worktree add <cardDir>/<rel> -b <branch> <base>` (or without `-b` if the branch already exists; fetch is not run automatically);
- every other top-level entry (other repo symlinks, `CLAUDE.md`, `.claude/`, `docs/`, `tasks/`, group dirs' non-selected children) → symlink to the workspace original;
- cwd = card dir; `--settings '{"autoMemoryDirectory":"<workspace memory dir>"}'`.
Cleanup (`POST /cleanup`, also attempted when a refresh sees the ticket in a Done status category): for each worktree, require `git status --porcelain` empty and `git rev-list @{u}..HEAD` empty (upstream set); then `git worktree remove`. Anything dirty or unpushed is kept and reported. The card dir is removed only when no worktree remains.

### 7.6 Autostart (B6)
`claude-deck install` writes the LaunchAgent plist (`RunAtLoad`, `KeepAlive`, `AbandonProcessGroup` so tmux survives restarts, stdout/stderr → log), copies the binary to `~/.local/bin/claude-deck` and `launchctl bootstrap`s it. `claude-deck uninstall` reverses it. "Open in iTerm" runs AppleScript creating an iTerm window with `tmux -CC attach -t deck-<KEY>`.

## 8. Definition of done (MVP)

- B1: with the token in the Keychain, `make run` shows the user's assigned, not-done tickets grouped by status; without it, the setup steps.
- B2: Execute from a card starts `claude` in tmux with the composed prompt; the session is typeable in the drawer; `tmux ls` shows `deck-<KEY>`; restarting the backend and reopening the card reattaches.
- B3: when Claude asks for permission or ends its turn, the card badge flips to Waiting within ~1s and a macOS notification appears; Sessions view shows all live terminals (tabs + grid) and resumes ended ones.
- B4: an adhoc ticket created from the form exists in Jira assigned to the user and can be executed.
- B5: two cards in the same workspace run in parallel, each on its own branch in its own worktree; cleanup removes only clean, pushed worktrees.
- B6: after login the deck is up at `localhost:7777` without manual start; "Open in iTerm" opens the session in iTerm tmux integration.

## 9. UI design (draft — redo from Mobbin references before PLAN step 2)

Concept: a controller's **strip bay**. Columns are bays (one per Jira status); each ticket is a paper strip with a coloured holder edge showing its session state. A strip whose session is waiting for you is pulled 10px out of its bay, so what needs attention breaks the column line without any animation.

### Tokens (CSS variables in `web/src/styles/tokens.css`)

| Token | Value | Use |
|-------|-------|-----|
| `--bay` | `#1E2633` | App background, board |
| `--bay-raised` | `#263142` | Top bar, drawer, column headers |
| `--bay-line` | `#34425A` | Dividers on the bay |
| `--paper` | `#E8ECF1` | Strip background |
| `--ink` | `#1D2B3D` | Text on paper |
| `--ink-soft` | `#5A6A80` | Secondary text on paper |
| `--text-on-bay` | `#D5DEEA` / `--text-on-bay-soft` `#8E9BB0` | Text on the bay |
| `--state-running` | `#3D7BE0` | Holder edge + label |
| `--state-waiting` | `#F0A23A` | Holder edge + label, Sessions count chip |
| `--state-done` | `#5E9E6E` | Session ended |
| `--state-idle` | `#9AA6B5` | No session |
| `--danger` | `#D9534F` | Errors, destructive confirms |
| Terminal | bg `#151C27`, fg `#D5DEEA`, cursor `#F0A23A` | xterm theme |

Type: **Atkinson Hyperlegible Next** for all UI text, **Atkinson Hyperlegible Mono** for the terminal and prompt preview (bundled via `@fontsource/*`, no network fonts; fall back to `system-ui` / `ui-monospace`). Scale 12 / 13 / 15 / 18px; weights 400 and 600 only. Ticket keys 13px/600 with `font-variant-numeric: tabular-nums`. Sentence case everywhere, no all-caps labels.

### Layout

- **Top bar** (44px, `--bay-raised`): app name, `Board` / `Sessions` nav (Sessions shows an amber "N waiting" chip when N>0), signed-in Jira name, `New ticket`, refresh icon button.
- **Board**: horizontal row of 288px columns, horizontal scroll, column header "In progress" + count in `--text-on-bay-soft`. Strips: `--paper`, radius 0 (single-side holder edge), 6px left border in the state colour, padding 8px 10px, 6px gap. Row 1: key + issue-type chip + priority icon. Row 2: summary, 2-line clamp. Row 3 (only with a session): state label ("Running 12m", "Waiting: <notification message>", "Session ended") in the state colour + account and workspace chips. Waiting strips: `transform: translateX(-10px)`.
- **Card drawer**: slides from the right over the board, width `min(760px, 60vw)`, widening to `85vw` on the Terminal tab; `Esc` closes; URL hash `#/card/<KEY>`. Header: key, summary, status chip, "Open in Jira" link. Tabs: **Ticket** (description, rendered as paragraphs/lists/code), **Compose** (two-column: pickers and fields left, live prompt preview right in mono; `Execute` primary button at the bottom; disabled-state replaced by inline reason text), **Terminal** (xterm fills the tab; toolbar with state, `Resume`, `Stop`, `Open in iTerm`).
- **Sessions view**: tab strip of every non-ended session (state dot + key) plus a `Tabs` / `Grid` toggle; grid uses `repeat(auto-fit, minmax(560px, 1fr))`, each tile with a one-line header (key, state, actions) over a live terminal. Ended sessions listed below with `Resume`.
- **Confirm dialogs** (create issue, transition, stop session, cleanup): centered modal on `--bay-raised`, states exactly what will happen ("Create Task in BO assigned to you: <summary>"), buttons "Create ticket" / "Cancel".
- **Missing Jira token**: the board area shows the setup steps (create token link, the `security add-generic-password` command with a copy button, "Check again").

Motion: only the drawer slide (180ms ease-out) and the waiting strip offset (120ms). `prefers-reduced-motion` disables both. Visible focus ring (2px `--state-waiting` outline) on all controls.
