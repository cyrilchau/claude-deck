# claude-deck

A local macOS board for working Jira tickets with Claude Code. Your assigned tickets show up as cards; from a card you compose a prompt and launch a real interactive `claude` session in tmux, streamed live into the browser with xterm.js. One Go binary serves the API and the embedded React UI on `127.0.0.1` only. Run it on demand from the app (or `claude-deck open`) and stop it when you are done; Claude sessions keep running in tmux in between.

## Requirements

- macOS
- Go 1.25 and Node 24 (to build)
- tmux
- `claude` (Claude Code CLI) on your PATH
- iTerm2 (optional, for "Open in iTerm")

## First-time setup

1. Store your Jira API token in the Keychain (copy the token first; the account is your Jira email):

   ```sh
   security add-generic-password -U -s claude-deck-jira -a <email> -w "$(pbpaste)"
   ```

2. Build and install the app into `~/Applications`:

   ```sh
   make app && make install-app
   ```

3. Install the Claude Code status hooks (they report Running/Waiting/Ended back to the deck):

   ```sh
   claude-deck hooks install     # add --dry-run to preview the diff
   ```

   Use `bin/claude-deck` or `~/Applications/Claude Deck.app/Contents/Resources/claude-deck` if `claude-deck` is not on your PATH.

## Everyday use

- **Start**: open **Claude Deck** from `~/Applications` (or Spotlight), or run `claude-deck open`. It starts the server in the background if it is not running and opens the UI (an app-style Chrome window when Google Chrome is installed, else your default browser). `--no-browser` only starts the server.
- **Stop**: the stop button at the bottom of the sidebar ("Stop deck"), or `claude-deck stop`. Running Claude sessions keep going in tmux; reopen the app to see them again.
- **Autostart at login (optional)**: `claude-deck install` installs a LaunchAgent (`vn.ghn.claude-deck`, KeepAlive) and `claude-deck uninstall` removes it. `claude-deck status` shows the LaunchAgent and whether a deck is running, either under launchd or on demand. While the LaunchAgent is installed, `stop` is undone by launchd restarting the server.

## Features

- Board scoped to the current sprint, with a sprint/backlog filter.
- Tasks only; sub-tasks are rolled up into their parent card.
- "Needs you" panel listing every session waiting for input.
- Card panel: compose (repos, branch, extra info), knowledge files, prompt preview, and Execute.
- Permission mode per card and per new chat (Auto (default), Ask before edits, Edit automatically, Plan mode, Bypass permissions), passed as `claude --permission-mode`; Bypass warns and asks before Execute, and the terminal toolbar shows a non-default mode.
- Accounts (separate Claude config dirs) and workspaces with repo discovery.
- tmux-backed sessions with live terminals in the browser.
- Sessions view with tabs and grid layouts; resume ended sessions, stop running ones.
- Running / Waiting / Ended state via Claude Code hooks, plus macOS notifications when a session waits.
- Adhoc ticket creation and "Move to…" status transitions, each behind a confirm.
- Per-card git worktrees so cards run in parallel, with safe cleanup (only clean, pushed worktrees).
- Open a session in iTerm (tmux integration).
- Code review per card (`#/review/<KEY>`, "Review changes" in the card panel or "Review" in the terminal toolbar): each selected repo's ticket branch against its base, committed plus uncommitted and untracked changes when the branch is checked out; file list with "Viewed" marks, unified diffs, line comments kept in the browser, and "Send to Claude" pasting them into the live session.
- Open a card (its card dir, workspace or a repo's worktree) or a workspace in VS Code or a terminal (iTerm when installed, else Terminal).
- Chat sessions without a ticket: "New chat" starts Claude in a workspace, optionally with a first message; rename or delete chats from the Sessions view.
- Configuration in `config.json`.
- Workspaces managed from the sidebar: `+` adds one (path suggestions, repo preview, ID, branch template); a row's … menu edits the template or removes it.


## Where data lives

- Data dir: `~/Library/Application Support/claude-deck/` (`config.json`, `deck.db`); override with `CLAUDE_DECK_DATA_DIR`.
- Log: `~/Library/Logs/claude-deck.log` (both `open` and the LaunchAgent append here).
- Cards dir: `cardsDir` in `config.json` (per-card worktree mirrors).
- `config.json` keys: `port` (default 7777), `jira` (`baseUrl`, `keychainService`, `jql`), `accounts`, `workspaces` (`id`, `path`, `branchTemplate`), `cardsDir`, `defaultAccount`, `notify`.

## Development

- `make dev`: Go server plus Vite with hot reload.
- `make check`: vet, gofmt, tests, typecheck, eslint, and build (the green command).
- `make build`: web build embedded into `bin/claude-deck`.
- `make app` / `make install-app`: build `build/Claude Deck.app` / copy it to `~/Applications`.

Details (scope, API, data model, UI design) are in [`docs/SPEC.md`](docs/SPEC.md).
