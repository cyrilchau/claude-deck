# claude-deck — Plan

Source of truth for scope: `docs/SPEC.md`. Each phase ends demoable; a phase closes with a `savvy-reviewer` pass (it also runs `make check`). Commit locally after each accepted task; never push.

Green command for every task: `make check` (= `go vet ./...`, `gofmt -l` empty, `go test ./...`, `npm --prefix web run typecheck`, `npm --prefix web run lint`, `make build`).

Status legend: `[ ]` todo · `[~]` in progress · `[x]` accepted (commit hash).

## B1 — Skeleton + read-only Jira board

### 1. Scaffold project — Medium — after: none — [ ]
Go module `claude-deck` (Go 1.25) with the layout in `filemap.md`: `cmd/claude-deck/main.go` (subcommands: `serve` default, later `hooks install`, `install`, `uninstall`), `internal/config` (load/seed `config.json` with SPEC §4 defaults, `~` expansion, data/log paths, `CLAUDE_DECK_DATA_DIR` override for tests), `internal/store` (open `deck.db` with `modernc.org/sqlite`, WAL, embedded migrations runner, `0001_init.sql` with the **full** SPEC §6 schema), `internal/server` (ServeMux, middleware for SPEC §5 hard constraints 1–3, `GET /api/health`, embedded `dist/` with SPA fallback, route registration through `init()`-time registrars in `routes_<area>.go` files so parallel tasks never edit a shared file), `internal/events` (pub/sub + `GET /api/events` SSE with keepalive). `web/`: Vite 7 + React 19 + TS strict + Tailwind v4 + TanStack Query + ESLint, tokens from SPEC §9 in `src/styles/tokens.css`, `src/api/client.ts` fetch wrapper that always sends `X-Deck: ui`, Vite dev proxy `/api`, `/ws`, `/hook` → `:7777`, build output to `../internal/server/dist`. `Makefile`: `dev` (Go + Vite), `build` (web then `go build -o bin/claude-deck ./cmd/claude-deck`), `run`, `test`, `lint`, `check`. Verify: `make check`, then `./bin/claude-deck` serves the shell page at `http://localhost:7777` and `curl -s localhost:7777/api/health` → `{"ok":true,...}`; a POST without `X-Deck` → 403; `Host: evil.com` → 403.

### 2. Jira client and board API — Medium — after: 1 — [ ]
`internal/keychain` (`security find-generic-password -s <svc>` parsing `"acct"<blob>=` for the email, `-w` for the token; typed `ErrNotFound`), `internal/jira` (client with basic auth, 15s timeout, error type that never includes the auth header; `Myself`, `Search` on `GET /rest/api/3/search/jql` with `nextPageToken` paging and fields summary,status,issuetype,project,updated,priority; `Issue(key)` with `renderedFields` or ADF→text converter covering paragraph, heading, bulletList, orderedList, codeBlock, text marks, hardBreak, mention, inlineCard, mediaSingle placeholder), routes `GET /api/auth`, `GET /api/board` (upsert `cards`, group into columns per SPEC §7.1, attach latest session badge), `GET /api/cards/{key}`. Unit tests with `httptest` fake Jira (paging, 401 → `{ok:false, reason:"token rejected"}`, missing Keychain item → `reason:"no token"`), ADF converter table tests. Verify: `make check`; after the user stores the token, `curl -s localhost:7777/api/board | jq '.columns[].name'` lists real statuses.

### 3. Board UI and drawer — Medium — after: 1 (parallel with 2, contract below) — [ ]
Implements SPEC §9 board, top bar, missing-token setup screen and the drawer shell with the **Ticket** tab only (Compose/Terminal tabs present but show "Available in the next phase"). Uses TanStack Query against the contract: `GET /api/auth` → `{ok, email, displayName, accountId} | {ok:false, reason}`; `GET /api/board` → `{columns:[{name, category, issues:[{key, summary, type, priority, url, updated, session?:{id, status, detail, startedAt, accountId, workspaceId}}]}], fetchedAt}`; `GET /api/cards/{key}` → `{issue:{key, summary, status, type, url, description}, card:{...}, sessions:[], knowledge:[]}`. Hash routing (`#/board`, `#/card/KEY`, `#/sessions`). SSE hook `useDeckEvents()` invalidating queries on `card`/`session` events (no-op until B3 emits them). Verify: `make check`; with task 2 merged, the real board renders; screenshot reviewed by the orchestrator.

## B2 — Composer, pickers, tmux launch, terminal

### 4. Workspaces and composer API — Medium — after: 2 — [ ]
`internal/workspace` (discover repos per SPEC §4/§5: symlinks to git dirs, recurse into plain group dirs; return `{rel, name, realPath, defaultBranch}`; slug with Vietnamese folding; branch template render; memory path-key), `internal/composer` (prompt template SPEC §7.2, launch argv, display command with POSIX single-quote escaping), routes `GET /api/config`, `PUT /api/cards/{key}`, `GET /api/cards/{key}/preview`, `POST /api/cards/{key}/knowledge` (multipart, 50 MB cap, base-name sanitising, writes `<workspace>/tasks/<KEY>/context/`), `DELETE /api/cards/{key}/knowledge/{id}`, link entries via `PUT`. Tests: discovery against a temp tree with symlinks and nested group dirs; slug cases (`"Sửa lỗi đồng bộ"` → `sua-loi-dong-bo`); quoting round-trip through `sh -c 'printf %s "$1"'`. Verify: `make check`; `curl localhost:7777/api/config | jq '.workspaces[] | {id, repos: [.repos[].rel]}'` lists bee's `platforms/...` repos.

### 5. Tmux sessions and terminal bridge — Careful — after: 2 (parallel with 4; owns `internal/tmux`, `internal/term`, `routes_sessions.go`) — [ ]
`internal/tmux` (name `deck-<KEY>`, write launch script SPEC §7.2 mode 0700, `new-session -d -x 200 -y 50`, set `remain-on-exit on` + `window-size latest`, `HasSession`, `KillSession`, `ListSessions`), `internal/term` (WS handler `/ws/term/{key}`: spawn `tmux attach-session -t deck-<KEY>` under `creack/pty` with `TERM=xterm-256color`, binary frames both ways, text frame `{"type":"resize",...}` → `pty.Setsize`, close PTY on WS close without killing tmux), `POST /api/cards/{key}/execute` (uses composer from task 4 through an interface `Composer` so the two tasks can merge in either order; inserts `sessions` + `prompts`), `POST /api/sessions/{id}/resume`, `POST /api/sessions/{id}/stop`, `GET /api/sessions`, startup reconcile. Tests: tmux integration tests behind `testing.Short()` skip using a private socket (`tmux -L deck-test`) — the code must accept a socket name option for that. Verify: `make check`; manual: `curl -X POST -H 'X-Deck: t' localhost:7777/api/cards/<KEY>/execute` → `tmux ls` shows `deck-<KEY>`; `websocat`-free check via a Go test client attaching and reading bytes.

### 6. Composer and terminal UI — Medium — after: 4, 5 — [ ]
Compose tab (SPEC §9: account/workspace pickers, repo multi-select, base branch, ticket branch, extra info, knowledge upload + links list, live preview from `/preview`, `Execute`), Terminal tab (xterm.js + fit addon, theme from tokens, reconnect with backoff, resize messages on fit), strip row 3 badges. Verify: `make check`; manual demo: Execute from a real card, type into Claude in the drawer, reload page → reattaches.

**B2 review**: `savvy-reviewer` + `savvy-security` (launch script quoting, uploads, WS origin).

## B3 — Status hooks, notifications, Sessions view

### 7. Status hooks and notifier — Medium — after: 5 — [ ]
`internal/hooks`: `POST /hook` (requires `X-Deck`; decode payload `{session_id, hook_event_name, message?, cwd, transcript_path}`; match session by id, fallback card key from header; store capped `hook_events` (last 500); state machine SPEC §7.3; publish SSE; notify via `osascript` on transition into waiting, args passed as argv not interpolated). `claude-deck hooks install`: idempotent merge of the SPEC §7.3 hook command into `~/.claude/settings.json` for the six events, preserving existing entries (the `it2` hooks), writing a `.bak-<timestamp>` first, then running `~/.claude/bin/sync-claude-accounts.sh`; `--dry-run` prints the diff. Tests: state machine table, merge idempotency on a fixture copy of settings.json. Verify: `make check`; `claude-deck hooks install --dry-run`; then real install, and a launched card flips Running → Waiting when Claude asks for a permission.

### 8. Sessions view and live badges — Medium — after: 6, 7 — [ ]
Sessions view per SPEC §9 (tabs + grid of live terminals reusing the Terminal component, ended list with Resume), top-bar waiting chip, strips update live from SSE. Verify: `make check`; manual: two sessions visible in grid, one flips to Waiting with notification.

**B3 review**: `savvy-reviewer` + `savvy-security` (hook endpoint, settings merge).

## B4 — Adhoc issues and transitions

### 9. Adhoc issue and transitions API — Medium — after: 2 — [ ]
`jira`: projects list (`GET /rest/api/3/project/search?orderBy=lastIssueUpdatedTime`... limited to projects the user can create in), issue types via `GET /rest/api/3/issue/createmeta/{project}/issuetypes`, `CreateIssue` (summary, issuetype id, project key, ADF description from plain text paragraphs, `assignee.accountId` = myself), transitions list/apply. Routes per SPEC §5. Tests with fake Jira asserting the exact request bodies. Verify: `make check` (no live writes in tests).

### 10. Adhoc form and transition UI — Medium — after: 9, 8 — [ ]
`New ticket` modal (project, issue type, summary, description) → confirm dialog showing exactly what will be created → on success refresh board and open the new card's Compose tab. Drawer "Move to…" menu → confirm dialog → apply. Verify: `make check`; manual: the user creates one real adhoc ticket via the confirm click.

**B4 review**: `savvy-reviewer`.

## B5 — Per-card worktree isolation

### 11. Per-card worktree isolation — Careful — after: 5 — [ ]
`internal/isolation` per SPEC §7.5: build card dir (mirror top-level + group dirs, worktrees for selected repos, symlinks for the rest), idempotent re-run, branch exists/absent handling, refuse if branch is checked out elsewhere with a clear error, cleanup with clean+pushed checks, `POST /api/cards/{key}/cleanup`, execute switches cwd to card dir and adds `--settings autoMemoryDirectory`, cleanup attempt when board refresh sees Done category. Tests on temp git repos (bare remote + clone) covering: create, re-run, dirty → kept, unpushed → kept, clean+pushed → removed. Verify: `make check`; manual: two cards in bee-workspace running in parallel on different branches.

### 12. Isolation UI and cleanup — Light — after: 11, 10 — [ ]
Compose tab "Isolate selected repos" toggle (default on when repos are selected), card dir path display, worktree status list, `Clean up` button with confirm and per-repo result. Verify: `make check`.

**B5 review**: `savvy-reviewer` + `savvy-security` (git commands, path handling).

## B6 — Autostart and iTerm

### 13. Launchd autostart and iTerm — Medium — after: 5 — [ ]
`internal/launchd`: `claude-deck install` (copy binary to `~/.local/bin/claude-deck`, write `~/Library/LaunchAgents/vn.ghn.claude-deck.plist` with `RunAtLoad`, `KeepAlive`, `AbandonProcessGroup`, `ProcessType Interactive`, log paths, `launchctl bootout` then `bootstrap gui/<uid>`), `uninstall`, `status`. `POST /api/cards/{key}/open-iterm` via `osascript` (script passed on stdin, card key validated). Terminal toolbar + Sessions tile button. Verify: `make check`; manual: `claude-deck install`, `launchctl print gui/$(id -u)/vn.ghn.claude-deck` shows running, kill the process → relaunches, tmux sessions survive; "Open in iTerm" opens the tmux -CC window.

**B6 review + close**: `savvy-tester` full pass (`make check` + manual checklist from SPEC §8), `savvy-reviewer` on the B6 range.

## Defaults taken (not in the approved spec)

1. Hooks also include `UserPromptSubmit` and `PostToolUse` so a card returns to Running after you answer or approve; without them it stays Waiting until the turn ends.
2. The hook command sends `X-Deck: $CLAUDE_DECK_CARD` (exported by the launch script) as a fallback binding, and to satisfy the cross-origin guard.
3. `Stop` maps to Waiting ("Your turn"); Done means the session process ended.
4. Accounts, workspaces, JQL and branch templates live in `config.json`; no settings page in the MVP.
5. The drawer gets a "Move to…" transition menu in B4 (confirm-gated), since the rules anticipate transitions.
6. Launch scripts run under `zsh -il` so `claude` is on PATH under launchd.
7. Notifications via `osascript` (`terminal-notifier` is not installed); clicking one does not deep-link.
8. Cleanup on Done is attempted automatically but only removes clean, pushed worktrees; everything else is manual.
