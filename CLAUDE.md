# claude-deck

Local macOS board: Jira tickets as cards, each launching a real interactive `claude` in tmux, streamed to xterm.js. Go (`net/http`, creack/pty, coder/websocket, modernc sqlite) + React/Vite/TS embedded into one binary on `127.0.0.1:7777`.

Docs: `docs/SPEC.md` (scope, API, data model, UI design) · `docs/PLAN.md` (tasks + status) · `filemap.md` (where things live).

## Commands

- `make dev` — Go server on :7777 + Vite on :5173 (proxying `/api`, `/ws`, `/hook`)
- `make build` — web build into `internal/server/dist`, then `bin/claude-deck`
- `make run` — build and serve
- `make test` / `make lint` / `make check` (check = vet, gofmt, tests, typecheck, eslint, build)
- `go test -short ./...` skips tmux/git integration tests
- `make app` — `build/Claude Deck.app` (bundled binary, launcher running `open`, generated icon); `make install-app` copies it to `~/Applications`
- `claude-deck open [--no-browser] | stop` — on-demand: start a detached server if none answers, open the UI in the default browser; stop via `POST /api/shutdown`
- `claude-deck install | uninstall | status` — optional autostart at login, LaunchAgent `vn.ghn.claude-deck` (re-run `install` after `make build` to ship a new build); `status` also reports an on-demand instance
- `claude-deck hooks install | uninstall [--dry-run]` — status hooks in `~/.claude/settings.json`, then the account sync script (also when the hub is already current)

## Conventions

1. Every non-GET request needs an `X-Deck` header; the server also rejects foreign `Host` values. Never relax either.
2. Never log, store or return the Jira token; read it from the Keychain (`security`, service `claude-deck-jira`).
3. Validate Jira keys (`^[A-Z][A-Z0-9_]+-[0-9]+$`) before using them in paths, tmux names or scripts; shell-quote every argument written into launch scripts.
4. Routes live in `internal/server/routes_<area>.go` and self-register; do not grow a central route list.
5. Schema changes are new numbered files in `internal/store/migrations/`; never edit an applied one.
6. Tests must not touch the real Jira, `~/.claude*`, or the default tmux socket (use `tmux -L <test-socket>` and temp dirs).
7. When you add or move files, update `filemap.md`.

## Flow

- Branch: work on `main` locally; no Jira key for this repo.
- Green command: `make check`.
- Commit after each accepted task (`<area>: <what>`); never push.
- Jira writes happen only from a click in the UI: Execute (Todo → Developing) and Ready for test move the ticket directly; Move to… and New ticket ask for confirmation first; tests use a fake Jira.
- Ship steps: none (local tool). `claude-deck install` (B6) is run by the user.
