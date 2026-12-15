# claude-deck

A local macOS board for working Jira tickets with Claude Code. Your assigned tickets show up as cards; from a card you compose a prompt and launch a real interactive `claude` session in tmux, streamed live into the browser with xterm.js. One Go binary serves the API and the embedded React UI on `127.0.0.1` only. Run it on demand from the app (or `claude-deck open`) and stop it when you are done; Claude sessions keep running in tmux in between.

Hướng dẫn tiếng Việt: [`HUONG-DAN.md`](HUONG-DAN.md).

## Requirements

- macOS
- Go 1.25 and Node 24 (to build)
- tmux
- `claude` (Claude Code CLI), logged in and on the PATH of your login shell

## First-time setup

1. Build and install the app into `~/Applications`, plus the tmux host:

   ```sh
   make app && make install-app
   make install-tmux-host
   ```

   **Claude Deck Tmux.app** is a background app that hosts the deck's own tmux server (`tmux -L claude-deck`), so sessions keep their `~/Documents` access whichever app started the deck. Allow its Documents access once if macOS asks. `make install-tmux-host` rebuilds it only when its script changed, since a rebuild can drop that permission; `make install-app` never touches it.

   Use `bin/claude-deck` or `~/Applications/Claude Deck.app/Contents/Resources/claude-deck` if `claude-deck` is not on your PATH.

2. Install the Claude Code status hooks (they report Running/Waiting/Ended back to the deck). They go into `~/.claude/settings.json` and every account dir's `settings.json`, keeping everything else and backing up the old file. The first run also creates `config.json`:

   ```sh
   claude-deck hooks install     # add --dry-run to preview the diff
   ```

3. Set your Jira site in the `jira` block of `~/Library/Application Support/claude-deck/config.json`: `"baseUrl": "https://<your-site>.atlassian.net"`.

4. Store your Jira API token in the Keychain (create it at https://id.atlassian.com/manage-profile/security/api-tokens and copy it first; the account is your Jira email):

   ```sh
   security add-generic-password -U -s claude-deck-jira -a <email> -w "$(pbpaste)"
   ```

Until steps 3 and 4 are done the deck shows a **Connect Jira** screen with the missing step.

## Everyday use

- **Start**: open **Claude Deck** from `~/Applications` (or Spotlight), or run `claude-deck open`. It starts the server in the background if it is not running and opens the UI in your default browser. `--no-browser` only starts the server.
- **Stop**: the stop button at the bottom of the sidebar ("Stop deck"), or `claude-deck stop`. Running Claude sessions keep going in tmux; reopen the app to see them again.
- **Tmux host**: `claude-deck tmux-host status` shows the deck's tmux server, its sessions and whether it can read `~/Documents`; `claude-deck tmux-host stop` stops it and ends every deck session (the next deck start resumes them; the next launch reopens the host). Restarting or logging out quits the host and ends the sessions too; the deck resumes them when it next starts (at login with `claude-deck install`). Run `stop` after `brew upgrade tmux`. A card that says "the tmux host cannot read …" needs Documents allowed for Claude Deck Tmux in System Settings › Privacy & Security › Files and Folders.
- **Autostart at login (optional)**: `claude-deck install` installs a LaunchAgent (`local.claude-deck`, KeepAlive) and `claude-deck uninstall` removes it. `claude-deck status` shows the LaunchAgent and whether a deck is running, either under launchd or on demand. While the LaunchAgent is installed, `stop` is undone by launchd restarting the server.

## Accounts

- With only `~/.claude`, the deck offers a **Default** account and runs `claude` without `CLAUDE_CONFIG_DIR`.
- Every logged-in `~/.claude-<name>` profile is picked up as an account named `<name>`, without a restart. Create one with `CLAUDE_CONFIG_DIR=~/.claude-work claude auth login --email you@example.com`, then run `claude-deck hooks install` again.
- An account marked **no hooks** has no deck hooks in its settings, so its sessions stay at *Starting*; `claude-deck hooks install` fixes it.
- `accounts` in `config.json` is optional: use it to rename a profile or to keep Default next to profiles (`{"id": "default", "label": "Default", "configDir": ""}`).

## savvy-flow (optional)

Execute sends the plain prompt. Set `"savvyFlow": true` in `config.json` to start ticket prompts with `/savvy-flow:savvy-flow` instead (the account needs the savvy-flow plugin). The prompt preview shows the exact command.

## Features

- Board with Todo / Developing / Testing / Done columns, scoped to the current sprint, with a sprint/backlog filter. Execute moves a Todo ticket to Developing; "Ready for test" moves a Developing one on.
- Tasks only; sub-tasks are rolled up into their parent card.
- "Needs you" panel listing every session waiting for input.
- Card panel: compose (repos, branch, extra info), knowledge files, prompt preview, and Execute.
- Permission mode per card and per new chat (Auto (default), Ask before edits, Edit automatically, Plan mode, Bypass permissions), passed as `claude --permission-mode`; Bypass warns and asks before Execute, and the terminal toolbar shows the session's current mode as Claude reports it.
- Execute reads **Restart** while the card has a session: it stops the old one and starts a new one after a confirm.
- Accounts (see above) and workspaces with repo discovery.
- tmux-backed sessions with live terminals in the browser: Shift+Enter inserts a newline, the wheel scrolls three lines per notch, selecting text copies it, and cmd+click opens a URL in a new tab or a file path in VS Code at its line (Finder when VS Code is missing).
- Sessions view with tabs and grid layouts; a workspace in the sidebar opens the same view limited to its sessions. **Stop** types `/exit` when Claude waits at an empty prompt, otherwise kills it after a confirm; **Resume** reopens an ended session (refused with a clear message when the session never started a conversation); an ended session shows its last messages so you can tell where it stopped; **Start again** starts an ended session over from the card's saved settings, a chat from its first message; **Delete** removes a card's sessions from the deck (Claude's transcripts stay).
- Plan review (`#/plan/<KEY>`): when Claude submits a plan, comment on its lines and send the feedback back.
- Running / Waiting / Ended state via Claude Code hooks, plus macOS notifications when a session waits.
- Adhoc ticket creation and "Move to…" status transitions, each behind a confirm.
- "Split into sub-tasks": Claude proposes `[BE]` / `[FE]` / `[QE]` sub-tasks from the ticket; edit them, then create them in Jira behind a confirm.
- Per-card git worktrees so cards run in parallel, with safe cleanup (only clean, pushed worktrees).
- Code review per card (`#/review/<KEY>`, "Review changes" in the card panel or "Review" in the terminal toolbar): each selected repo's ticket branch against its base, committed plus uncommitted and untracked changes when the branch is checked out; file list with "Viewed" marks, unified diffs, line comments kept in the browser, and "Send to Claude" pasting them into the live session.
- Open a card (its card dir, workspace or a repo's worktree) or a workspace in VS Code or a terminal (iTerm when installed, else Terminal).
- Chat sessions without a ticket: "New chat" starts Claude in a workspace (preselected while you view one), optionally with a first message; a chat left unnamed takes the title Claude gives the conversation; rename or delete chats from the Sessions view.
- Debug sessions: "New debug" picks a service and Test/Prod; the deck exports only that profile's credentials from `debug.env` (chmod 600, never written into the launch script) and starts Claude with the `debug.skill` prefix; the session's report shows under **Report**, and the bug patterns it saves (after you agree) are listed, edited and deleted on the **Debug patterns** page. See SPEC §7.8.
- Configuration in `config.json`.
- Workspaces managed from the sidebar: `+` adds one (path suggestions, repo preview, ID, branch template); a row's … menu edits the template or removes it.


## Where data lives

- Data dir: `~/Library/Application Support/claude-deck/` (`config.json`, `deck.db`); override with `CLAUDE_DECK_DATA_DIR`.
- Log: `~/Library/Logs/claude-deck.log` (both `open` and the LaunchAgent append here).
- Cards dir: `cardsDir` in `config.json` (per-card worktrees), default `~/claude-deck/cards`.
- `config.json` keys: `port` (default 7777), `jira` (`baseUrl`, `keychainService`, `jql`), `accounts` and `defaultAccount` (optional), `workspaces` (`id`, `path`, `branchTemplate`), `cardsDir`, `notify`, `savvyFlow` (optional), `debug` (`envFile`, `skill`, `services: [{id, cluster, workspace}]`; optional).
- Debug files: `debug.env` (credentials, `chmod 600`, variables `<CLUSTER>_<ENV>_<NAME>`) and `debug/` (`reports/`, `patterns/`) in the data dir.

## Development

- `make dev`: Go server plus Vite with hot reload.
- `make check`: vet, gofmt, tests, typecheck, eslint, and build (the green command).
- `make build`: web build embedded into `bin/claude-deck`.
- `make app` / `make install-app`: build `build/Claude Deck.app` / copy it to `~/Applications`.

Details (scope, API, data model, UI design) are in [`docs/SPEC.md`](docs/SPEC.md).
