# claude-deck — Spec

A local macOS board that turns "terminal tab per Jira ticket" into one browser page: the user's Jira tickets as cards, each card launching and hosting a real interactive Claude Code session (in tmux), with live status from Claude Code hooks.

## 1. Goals

- See every assigned, not-done Jira ticket on one board, grouped by Jira status.
- From a card: pick account + workspace, add context (extra info, files, links), preview the prompt, and launch `claude` in one click (through `/savvy-flow:savvy-flow` when `savvyFlow` is on).
- Type into that session from the board (xterm.js). Sessions survive a backend restart.
- Know at a glance which sessions are Running / Waiting for you / Done, with a macOS notification when one starts waiting.
- Create an adhoc Jira ticket from the board and launch it the same way.
- Run two cards of the same workspace in parallel without branch clashes (per-card git worktrees).
- Start automatically at login.

## 2. Non-goals (MVP)

- No multi-user, no remote access, no auth beyond binding to loopback.
- No Jira editing beyond: create issue (adhoc), create sub-tasks of a ticket, and status transition — each only on an explicit confirm click.
- No settings UI: accounts, workspaces, branch templates and JQL live in `config.json` (seeded with defaults, edited by hand, reloaded on restart). Accounts are also discovered: every logged-in `~/.claude-<name>` dir (its `.claude.json` has `oauthAccount`) not named in `config.json` is an account with id and label `<name>`, rescanned on each lookup so a new login shows up without a restart; `config.json` entries come first and keep their labels. When no account is configured or discovered, `~/.claude` is offered as `default` (label Default) and launched without `CLAUDE_CONFIG_DIR`, since setting it would move `.claude.json` and ask for a new login; a `config.json` entry with `"configDir": ""` keeps it next to profiles. An empty `defaultAccount` means the first account.
- No reimplementation of Claude Code: the deck only launches the real `claude` CLI and reads hook events. No transcript parsing beyond what hooks send.
- No push, no MR creation — that stays inside the Claude sessions.
- Not cross-platform: macOS only (Keychain via `security`, launchd, osascript).

## 3. Stack

| Part | Choice |
|------|--------|
| Backend | Go 1.25, `net/http` (1.22+ `ServeMux` patterns), `github.com/creack/pty` v1.1.x, `github.com/coder/websocket` v1.8.x, `modernc.org/sqlite` (pure Go, no cgo), `github.com/google/uuid` |
| Frontend | React 19 + Vite 7 + TypeScript 5.x, `@tanstack/react-query` v5, `@xterm/xterm` v5 + `@xterm/addon-fit`, Tailwind CSS v4 (`@tailwindcss/vite`) |
| Packaging | `web/` builds into `internal/server/dist/`, embedded with `go:embed`; one binary `bin/claude-deck` |
| Runtime | `localhost:7777` (bind `127.0.0.1` only), launchd agent `local.claude-deck` |
| External | tmux 3.8, `claude` 2.1.x (`~/.local/bin/claude`), `security`, `osascript`, `git` |

## 4. Paths

| What | Where |
|------|-------|
| Data dir | `~/Library/Application Support/claude-deck/` |
| Config | `<data>/config.json` (seeded on first run) |
| Database | `<data>/deck.db` |
| Launch scripts | `<data>/run/<KEY>-<session-uuid>.sh` |
| Log | `~/Library/Logs/claude-deck.log` |
| Card dirs (B5) | `<cardsDir>/<KEY>/`, default `~/claude-deck/cards/<KEY>/` |
| Knowledge files | `<workspace>/tasks/<KEY>/context/` |
| Workspace memory | `~/.claude/projects/<path-key>/memory`, path-key = workspace abs path with `/` → `-` |

### config.json (defaults)

```json
{
  "port": 7777,
  "jira": {
    "baseUrl": "",
    "keychainService": "claude-deck-jira",
    "jql": "assignee = currentUser() AND (statusCategory != Done OR (status in (Done, Live) AND updated >= -14d)) ORDER BY updated DESC"
  },
  "accounts": [],
  "workspaces": [],
  "cardsDir": "~/claude-deck/cards",
  "defaultAccount": "",
  "notify": true
}
```

`jira.baseUrl` must be set by hand (`https://<site>.atlassian.net`); while it is empty `/api/auth` answers `{ok: false, reason: "no jira url"}` without reading the Keychain and the UI shows the setup screen with that step. Accounts are discovered (§2 non-goals) and workspaces are added from the sidebar. An entry looks like `{ "id": "work", "label": "Work", "configDir": "~/.claude-work" }` and `{ "id": "api", "path": "~/code/api-workspace", "branchTemplate": "feature/<KEY>-<slug>" }`. Optional `"savvyFlow": true` adds the savvy-flow prefix (§7.2); unset or false, prompts go plain.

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
| `tmux` | Session naming `deck-<KEY>`, write launch script, `new-session`, `has-session`, `kill-session`, list for reconcile; the deck's own server on socket `claude-deck` (`EnsureServer` opens the host app, `Probe` checks the server can read a dir) |
| `term` | Per websocket: spawn `tmux -u -T hyperlinks attach -t deck-<KEY>` under a PTY (the `hyperlinks` client feature lets Claude Code's OSC 8 links through), pipe bytes both ways, handle resize |
| `hooks` | `POST /hook` handler, status state machine, macOS notifier |
| `events` | In-process pub/sub → SSE stream `/api/events` |
| `isolation` | Card dir, `git worktree add`, symlinks, safe cleanup (B5) |
| `launchd` | `install` / `uninstall` subcommands writing `~/Library/LaunchAgents/local.claude-deck.plist` (B6) |
| `server` | Routes, middleware (host check, mutation header), embedded UI |

### HTTP API (all JSON)

| Method + path | Phase | Purpose |
|---------------|-------|---------|
| `GET /api/health` | B1 | `{ok, version, tmuxHost: {running, documents}}` (`documents`: the tmux server can list `~/Documents`) |
| `GET /api/auth` | B1 | Keychain + `/myself` check → `{ok, email, displayName, accountId}` or `{ok:false, reason}` |
| `GET /api/board` | B1 | Issues from the JQL, grouped into status columns, each with its card's session badge |
| `GET /api/cards/{key}` | B1 | Issue details (description as text), card settings, sessions, knowledge |
| `GET /api/config` | B2 | Accounts `{id, label, email?, hooks}` (`hooks` = the dir's `settings.json` has the deck's entry for every subscribed event), workspaces (with discovered repos), defaults |
| `PUT /api/cards/{key}` | B2 | Save card settings (account, workspace, repos, base branch, extra info, links, permission mode) |
| `POST /api/cards/{key}/knowledge` | B2 | Multipart upload → `<workspace>/tasks/<KEY>/context/<file>` |
| `DELETE /api/cards/{key}/knowledge/{id}` | B2 | Remove a knowledge entry (and the copied file) |
| `GET /api/cards/{key}/preview` | B2 | Composed prompt + launch command (shell-quoted, for display) |
| `POST /api/cards/{key}/execute` | B2 | Start session; optional `{restart: true}` kills a live tmux session first, otherwise 409 while one is alive |
| `POST /api/sessions/{id}/resume` | B3 | `claude --resume <conversation>` in a fresh tmux session for the card, where `<conversation>` is the id (session or alias) of the newest transcript, so a conversation begun with `/clear` resumes; 409 when neither `<id>.jsonl` nor an alias's transcript exists in the account's `projects/*/` (the session never started a conversation) |
| `GET /api/sessions/{id}/tail` | — | `{started, messages: [{role: user\|assistant, text}]}`: the last 6 text messages in the final 1 MB of the newest transcript of the session or its aliases (no tool calls, results, thinking, meta, subagent or slash-command lines; a message keeps its last 4000 characters); `started: false` when there is no transcript |
| `POST /api/sessions/{id}/stop` | B3 | `tmux kill-session` |
| `POST /api/sessions/{id}/end` | B3 | Paste `/exit` + Enter, wait up to 5s for claude to exit, else kill; 409 unless waiting with detail "Your turn" |
| `DELETE /api/cards/{key}/sessions` | B3 | Kill the card's tmux session if any, delete its sessions, aliases, hook events and prompts (400 for chats) |
| `GET /api/sessions` | B3 | All sessions with status |
| `GET /api/events` | B3 | SSE: `card`, `session` change events |
| `WS /ws/term/{key}` | B2 | Terminal bridge for the card's live tmux session; the client sends Shift+Enter as `\n` (Ctrl+J), which Claude Code reads as a newline |
| `POST /hook` | B3 | Claude Code hook payloads |
| `GET /api/jira/projects`, `GET /api/jira/projects/{key}/issuetypes` | B4 | Adhoc form options |
| `POST /api/jira/issues` | B4 | Create issue assigned to `/myself` (UI calls it only after confirm) |
| `GET/POST /api/cards/{key}/transitions` | B4 | List / apply a transition (UI confirm required) |
| `POST /api/cards/{key}/subtasks/propose` | — | Headless `claude -p` proposes sub-task summaries from the ticket text; returns `existing` and `proposals` (§7.4) |
| `POST /api/cards/{key}/subtasks` | — | `{subtasks: [{summary, description, assignToMe}]}` → creates sub-tasks in order, stops at the first Jira error; returns `created` (UI confirm required, §7.4) |
| `POST /api/cards/{key}/status` | — | Move to `Developing` or `Ready for Test` by target name (one click, no confirm) |
| `POST /api/cards/{key}/cleanup` | B5 | Safe worktree removal |
| `POST /api/workspaces/{id}/open`, `POST /api/cards/{key}/open` | — | `{app: vscode\|terminal, repo?}` → `open -a` on a server-resolved dir (§11) |
| `POST /api/cards/{key}/open-path` | — | `{path, line?, col?}` from a cmd+click in the terminal → VS Code at that line, or Finder reveal; 204, 404 when missing (§11) |
| `GET /api/cards/{key}/review?scope=branch\|session` | — | Per-repo changes of the ticket branch (whole branch, or since the latest session started): commits, files, patches, notes (§11) |
| `POST /api/cards/{key}/review/send` | — | `{message}` (≤ 20 KB) pasted into the live tmux session; 409 when it is not alive (§11) |
| `POST /api/chats` | — | `{workspaceId, accountId, name?, message?, permissionMode?, model?, effort?}` → local `CHAT-<n>` card + launched session `{card, session}` (§7.7) |
| `PATCH /api/chats/{key}`, `DELETE /api/chats/{key}` | — | Rename a chat; delete it (kills its tmux session first); also accepts `DEBUG-<n>` keys |
| `POST /api/debugs` | — | `{service, env: test\|prod, accountId?, workspaceId?, description, ticket?, permissionMode?, model?, effort?}` → local `DEBUG-<n>` card + launched session `{card, session}`; 409 while `debug.env` or the profile is not usable (§7.8) |
| `GET /api/debugs/{key}/report` | — | `{key, path, exists, markdown, modifiedAt?}` of `<data>/debug/reports/<KEY>.md` (§7.8) |
| `GET /api/debug/patterns`, `GET\|PUT\|DELETE /api/debug/patterns/{cluster}/{slug}` | — | List pattern frontmatter `{patterns, clusters}`; read, save (`{markdown}`, ≤ 256 KB) or delete one; PUT and DELETE rewrite `INDEX.md` (§7.8) |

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
  key TEXT PRIMARY KEY,              -- DEMO-1234
  summary TEXT, status TEXT, status_category TEXT, issue_type TEXT, project TEXT,
  url TEXT, updated_at TEXT,         -- Jira mirror, refreshed on board load
  account_id TEXT, workspace_id TEXT,
  base_branch TEXT, branch TEXT,
  repos TEXT,                        -- JSON array of repo rel-paths to isolate (B5)
  extra_info TEXT,
  card_dir TEXT,                     -- B5
  subtasks TEXT,                     -- JSON [{key, summary, status, statusCategory}], the user's sub-tasks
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
counters (name TEXT PRIMARY KEY, value INTEGER)  -- 'chat' → last CHAT-<n> handed out (never reused)
```

## 7. Key flows

### 7.1 Board (B1)
UI calls `/api/auth`; if the Keychain item is missing it shows the setup steps (create token at id.atlassian.com, `security add-generic-password -s claude-deck-jira -a <email> -w`). Otherwise `/api/board` runs the JQL (fields: summary, status, issuetype, project, updated, priority), upserts `cards`, and returns four fixed columns, always all of them: Todo (Todo), Developing (Developing), Testing (Ready for Test, Testing), Done (Reviewing, Done, Live). Names match case-insensitively; an unknown status falls back on its category (new → Todo, indeterminate → Developing, done → Done); Cancelled is dropped. Each issue carries its Jira `status` and `statusCategory`, and a card shows the status as a tag when it differs from the column name. The default JQL keeps Done/Live tickets updated in the last 14 days. Clicking a card opens the drawer with details.

Moving tickets: Execute moves a ticket in the Todo column to Developing, and a card in Developing has a "Ready for test" button (on the board card and next to the status in the drawer) that moves it to Ready for Test; neither asks for confirmation. `POST /api/cards/{key}/status` (`{"status": "Developing" | "Ready for Test"}`, nothing else) picks the transition whose target name matches, applies it and refreshes the mirror (409 when the workflow has no such transition). The UI moves the card to its new column at once; if Jira refuses, the board is refetched (the card returns) and a toast shows the error. Execute never fails because of Jira: its response carries `jiraError` instead. Resume and chats never move tickets.

Scope rules: cards are standard issues only (`issuetype.hierarchyLevel == 0`); epics are dropped. A sub-task from the JQL rolls up to its parent, which becomes the card (fetched with one `key in (...)` search when not in the result, whatever its status or assignee) carrying `subtasks` (the user's only, also stored in `cards.subtasks` and listed in the prompt). `mine` is true when the card itself matched the JQL. Each issue carries `sprint` (from the sprint field found via `/rest/api/3/field`, default `customfield_10020`): its active sprint, else its earliest future one, else `null`; a rolled-up parent without one takes its sub-tasks'. The response lists `sprints` (active first, then future by id). The toolbar sprint filter (Current sprint / each future sprint / Backlog / All tickets, saved in `localStorage`) filters on the client; it defaults to the current sprint, or All tickets when none is active, and hides empty columns. Needs you and sidebar counts ignore it.

### 7.2 Compose and execute (B2)
Drawer: account picker (default `defaultAccount`), workspace picker, repos (multi-select from discovery, used in prompt in B2 and for worktrees in B5), base branch (free text, default `master`), ticket branch (from template, editable), extra info textarea, knowledge (file upload + links), live prompt preview. Execute:

1. `uuid := new UUID`; tmux name `deck-<KEY>`; cwd = workspace path (B5: card dir).
2. Write `<data>/run/<KEY>-<uuid>.sh`:
   ```sh
   #!/bin/zsh -il
   export CLAUDE_CONFIG_DIR='/Users/you/.claude-work'   # omitted for the default account (~/.claude)
   export CLAUDE_DECK_CARD='DEMO-1234'
   export CLAUDE_CODE_SCROLL_SPEED='3'
   cd '/path/to/cwd'
   exec claude --session-id '<uuid>' -n 'DEMO-1234 · <summary>' --settings '{"autoMemoryDirectory":"<mem>"}' '/savvy-flow:savvy-flow <prompt>'
   ```
   (`-il` gives the login PATH under launchd, where `~/.local/bin` is otherwise missing. `CLAUDE_CODE_SCROLL_SPEED=3`: xterm.js sends one wheel report per notch, and fullscreen Claude Code otherwise scrolls one line per report.) `<mem>` is the workspace's real memory dir, `~/.claude/projects/<path with / as ->/memory`; every launch, resume and chat passes it, because account config dirs reach that dir through a symlink and Claude Code asks for permission to write through it.
3. Make sure the deck's tmux server runs (§7.6) and that it can list the cwd (`run-shell 'ls <cwd>'`); a macOS privacy denial answers 409 "the tmux host cannot read <cwd>: allow Claude Deck Tmux in System Settings › Privacy & Security › Files and Folders" before a restart kills anything. Then `tmux -L claude-deck new-session -d -s deck-<KEY> -x 200 -y 50 '<script>'`, then `set-option -t deck-<KEY> remain-on-exit on` and `window-size latest`.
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
Empty sections are omitted. The launch argument is `"/savvy-flow:savvy-flow " + prompt` when `savvyFlow` is true; otherwise the prompt alone.

Permission mode: card settings carry `permissionMode` (`cards.permission_mode`, empty = no flag, so the account default applies; otherwise one of `acceptEdits`, `auto`, `bypassPermissions`, `manual`, `dontAsk`, `plan`, else 400). When set, launch adds `--permission-mode <mode>` after `-n` (and it shows in the preview command). Resume uses the card's current mode, so switching mode then resuming takes effect. `sessions.permission_mode` records the mode of the last (re)start, then follows the `permission_mode` every hook payload carries (Shift+Tab, plan approval; `default` reads as Ask before edits), so it changes at the next hook event; it is returned on session rows and badges. The card's saved mode does not follow it. UI: a Mode select above the branches offers Auto (default) = empty, Ask before edits = `manual`, Edit automatically = `acceptEdits`, Plan mode = `plan`, Bypass permissions = `bypassPermissions` (`auto` and `dontAsk` are API-only); Bypass shows a red warning and Execute asks to confirm. The terminal toolbar shows a muted chip with the session's current mode label when it is not the default.

### 7.3 Status (B3)
Hook command added to `~/.claude/settings.json` (hub) for `SessionStart`, `UserPromptSubmit`, `PreToolUse` (matcher `ExitPlanMode` only, see §12), `PostToolUse`, `Notification`, `Stop`, `SessionEnd`, alongside the existing iTerm2 `it2` hooks:

```sh
curl -s -m1 -X POST -H 'Content-Type: application/json' -H "X-Deck: ${CLAUDE_DECK_CARD:-none}" --data-binary @- http://localhost:7777/hook >/dev/null 2>&1 || true
```

`claude-deck hooks install` merges these entries idempotently (never touches other hooks, backs up a changed file) into `~/.claude/settings.json` and into `settings.json` of every existing account dir (created on install when missing; uninstall leaves missing files alone). It then runs the optional `~/.claude/bin/sync-claude-accounts.sh` when present, even when every file was already current. The handler matches by payload `session_id`, then by recorded alias. For an unknown id it uses the `X-Deck` card key only for `SessionStart` with source `resume`/`clear`, recording the new id as an alias of the card's open session; every other event from an unknown id (e.g. a nested `claude -p` that inherited `CLAUDE_DECK_CARD`) is ignored with 204.

| Event | New status |
|-------|------------|
| SessionStart, source `startup` | running (the deck's launches carry a prompt) |
| SessionStart, source `resume`/`clear` | waiting (detail = "Your turn"), no notification |
| SessionStart, source `compact` | unchanged (mid-turn or `/compact` at the prompt) |
| UserPromptSubmit, PostToolUse | running |
| Notification | waiting (detail = message) |
| Stop | waiting (detail = "Your turn") |
| SessionEnd with reason `clear` or `resume` (`/clear`, `/resume` inside claude) | unchanged (the same claude keeps running) |
| Other SessionEnd, or tmux session gone on reconcile | done |

On a transition into `waiting`, if `notify` is on: `osascript -e 'display notification "<msg>" with title "<KEY> · claude-deck"'`. Every change publishes an SSE event; the UI invalidates queries.

The server reconciles at startup and every 30s: sessions not `done` whose tmux pane is missing or dead → `done` (SSE published). A launch whose pane dies within ~1s is marked `done` ("exited immediately").

Ending and removing sessions. Claude cannot quit itself, so asking it to "end the session" leaves it waiting at its prompt. The terminal toolbar has one **Stop**. While Claude waits with detail "Your turn" it calls `end`, which types `/exit` so claude exits cleanly (SessionEnd → done, resumable) and kills a claude still alive after 5s; it asks nothing. Otherwise (Claude busy, or a dialog that would take the typed text) it confirms, then calls `stop`, which kills tmux at once; a 409 from `end` (Claude got busy meanwhile) falls back to that confirm. In Compose, Execute reads **Restart** while the card's session is open: a confirm (with the Bypass warning when that mode is set) sends `restart: true`, the old session ends and a new one starts with the current prompt (Todo → Developing applies as for Execute). **Start again** (ended Sessions rows and the Sessions terminal toolbar) confirms, then sends the same `execute` with `restart: true`: a chat replays its first message, a ticket starts from its saved settings and prompt; it is the way out when Resume answers that the session never started a conversation. **Delete** (Sessions list rows, and next to the drawer's Session property) confirms, then removes every session of a ticket card from the deck, stopping a live one; worktrees, knowledge and Claude's transcripts stay. On a chat row Delete removes the chat as in §7.7.

### 7.4 Adhoc (B4)
"New ticket" form: project, issue type (from create-meta), summary, description (plain text → ADF paragraphs). Submit shows a confirm dialog listing exactly what will be created; only the confirm click calls `POST /api/jira/issues`, which sets `assignee.accountId` from `/myself`. The new key appears on the board and opens in the drawer. The drawer also offers "Move to…" (transitions), again behind a confirm dialog.

"Split into sub-tasks" (drawer Overview, Jira cards only) opens a dialog that calls `propose`: the server reads the issue (summary, description, every existing sub-task) and runs `claude -p --model sonnet --output-format json --json-schema … --tools "" --strict-mcp-config --no-session-persistence` with the card's account (else the default), prompt on stdin, 120 s timeout. The rules ask for one `[BE]` and one `[FE]` only when the ticket needs that side, one `[QE] Kiểm thử`, a large part split into 2-3 and never finer, nothing an existing sub-task covers; each row is a generic summary (tag + at most 6 words, never the ticket title) and a description of 2-5 `- ` lines holding the details, both in Vietnamese. Up to 8 rows with one-line summaries and descriptions up to 4000 bytes are accepted; anything else is a 502. Rows are editable (summary, description, Assign to me, remove, add, Propose again); `[QE]` rows start unassigned. Review shows a confirm listing every row and its assignee; only the confirm calls `POST /subtasks`, which creates each row as the project's sub-task type with `parent` set and the description as ADF paragraphs, assigned to `/myself` when `assignToMe`. A Jira error stops the run (502 with the rows already `created`), and the dialog drops those rows so a retry never duplicates them.

### 7.5 Isolation (B5)
When the card has repos selected and isolation on, Execute first builds `<cardsDir>/<KEY>/` mirroring the workspace:
- each selected repo → `git -C <real repo> worktree add <cardDir>/<rel> -b <branch> <base>` (or without `-b` if the branch already exists; fetch is not run automatically);
- every other top-level entry (other repo symlinks, `CLAUDE.md`, `.claude/`, `docs/`, `tasks/`, group dirs' non-selected children) → symlink to the workspace original;
- cwd = card dir; `--settings '{"autoMemoryDirectory":"<workspace memory dir>"}'`.
Cleanup (`POST /cleanup`, also run by a background job 1 min after start, then every 6 h, for cards whose ticket is in a Done status category): for each worktree, require `git status --porcelain --untracked-files=all` empty, no ignored files outside generated dirs (`node_modules/`, `dist/`, `build/`, `bin/`, `out/`, `target/`, `coverage/`, `.next/`, `.turbo/`, `.cache/`, `tmp/`), an upstream, and `git rev-list @{u}..HEAD` empty; then `git worktree remove` (never `--force`). New ticket branches are created with `--no-track`, so "upstream set" means the ticket branch was pushed. Anything else is kept and reported. The card dir is removed only when nothing but symlinks and empty dirs remain. Resuming a session whose card dir was cleaned rebuilds it first (or refuses).

### 7.6 Autostart (B6)
Default is on demand: `claude-deck open` starts `serve` detached (new session, log appended to `~/Library/Logs/claude-deck.log`) when health does not answer, then opens the UI in the default browser (`open <url>`); `claude-deck stop` and the sidebar "Stop deck" call `POST /api/shutdown` (202, then graceful shutdown; tmux sessions keep running). `make app` wraps `open` in `Claude Deck.app`. Login autostart is optional: `claude-deck install` writes the LaunchAgent plist (`RunAtLoad`, `KeepAlive`, `AbandonProcessGroup` so tmux survives restarts, stdout/stderr → log), copies the binary to `~/.local/bin/claude-deck` and `launchctl bootstrap`s it. `claude-deck uninstall` reverses it. "Open in iTerm" runs AppleScript creating an iTerm window with `tmux -CC attach -t deck-<KEY>`.

**Tmux host.** Every session runs on the deck's own tmux server (`-L claude-deck`), never the user's default server. macOS grants ~/Documents access to the app responsible for a process, so a server started from another app (Claude desktop, a terminal) loses that access when that app restarts and every new pane fails with EPERM. The server is therefore hosted by `~/Applications/Claude Deck Tmux.app`: an `osacompile` applet (bundle id `local.claude-deck.tmux`, `LSUIElement`, ad-hoc signed) whose script sets `LANG`, `COLORTERM` and `SSH_AUTH_SOCK` (from `launchctl getenv`) and starts `tmux -L claude-deck -D` in the background. It is a stay-open applet (`osacompile -s`): `on idle` checks the server every 15s and quits once it is gone, so the app lives as long as the server, and `on quit` (restart, log out, Quit) runs `kill-server`, so the applet never holds up a restart. When the whole server is gone, reconcile marks the open sessions `done` with detail `Interrupted` (a session that ends on a live server keeps its detail). At startup, once the server runs, the deck resumes each card's latest session that is `Interrupted` or still open without tmux, through the same path as Resume; one with no conversation loses the mark, and a failed resume becomes `Interrupted · resume failed: …`, so the next start does not retry it. Sessions the user stopped are never resumed this way. With the on-demand deck this happens when the deck is opened; `claude-deck install` makes it happen at login. The deck opens it with `open -g -j` at startup and before each launch when `display -p '#{pid}'` gets no answer, then waits up to 5s. It opens the host with a minimal environment (`HOME`, `USER`, `LOGNAME`, `SHELL`, `PATH`, `TMPDIR`): `open` hands the caller's environment to the app, and the server's global environment reaches every pane. At startup and before each launch the deck also unsets from that global environment what a parent Claude Code session exports (`CLAUDECODE`, `CLAUDE_CODE_*`, `CLAUDE_AGENT_SDK_*`, `CLAUDE_EFFORT`, `CLAUDE_PID`, `CLAUDE_PREVIEW_*`, `CLAUDE_DECK_DATA_DIR`); with those claude runs as that session's child (entrypoint `claude-desktop`, no `ai-title`). Running panes keep the environment they started with; the login shell of each launch script adds the user's own exports afterwards. `make install-tmux-host` (`tools/tmuxhost/install.sh`) builds it only when missing or when its script changed (a `ClaudeDeckScript` stamp in `Info.plist`), because a rebuild changes the signature and can drop the Documents permission; `make install-app` never touches it. `claude-deck tmux-host status` reports the server, its sessions and Documents access; `claude-deck tmux-host stop` kills the server (ending every deck session) and the applet exits. After `brew upgrade tmux`, stop the host and resume sessions, since an older server does not talk to a newer client.

### 7.7 Chats
A chat is a ticket-free session in a workspace, stored as a local card: key `CHAT-<n>` (n from `counters`), `project = 'LOCAL'`, summary = the chat name (left empty: the stand-in `<workspace id> chat <n>` until Claude titles the conversation), the first message in `extra_info`, no repos, isolation off. `POST /api/chats` (optional `permissionMode`, validated and saved on the chat card as in §7.2; optional `model`, one of the `--model` aliases `fable`, `opus`, `sonnet`, `haiku` or empty for the account default, saved on the chat card; optional `effort`, one of `low`, `medium`, `high`, `xhigh`, `max` or empty, saved the same way) launches `claude --session-id <uuid> [-n <name>] [--permission-mode <mode>] [--model <model>] [--effort <level>] --settings <memory dir> [<message>]` in the workspace dir (no `/savvy-flow` prefix, no Jira URL; `-n` only when a name was given); an empty message starts claude at its prompt. Without `-n`, Claude Code titles the conversation itself and appends `{"type":"ai-title","aiTitle":…}` lines to the transcript (it writes none for a session named with `-n`). On a `Stop` or `Notification` hook of a chat still carrying the stand-in name, the deck finds the transcript as Resume does (session id and aliases, never the hook's `transcript_path`), takes the last non-empty `aiTitle` flattened to one line of at most 255 bytes, renames the card and publishes it; a name given at creation or by Rename is never replaced. tmux name, terminal bridge, hooks, stop and resume work as for tickets; resume and Start again pass the chat's `--model` and `--effort` again; resume adds `-n <name>` so a rename shows on the next resume, except while the chat still has the stand-in name; Start again relaunches the chat with its first message. Local cards never reach Jira: `GET /api/cards/{key}` answers from the DB (`status`/`type` `Chat`, empty URL), the board and auto-cleanup skip `CHAT-` keys, transitions return 400. `GET /api/sessions` rows carry `kind: chat | ticket`. Delete stops the chat's tmux session if it runs, then removes the card and its sessions, aliases, prompts and knowledge rows; Claude's transcripts stay on disk. UI: "New chat" in the Sessions list header and the sidebar opens the dialog (workspace, preselected in a workspace view; account, mode, model, effort, optional name and first message) and selects the new chat at `#/sessions/<KEY>`, or at `#/workspaces/<id>/<KEY>` when started in the viewed workspace; chat rows show Chat + workspace tags (the workspace tag is hidden in a workspace view) with Rename and Delete (a running chat is stopped first); "Needs you" lists waiting chats and opens them in the Sessions view.

### 7.8 Debug sessions
A debug session is a local card `DEBUG-<n>` (counter `debug`, `project = 'LOCAL'`, `issue_type = 'Debug'`, `cards.debug_service` and `cards.debug_env`, migration `0010`) that runs like a chat (§7.7: no Jira, skipped by the board and auto-cleanup, rename and delete through `/api/chats/{key}`). `config.json` key `debug`: `envFile` (default `<data>/debug.env`), `skill` (the launch prefix, e.g. `/ghn-debug`; empty sends the prompt alone) and `services` (`[{id, cluster, workspace}]`; empty turns debug mode off and hides its UI). The deck treats `cluster` as an opaque name: where a cluster's logs live is the skill's business.

**Credentials.** `debug.env` holds `KEY=VALUE` lines (blank lines, `#` comments, an optional `export `, single or double quotes; never shell-evaluated). It must be a regular file owned by the user with no group/other bits (`chmod 600`), else every debug launch answers 409. Names follow `<CLUSTER>_<ENV>_<NAME>` (cluster upper-cased, non-alphanumerics → `_`). A session gets only its profile's variables with the prefix stripped (`ONLINE_PROD_HRM_MONGO_URI` → `HRM_MONGO_URI`); a stripped name that is reserved (`PATH`, `HOME`, `SHELL`, `USER`, `LOGNAME`, `TMPDIR`, `IFS`, `ENV`, `ZDOTDIR`, or starting `CLAUDE`, `DEBUG_`, `DYLD_`, `LD_`, `ANTHROPIC_`) refuses the launch; an empty profile answers 409. Values never reach the launch script, `prompts`, the prompt or any response: the deck writes them to `run/<KEY>-<id>.env` (0600, shell-quoted), the script sources and deletes that file before `exec claude` (removed by the deck when tmux fails to start), and resume and Start again write it again. The script also exports `DEBUG_SERVICE`, `DEBUG_CLUSTER`, `DEBUG_ENV`, `DEBUG_PATTERNS_DIR` and `DEBUG_REPORT_FILE`. `GET /api/config` carries `debug: {services, envs, envFile, profiles: {"<cluster>/<env>": [names]}, error?}`.

**Launch.** `claude --session-id <uuid> -n <name> [--permission-mode] [--model] [--effort] --add-dir <data>/debug --settings <memory dir> '<skill> <prompt>'` in the workspace (default the service's); `--add-dir` is variadic, so `--settings` always follows it. Resume uses `claude --resume <conversation> -n <name> … --add-dir <data>/debug --settings …`. The name is `<service> <env>: [<ticket> ]<first line of the description>` (≤ 120 bytes). The prompt states service, cluster and env, the description (with `Ticket: <jira url>/browse/<KEY>` first when a ticket was given), the credential names, `$DEBUG_PATTERNS_DIR` and `$DEBUG_REPORT_FILE`, and on prod that the session is read-only.

**Reports and patterns.** Files under `<data>/debug/`: `reports/<KEY>.md` written by the session, `patterns/<cluster>/<slug>.md` (slug `^[a-z0-9][a-z0-9-]{0,80}$`, cluster must be configured) with frontmatter `title`, `services`, `symptoms`, `first_seen`, `last_seen`, `seen_in` (inline `[a, b]` or `- item` lists), and `patterns/INDEX.md` with one line per pattern `- <cluster> · <services> · <symptoms> → <cluster>/<slug>.md`. The skill writes a pattern only after the user agrees in the chat.

**UI.** "New debug" in the sidebar and the Sessions header (service, Test/Prod, workspace from the service, account, mode, model, effort, optional Jira key, bug description; shows the profile's variable names or what is missing). Debug rows carry a Debug tag and the env (prod in red). The terminal toolbar of a debug session has **Report** → `#/debug/<KEY>/report` (markdown, lazy-loaded with the plan view's renderer). Sidebar **Debug patterns** → `#/patterns[/<cluster>/<slug>]`: search and cluster filter, the pattern rendered without its frontmatter, Edit (raw markdown, Save) and Delete (confirm).

## 8. Definition of done (MVP)

- B1: with the token in the Keychain, `make run` shows the user's assigned, not-done tickets grouped by status; without it, the setup steps.
- B2: Execute from a card starts `claude` in tmux with the composed prompt; the session is typeable in the drawer; `tmux ls` shows `deck-<KEY>`; restarting the backend and reopening the card reattaches.
- B3: when Claude asks for permission or ends its turn, the card badge flips to Waiting within ~1s and a macOS notification appears; Sessions view shows all live terminals (tabs + grid) and resumes ended ones.
- B4: an adhoc ticket created from the form exists in Jira assigned to the user and can be executed.
- B5: two cards in the same workspace run in parallel, each on its own branch in its own worktree; cleanup removes only clean, pushed worktrees.
- B6: after login the deck is up at `localhost:7777` without manual start.

## 9. UI design

Source of truth: `docs/design/mockup.html` (open it in a browser; the pill at the bottom switches views) for layout and components, direction B of `docs/design/directions.html` (Daylight colour; its Simulate button plays the motion) for column colour and motion, and direction A of `docs/design/chrome.html` for the sidebar and header. Implement its tokens, layout and components in React; copy CSS values from it rather than inventing new ones. References it was built from (Mobbin): incident.io and hilos boards, Plain and Lightfield side panels, Devin and Cursor session/terminal layouts.

- **Look**: light and neutral (Geist + Geist Mono, bundled via the `geist` npm package or `@fontsource/geist*`, no network fonts). Session state keeps its colours: Running blue, Waiting amber, Ended green, no session = nothing. Board columns get a light tint and a 3px top bar by position (slate, indigo, amber, green, then repeat), not by Jira category. Sidebar workspaces and accounts with live sessions show a beating dot next to the count (amber when one waits, else blue); the brand mark has a blue dot while any session runs; Sessions group headers carry a bar in their state colour. Terminals are dark panels.
- **Shell**: 224px sidebar (My tickets, Sessions with "N need you", workspaces with live counts (a row opens that workspace's sessions, highlighted while shown; its … menu keeps the actions), accounts with live counts (login email as tooltip; "no hooks" instead of the count for an account whose settings lack the deck's hooks, with a hint to run `claude-deck hooks install`; the account pickers in Compose and New chat flag it too), Jira connection at the bottom) on the grey page with no divider, the app icon as logo and the active item as a white pill; the main area is a white panel with 10px rounded corners and an 8px gap to the window edges, every view inside it, with a 52px toolbar (title, count in a grey pill). A button at the end of the brand row hides the sidebar to a 48px rail (logo, show button, My tickets, Sessions with a dot while someone needs you, New chat); the choice is kept in `localStorage`. On the board, `/` (outside inputs and terminals) focuses Search tickets. The tab icon is the app icon (`web/public/favicon.svg`) with a corner dot kept live: amber while a session waits, blue while one runs, none when idle; the tab title stays `claude-deck`.
- **Board**: "Needs you" panel above the columns listing every waiting session (key, title, what Claude asks, workspace/account tags, age, Open). Columns per Jira status with a status icon and count; cards show type icon + key, session state pill (top-right), 2-line title, then workspace/account tags or priority, and age.
- **Card panel**: slides over the board from the right. Narrow (620px) = ticket header, properties (Status, Session, Account, Workspace, Branch), tabs Overview / Compose. With a live or ended session it widens to ~1040px and shows the terminal on the right with a toolbar (state, tmux name, mode, Plan, Stop/Resume); Review lives only in the Sessions view toolbar, since the panel header already has Review and Open in Terminal. Dragging the panel's left edge resizes it (the widths with and without the terminal are kept apart, and the panel leaves 80px of the board); dragging the line between card and terminal resizes the card column (card at least 300px, terminal 360px); a double-click on either resets it; the widths live in `localStorage` and apply to every card. While a size changes, xterm refits every frame but tells tmux its size only after 100 ms of quiet, so Claude redraws once. Compose: repo chips, root + ticket branch, extra info, knowledge list + drop zone, prompt preview, sticky Execute.
- **Sessions**: left list grouped Needs you / Running / Ended (ended rows offer Resume and Start again; an ended session's terminal area shows its last messages from `GET /api/sessions/{id}/tail` above Resume and Start again, or says it never started a conversation and offers only Start again, Execute in the card drawer); right a dark area with one tab per open session and a Tabs / Grid toggle (grid = `repeat(auto-fit, minmax(420px, 1fr))` of live terminals). A workspace view (`#/workspaces/<id>`, the selected session at `#/workspaces/<id>/<KEY>`; opened from the sidebar workspace row) is the same screen limited to that workspace's sessions, list, tabs and grid alike, with the workspace (colour square, id, count) as the list title and an "All sessions" link back to `#/sessions`.
- **Confirm dialogs** (create ticket, transition, stop, cleanup) and the missing-token setup screen follow the same tokens: white surface, 8px radius, one primary (near-black) button.
- **Motion** says what Claude is doing and what just changed, through `motion` (layout, enter/exit) and CSS (looping state effects): the board's cards rise in one after another when it opens; a card changing column slides there; cards lift 2px on hover and buttons shrink on press; Running pills ping, Ended pills draw a tick, a pill pops once when its state changes; Running cards and Sessions rows have a light sweeping their top edge, Waiting ones an amber border that breathes; counters roll; Needs you rings its bell when the count rises and slides new rows in; the toast springs up. The panel slide stays 160ms. Terminals are never animated. `prefers-reduced-motion` turns all of it off.

## 10. Workspace management
Workspaces can be added, edited and removed from the UI; claude-deck rewrites only the `workspaces` key of `config.json` (atomic temp file + rename). API: `POST /api/workspaces/preview` `{path}`, `GET /api/workspaces/suggestions` (sibling dirs of configured workspaces that hold repos), `POST /api/workspaces` `{path, id?, branchTemplate?}` → 201 `{workspace, warning?}`, `PATCH /api/workspaces/{id}` `{branchTemplate}`, `DELETE /api/workspaces/{id}` → 204, or 409 while sessions are live. SSE event `config` refreshes pickers. A card whose workspace was removed gets a 400 on preview/execute asking to pick another.

## 11. Review and open
**Review** (`GET /api/cards/{key}/review`, package `internal/review`, read-only git with `GIT_OPTIONAL_LOCKS=0`): for each repo in the card's settings (none → the transcript lookup below), the working dir is its worktree in the card dir if present, else the repo's real path; base = `origin/<baseBranch>` if that ref exists, else `<baseBranch>`; ticket branch = saved branch or the workspace template. When the working dir is on the ticket branch the diff runs from `merge-base(base, HEAD)` to the working tree (staged + unstaged) plus untracked files (`ls-files --others --exclude-standard`, shown as added); otherwise `merge-base..ticket` only, with a note that uncommitted changes are not shown. `scope=unpushed` (default `branch`, anything else 400) starts the diff where the branch meets its upstream (`<branch>@{upstream}`, else `origin/<branch>` when it exists): `merge-base(upstream, branch)`, never before the merge base; commits are `start..branch`, ahead/behind still count against the base, uncommitted changes stay, and the repo carries `upstream` and `start`; a branch with no upstream shows the whole branch with a note that it has not been pushed. A missing ticket or base branch yields a note and no files. A chat has no repo settings: its repos are the git work trees (`rev-parse --show-toplevel`) of the absolute paths that `Edit`, `MultiEdit`, `Write` and `NotebookEdit` calls wrote to, read from every transcript of its sessions and their aliases (a `/clear` or `/resume` inside claude adds one) and their `subagents/*.jsonl`, plus the work trees of absolute dirs its `Bash` calls enter with `cd [-L|-P]` or point `git -C` at, which show only when the diff has commits or files (a repo that was only read stays hidden); each is diffed on its checked-out branch against the root branch of the card whose card dir holds it (`<cardsDir>/<KEY>/…` → that card's base branch, else `master`; detached HEAD → a note), tabs are labelled by dir name (with the parent dir when two collide), and Open in VS Code accepts only those labels; no such repo → `{repos: [], note}`. A ticket with no repos picked uses the same lookup over its own sessions, keeping only repos checked out on a branch that names the key as a whole token (`feature/BO-6007-…`, not `BO-60071`), since a ticket session may enter other tickets' worktrees; these are diffed against the card's base branch (else `master`). Per repo: branch, base, merge base, ahead/behind, `uncommitted`, up to 100 commits (`base..ticket`) and files `{path, oldPath?, status A|M|D|R, additions, deletions, binary, truncated, patch}` from `git diff --numstat` + `git diff -M --unified=3` split per file on `diff --git`; patches are capped at 200 KB per file and 3 MB per repo. **Send** pastes the message as one bracketed paste (`load-buffer` → `paste-buffer -p -d` → `send-keys Enter`), refuses with 409 unless `deck-<KEY>` is alive, and records it in `prompts` with command `review`. **UI** `#/review/<KEY>` in the main area: header (Back to card, an Unpushed / Whole branch switch remembered in localStorage and defaulting to Unpushed, Refresh, Open in VS Code for the repo), repo tabs, summary + collapsible commits, file list as a folder tree (folders first, a folder holding only one folder merged into one row, click to collapse; file rows show status, name, +/−, Viewed) beside unified diffs in the same order; clicking a line number adds a line comment; comments, the general comment and Viewed marks live in localStorage per card; "Send to Claude" builds `Review comments for <KEY>:` / `- <repo>/<path>:<line> — <comment>` / general comment / `Please address these.`
**Open** (`POST /api/workspaces/{id}/open`, `POST /api/cards/{key}/open` `{app, repo?}`): the dir is resolved server-side — workspace path; card → card dir if it exists, else workspace path; with `repo` → that repo's worktree in the card dir, else its real path. `vscode` runs `open -a "<…>/Visual Studio Code.app" <dir>` (looked up in `/Applications` and `~/Applications`; 404 when missing); `terminal` runs `open -a iTerm <dir>` when `/Applications/iTerm.app` exists, else `open -a Terminal <dir>`. Entry points: card panel header, Sessions view terminal toolbar ("Review"), workspace row menu.

**Terminal links**: cmd+click in a deck terminal opens what is under the pointer; a plain click still goes to Claude Code. Links are OSC 8 hyperlinks (http(s) and `file://` only) and plain text matched in the line: `http(s)://` URLs, paths starting with `~/` or `./` or containing `/`, and `name.ext:line`, each with an optional `:line[:col]`. URLs open in a new browser tab. Paths go to `POST /api/cards/{key}/open-path`, the one open endpoint that takes a path from the client: `~/` expands to home, a relative path resolves against the card's latest session cwd (else card dir, else workspace), the file must exist (404), and the server only ever runs `open vscode://file/<abs>:<line>:<col>` (when VS Code is installed and the path is a file) or `open -R <abs>` (Finder reveal), never `open <path>`, so nothing named by the path is executed.

## 12. Plan review
Claude's plan mode asks for approval in the terminal, which has no inline comments. The deck shows the plan with line comments and sends them back as feedback; approving stays in the terminal.

**Capture.** The `PreToolUse` hook (matcher `ExitPlanMode`, async like the others) carries `tool_input.plan`: the handler stores it on the session (`sessions.plan`, `plan_at`, `plan_pending = 1`, migration `0007`, capped at 200 KB) and publishes the session; it does not change the status (the approval `Notification` that follows moves it to waiting). The approval dialog blocks every tool and prompt, so `PostToolUse` (any tool, including ExitPlanMode once approved), `UserPromptSubmit`, `Stop` and `SessionEnd` clear `plan_pending`; so do a session ending, a resume and closing a card's sessions. Session rows and badges carry `planPending` and `hasPlan`. After upgrading, re-run `claude-deck hooks install` to add the `PreToolUse` entry.

**API.** `GET /api/cards/{key}/plan` → `{sessionId, plan, at, pending, summary, kind}` for the card's latest session (404 without a plan); `pending` is true only while the session waits with the plan pending. `POST /api/cards/{key}/plan/feedback` `{message}` (20 KB cap, same lock as review send) answers 409 unless the plan is pending, the session is waiting and `deck-<KEY>` is alive (Escape would otherwise interrupt a working Claude); it sends `Escape` (closes the dialog, Claude keeps planning), waits ~300 ms, pastes the message as one bracketed paste with Enter, clears `plan_pending` and records the prompt with command `plan`.

**UI.** `#/plan/<KEY>`: header (Back to card, or to the chat in the Sessions view; a "Waiting for your approval" badge; Refresh), the plan rendered as markdown (`react-markdown` + `remark-gfm`: headings, lists, tables, task lists, code; raw HTML shows as text; links open in a new tab; the view is lazy-loaded), where selecting text shows a Comment button and a + beside each block (paragraph, heading, list item, code block, table) comments on the whole block; the comment box opens under the block, quoting the selection or the block text (whitespace collapsed, 200 characters), and commented blocks get a left mark. Each block carries its source position, so a comment stores `{line, at: "line:column", quote, text}`; and a Feedback panel (comments listed by quote, a click scrolls to the block; general comment; "Send feedback", enabled only while pending). Comments live in localStorage per card and plan hash, so a revised plan starts clean. The message is `Feedback on the plan:` then, per comment in line order, `> <quote>` and the comment, then the general comment. Entry points: a "Plan" button in the terminal toolbar whenever the session has a plan (highlighted while waiting), "Review plan" in Needs you, and a "Plan to review" tag on the board card.
