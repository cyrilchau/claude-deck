package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"claude-deck/internal/config"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

// writeTranscript writes <configDir>/projects/-tmp-ws/<id>.jsonl with lines, or one user line when none are given.
func writeTranscript(t *testing.T, configDir, id string, lines ...string) string {
	t.Helper()
	if len(lines) == 0 {
		lines = []string{`{"type":"user","message":{"role":"user","content":"hi"}}`}
	}
	dir := filepath.Join(configDir, "projects", "-tmp-ws")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFindTranscript(t *testing.T) {
	dir := t.TempDir()
	if p, err := findTranscript(dir, []string{"a"}); err != nil || p != "" {
		t.Fatalf("no projects dir = %q %v", p, err)
	}
	own := writeTranscript(t, dir, "a")
	other := filepath.Join(dir, "projects", "-other")
	os.MkdirAll(other, 0o755)
	alias := filepath.Join(other, "b.jsonl")
	os.WriteFile(alias, []byte("{}\n"), 0o600)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(own, old, old)
	if p, _ := findTranscript(dir, []string{"a"}); p != own {
		t.Fatalf("own = %q", p)
	}
	if p, _ := findTranscript(dir, []string{"a", "b"}); p != alias {
		t.Fatalf("newer alias = %q", p)
	}
	os.WriteFile(filepath.Join(dir, "projects", "x.jsonl"), []byte("{}\n"), 0o600)
	if p, _ := findTranscript(dir, []string{"../x", "..", ".", ""}); p != "" {
		t.Fatalf("path id matched %q", p)
	}
}

func TestSessionTranscriptDefaultAccount(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	home := t.TempDir()
	f.s.Config.Home = home
	sess := &store.Session{ID: "s1"}
	acct := config.Account{ID: "home"}
	if p, err := f.s.sessionTranscript(ctx, sess, acct); err != nil || p != "" {
		t.Fatalf("before = %q %v", p, err)
	}
	want := writeTranscript(t, filepath.Join(home, ".claude"), "s1")
	if p, err := f.s.sessionTranscript(ctx, sess, acct); err != nil || p != want {
		t.Fatalf("after = %q %v", p, err)
	}
}

func TestResumeNeedsTranscript(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	code, out := f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w", "message": "first ask"})
	if code != 200 {
		t.Fatalf("create %d %v", code, out)
	}
	id := out["session"].(map[string]any)["id"].(string)
	readArgs(t, f, "--session-id")
	if code, _ := f.json(t, "POST", "/api/sessions/"+id+"/stop", nil); code != 200 {
		t.Fatalf("stop = %d", code)
	}

	code, res := f.json(t, "POST", "/api/sessions/"+id+"/resume", nil)
	if code != http.StatusConflict || res["error"] != errNoConversation {
		t.Fatalf("resume without transcript %d %v", code, res)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-CHAT-1"); st != tmux.Missing {
		t.Fatalf("tmux after refused resume = %s", st)
	}

	// Start again replays the chat's first message in a new session.
	os.Remove(f.argsLog)
	code, again := f.json(t, "POST", "/api/cards/CHAT-1/execute", map[string]any{"restart": true})
	if code != 200 || again["id"] == id {
		t.Fatalf("start again %d %v", code, again)
	}
	if args := readArgs(t, f, "--session-id"); args[1] != again["id"] || args[len(args)-1] != "first ask" {
		t.Fatalf("start again args = %q", args)
	}
	if code, _ := f.json(t, "POST", "/api/sessions/"+again["id"].(string)+"/stop", nil); code != 200 {
		t.Fatalf("stop again = %d", code)
	}

	// A transcript under a recorded alias is enough.
	f.s.Store.AddSessionAlias(ctx, "alias-1", id)
	writeTranscript(t, f.cfgDir, "alias-1")
	os.Remove(f.argsLog)
	if code, res := f.json(t, "POST", "/api/sessions/"+id+"/resume", nil); code != 200 {
		t.Fatalf("resume via alias %d %v", code, res)
	}
	if args := readArgs(t, f, "--resume"); args[1] != id {
		t.Fatalf("resume args = %q", args)
	}
}
