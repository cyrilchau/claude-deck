package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

func startPane(t *testing.T, f *fixture, name, body string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "pane.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Tmux.Start(context.Background(), name, dir, script); err != nil {
		t.Fatal(err)
	}
}

func TestEndSession(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	old := endWait
	endWait = time.Second
	t.Cleanup(func() { endWait = old })

	if err := f.s.Store.InsertSession(ctx, store.Session{ID: "e1", CardKey: "DEMO-1", TmuxName: "deck-DEMO-1", Status: "running"}); err != nil {
		t.Fatal(err)
	}
	// Exits once it reads /exit, like claude at an idle prompt.
	startPane(t, f, "deck-DEMO-1", `while read l; do case "$l" in */exit*) exit 0;; esac; done`)
	if code, _ := f.json(t, "POST", "/api/sessions/e1/end", nil); code != http.StatusConflict {
		t.Fatalf("end while running = %d", code)
	}
	f.s.Store.SetSessionStatus(ctx, "e1", "waiting", "Claude needs your permission to use Bash")
	if code, _ := f.json(t, "POST", "/api/sessions/e1/end", nil); code != http.StatusConflict {
		t.Fatalf("end during a dialog = %d", code)
	}
	f.s.Store.SetSessionStatus(ctx, "e1", "waiting", "Your turn")
	code, out := f.json(t, "POST", "/api/sessions/e1/end", nil)
	if code != 200 || out["status"] != "done" {
		t.Fatalf("end %d %v", code, out)
	}
	// claude exited by itself: the pane is dead, not killed.
	if st, _ := f.s.Tmux.State(ctx, "deck-DEMO-1"); st != tmux.Dead {
		t.Fatalf("tmux after end = %s", st)
	}
	f.s.Tmux.Kill(ctx, "deck-DEMO-1")

	// A claude that ignores /exit is killed after endWait.
	if err := f.s.Store.InsertSession(ctx, store.Session{ID: "e2", CardKey: "DEMO-1", TmuxName: "deck-DEMO-1", Status: "waiting"}); err != nil {
		t.Fatal(err)
	}
	f.s.Store.SetSessionStatus(ctx, "e2", "waiting", "Your turn")
	startPane(t, f, "deck-DEMO-1", "exec cat")
	if code, out := f.json(t, "POST", "/api/sessions/e2/end", nil); code != 200 || out["status"] != "done" {
		t.Fatalf("end ignored %d %v", code, out)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-DEMO-1"); st != tmux.Missing {
		t.Fatalf("tmux after fallback = %s", st)
	}
	if code, _ := f.json(t, "POST", "/api/sessions/e2/end", nil); code != http.StatusConflict {
		t.Fatalf("end after done = %d", code)
	}
}

func TestRestartAndDeleteSessions(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w"})
	code, first := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 {
		t.Fatalf("execute %d %v", code, first)
	}
	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/execute", map[string]any{"restart": false}); code != http.StatusConflict {
		t.Fatalf("execute while alive = %d", code)
	}
	code, second := f.json(t, "POST", "/api/cards/DEMO-1/execute", map[string]any{"restart": true})
	if code != 200 || second["id"] == first["id"] || second["status"] != "starting" {
		t.Fatalf("restart %d %v", code, second)
	}
	if old, _ := f.s.Store.GetSession(ctx, first["id"].(string)); old.Status != "done" {
		t.Fatalf("old session after restart = %+v", old)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-DEMO-1"); st != tmux.Alive {
		t.Fatalf("tmux after restart = %s", st)
	}

	// Another card's rows survive the delete.
	f.s.Store.UpsertCardMirror(ctx, store.CardMirror{Key: "DEMO-2", Summary: "Other"})
	f.s.Store.InsertSession(ctx, store.Session{ID: "other", CardKey: "DEMO-2", Status: "done"})
	f.s.Store.InsertHookEvent(ctx, "other", "Stop", "{}")
	id := second["id"].(string)
	f.s.Store.AddSessionAlias(ctx, "alias-1", id)
	f.s.Store.InsertHookEvent(ctx, id, "Stop", "{}")
	f.s.Store.InsertHookEvent(ctx, "alias-1", "Stop", "{}")

	events, cancel := f.s.Bus.Subscribe()
	defer cancel()
	if code, _ := f.json(t, "DELETE", "/api/cards/DEMO-1/sessions", nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
	select {
	case ev := <-events:
		if ev.Type != "card" {
			t.Fatalf("event %v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no card event")
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-DEMO-1"); st != tmux.Missing {
		t.Fatalf("tmux after delete = %s", st)
	}
	count := func(q string) int {
		var n int
		if err := f.s.Store.DB.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT COUNT(*) FROM sessions WHERE card_key = 'DEMO-1'`); n != 0 {
		t.Fatalf("DEMO-1 sessions = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM prompts WHERE card_key = 'DEMO-1'`); n != 0 {
		t.Fatalf("DEMO-1 prompts = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM session_aliases`); n != 0 {
		t.Fatalf("aliases = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM hook_events`); n != 1 {
		t.Fatalf("hook events = %d, want DEMO-2's only", n)
	}
	if _, err := f.s.Store.GetSession(ctx, "other"); err != nil {
		t.Fatalf("DEMO-2 session: %v", err)
	}
	if card, err := f.s.Store.GetCard(ctx, "DEMO-1"); err != nil || card.WorkspaceID != "w" {
		t.Fatalf("card after delete: %+v %v", card, err)
	}
	if code, _ := f.json(t, "DELETE", "/api/cards/CHAT-1/sessions", nil); code != http.StatusBadRequest {
		t.Fatalf("delete chat sessions = %d", code)
	}
}
