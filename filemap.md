# File map

Planned layout; tasks update this file as they add or move files.

- `cmd/claude-deck/main.go` — entry point and subcommands (`serve`, `hooks install`, `install`, `uninstall`, `status`)
- `internal/config/` — `config.json` load/seed, paths (data dir, log, cards dir)
- `internal/store/` — SQLite open, migrations runner, queries
- `internal/store/migrations/` — numbered SQL migrations (`0001_init.sql` = full schema)
- `internal/server/` — HTTP server, middleware (host check, `X-Deck`), SPA embed, `routes_<area>.go` self-registering routes (`health`, `auth`, `board`, `cards`, `events`)
- `internal/server/dist/` — built web assets copied from `web/dist` by `make build` (git-ignored except `.gitkeep`)
- `internal/events/` — pub/sub and SSE `/api/events`
- `internal/keychain/` — `security` CLI wrapper for the Jira email + token
- `internal/jira/` — Jira REST v3 client, ADF → text
- `internal/workspace/` — repo discovery from workspace symlinks, slug, branch template, memory path-key
- `internal/composer/` — prompt text and launch argv/command
- `internal/tmux/` — tmux sessions and launch scripts
- `internal/term/` — PTY ↔ WebSocket terminal bridge
- `internal/hooks/` — `/hook` handler, status machine, notifier, `hooks install`
- `internal/isolation/` — per-card worktrees and cleanup (B5)
- `internal/launchd/` — LaunchAgent install/uninstall, iTerm opener (B6)
- `web/` — React + Vite + TS app (builds to `web/dist`; `web/go.mod` only keeps `node_modules` out of `go ./...`)
- `web/src/api/` — fetch client (always sends `X-Deck`), query hooks, types
- `web/src/styles/tokens.css` — design tokens from SPEC §9
- `web/src/features/board/` — board, strips, top bar
- `web/src/features/card/` — drawer: Ticket, Compose, Terminal tabs
- `web/src/features/sessions/` — Sessions view
- `web/src/features/terminal/` — xterm.js component
- `docs/SPEC.md`, `docs/PLAN.md` — spec and task plan
- `Makefile` — dev/build/run/test/lint/check
