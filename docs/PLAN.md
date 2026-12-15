# claude-deck — Plan

Personal local tool: keep it lean. One worker task per step, the orchestrator checks the result (build + run it), commits, moves on. No per-phase review rounds; one review at the very end. Tests only for logic that is easy to get wrong (ADF, slug, shell quoting, settings merge, worktree cleanup). Scope and API: `docs/SPEC.md`.

Green command: `make check`. Status: `[ ]` todo · `[~]` in progress · `[x]` done (commit).

| # | Step | Phase | Tier | After | Status |
|---|------|-------|------|-------|--------|
| 1 | Scaffold and Jira API | B1 | medium | — | [x] |
| 2 | Board UI | B1 | medium | 1, UI design | [x] |
| 3 | Sessions backend | B2 | careful | 1 | [x] |
| 4 | Composer and terminal UI | B2 | medium | 2, 3 | [x] |
| 5 | Hooks and Sessions view | B3 | medium | 4 | [x] |
| 6 | Adhoc tickets and transitions | B4 | medium | 5 | [x] |
| 7 | Worktree isolation | B5 | careful | 6 | [x] |
| 8 | Launchd and iTerm | B6 | medium | 7 | [x] |
| 9 | Final review | — | reviewer | 8 | [x] |
| 10 | Debug sessions backend | — | careful | 9 | [x] |
| 11 | Debug UI | — | medium | 10 | [x] |
| 12 | Skills `ghn-online-logs`, `ghn-debug` | — | medium | — | [x] |
| 13 | Debug docs | — | light | 10–12 | [x] |

## 1. Scaffold and Jira API (B1)
Go module `claude-deck`, layout per `filemap.md`. `config` (seed `config.json`), `store` (sqlite + `0001_init.sql` with the full SPEC §6 schema), `server` (127.0.0.1 bind, `X-Deck` header on non-GET, host check, embedded `dist/`, self-registering `routes_<area>.go`), `events` (SSE). `keychain` + `jira` (`/myself`, `/search/jql` paging, issue details, ADF → text). Routes `/api/health`, `/api/auth`, `/api/board`, `/api/cards/{key}`. `web/`: Vite + React + TS + Tailwind + TanStack Query, fetch wrapper sending `X-Deck`, bare page that lists the board JSON (real UI comes in step 2). Makefile `dev/build/run/test/lint/check`. Done when `make check` passes and, with the token stored, `/api/board` returns the user's tickets.

## 2. Board UI (B1)
Board, top bar, missing-token screen, card drawer with the Ticket tab, per the UI design (redone from Mobbin references before this step). Done when the real board renders and looks right in a screenshot.

## 3. Sessions backend (B2)
`workspace` (repo discovery, slug, branch template, memory key), `composer` (prompt + launch command), `tmux` (launch script, sessions, reconcile on start), `term` (PTY ↔ WebSocket), routes for config, card settings, knowledge upload, preview, execute, resume, stop, sessions list. Done when `curl` execute starts `deck-<KEY>` in tmux and a Go test client can attach.

## 4. Composer and terminal UI (B2)
Compose tab (pickers, repos, branches, extra info, knowledge, live preview, Execute) and Terminal tab (xterm.js, fit, reconnect). Done when a session started from a card is typeable in the drawer and survives a backend restart.

## 5. Hooks and Sessions view (B3)
`/hook` + status machine + `osascript` notification + SSE; `claude-deck hooks install` (merge into `~/.claude/settings.json`, keep `it2` hooks, back up, run the sync script); Sessions view (tabs + grid, resume). Done when a card flips to Waiting with a notification when Claude asks.

## 6. Adhoc tickets and transitions (B4)
Create-meta, create issue assigned to self, transitions; New ticket form and "Move to…" both behind a confirm dialog. Done when a ticket created from the form appears in Jira and can be executed.

## 7. Worktree isolation (B5)
Card dir with worktrees for selected repos and symlinks for the rest, `autoMemoryDirectory`, cleanup only when clean and pushed; toggle + Clean up button in the UI. Done when two cards in one workspace run in parallel on different branches.

## 8. Launchd and iTerm (B6)
`claude-deck install/uninstall/status` (LaunchAgent with `AbandonProcessGroup`), "Open in iTerm" (`tmux -CC attach`). Done when the deck is up after login and sessions survive a restart.

## 9. Final review
One `savvy-reviewer` pass over the whole history; fix what is real.

## 10–13. Debug sessions
SPEC §7.8: `DEBUG-<n>` local cards, `debug.env` profiles exported with the prefix stripped and kept out of the launch script, `--add-dir <data>/debug`, report and pattern files with their API; UI New debug, tags, Report view, Patterns page. The GHN knowledge (which cluster logs where) lives in the skills `ghn-debug` and `ghn-online-logs` under `~/.claude/skills`, outside this repo.

## 14. Sub-tasks
SPEC §7.4: "Split into sub-tasks" on a ticket card, Claude proposes `[BE]`/`[FE]`/`[QE]` rows from the ticket text, created in Jira after a confirm. Status: done.

## Defaults taken
Extra hooks `UserPromptSubmit` + `PostToolUse` (card returns to Running after you answer); hook sends `X-Deck: $CLAUDE_DECK_CARD`; `Stop` = Waiting, Done = process ended; config in `config.json`, no settings page; "Move to…" in B4; launch scripts under `zsh -il`; `osascript` notifications; auto-cleanup only removes clean, pushed worktrees.
