package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"claude-deck/internal/store"
)

func TestPlanFeedback(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	old := PlanEscapeSettle
	PlanEscapeSettle = 50 * time.Millisecond
	t.Cleanup(func() { PlanEscapeSettle = old })

	if code, _ := f.json(t, "GET", "/api/cards/DEMO-1/plan", nil); code != 404 {
		t.Fatalf("no session → %d", code)
	}
	if err := f.s.Store.InsertSession(ctx, store.Session{ID: "p1", CardKey: "DEMO-1", TmuxName: "deck-DEMO-1", Status: "running"}); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.json(t, "GET", "/api/cards/DEMO-1/plan", nil); code != 404 {
		t.Fatalf("no plan → %d", code)
	}
	if err := f.s.Store.SetSessionPlan(ctx, "p1", "# Plan\n- step one"); err != nil {
		t.Fatal(err)
	}
	msg := "Feedback on the plan:\n> - step one\nsplit this"
	// Escape would interrupt a working Claude: refuse until the approval dialog is up.
	if code, body := f.json(t, "POST", "/api/cards/DEMO-1/plan/feedback", map[string]any{"message": msg}); code != 409 {
		t.Fatalf("while running %d %v", code, body)
	}
	if err := f.s.Store.SetSessionStatus(ctx, "p1", "waiting", "Claude Code needs your approval for the plan"); err != nil {
		t.Fatal(err)
	}
	code, out := f.json(t, "GET", "/api/cards/DEMO-1/plan", nil)
	if code != 200 || out["plan"] != "# Plan\n- step one" || out["pending"] != true || out["sessionId"] != "p1" {
		t.Fatalf("plan %d %v", code, out)
	}
	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/plan/feedback", map[string]any{"message": msg}); code != 409 {
		t.Fatalf("no tmux session → %d", code)
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "echo-keys.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexec cat -v\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Tmux.Start(ctx, "deck-DEMO-1", dir, script); err != nil {
		t.Fatal(err)
	}
	if code, body := f.json(t, "POST", "/api/cards/DEMO-1/plan/feedback", map[string]any{"message": msg}); code != 200 {
		t.Fatalf("send %d %v", code, body)
	}
	var pane string
	for i := 0; i < 50; i++ {
		b, _ := f.s.Tmux.Command(ctx, "capture-pane", "-p", "-t", "=deck-DEMO-1:").Output()
		pane = string(b)
		if strings.Contains(pane, "split this") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	// cat -v shows the Escape as ^[ right before the pasted text.
	if !strings.Contains(pane, "^[Feedback on the plan:") || !strings.Contains(pane, "split this") {
		t.Fatalf("pane:\n%s", pane)
	}
	if s, _ := f.s.Store.GetSession(ctx, "p1"); s.PlanPending || !s.HasPlan {
		t.Fatalf("session after send: %+v", s)
	}
	var n int
	f.s.Store.DB.QueryRow(`SELECT COUNT(*) FROM prompts WHERE card_key = 'DEMO-1' AND command = 'plan'`).Scan(&n)
	if n != 1 {
		t.Fatalf("prompt rows = %d", n)
	}
	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/plan/feedback", map[string]any{"message": msg}); code != 409 {
		t.Fatalf("second send → %d", code)
	}
}
