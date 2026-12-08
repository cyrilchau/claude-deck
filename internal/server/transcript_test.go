package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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
	if args := readArgs(t, f, "--resume"); args[1] != "alias-1" {
		t.Fatalf("resume args = %q", args)
	}
	if code, _ := f.json(t, "POST", "/api/sessions/"+id+"/stop", nil); code != 200 {
		t.Fatalf("stop alias = %d", code)
	}

	// Back on the first id (claude's own /resume), its newer transcript wins.
	own := writeTranscript(t, f.cfgDir, id)
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(own, later, later); err != nil {
		t.Fatal(err)
	}
	os.Remove(f.argsLog)
	if code, res := f.json(t, "POST", "/api/sessions/"+id+"/resume", nil); code != 200 {
		t.Fatalf("resume own %d %v", code, res)
	}
	if args := readArgs(t, f, "--resume"); args[1] != id {
		t.Fatalf("resume own args = %q", args)
	}
}

func TestReadTail(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("x", tailChars) + "END"
	p := writeTranscript(t, dir, "s",
		`{"type":"user","message":{"role":"user","content":"dropped by the cap"}}`,
		`{"type":"user","message":{"role":"user","content":"first ask"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash"}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`,
		`{"type":"user","isMeta":true,"message":{"role":"user","content":"Caveat"}}`,
		`{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"subagent"}]}}`,
		`{"type":"user","isCompactSummary":true,"message":{"role":"user","content":"summary"}}`,
		`{"type":"user","message":{"role":"user","content":"<command-name>/clear</command-name>"}}`,
		`{"type":"system","content":"x"}`,
		`not json`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"part a"},{"type":"tool_use"},{"type":"text","text":"part b"}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"  second ask  "}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"`+long+`"}]}}`,
		`{"type":"user","message":{"role":"user","content":"third ask"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"done"}]}}`,
	)
	got, err := readTail(p, tailMessages)
	if err != nil {
		t.Fatal(err)
	}
	want := []tailMessage{
		{"user", "first ask"}, {"assistant", "part a\n\npart b"}, {"user", "second ask"},
		{"assistant", "…" + long[len(long)-tailChars:]}, {"user", "third ask"}, {"assistant", "done"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d messages: %v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("message %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	// Only the last tailBytes are read; the cut first line is skipped.
	big := writeTranscript(t, dir, "big",
		`{"type":"user","message":{"role":"user","content":"`+strings.Repeat("y", tailBytes)+`"}}`,
		`{"type":"user","message":{"role":"user","content":"latest ask"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"latest answer"}]}}`,
	)
	got, err = readTail(big, tailMessages)
	if err != nil || len(got) != 2 || got[0].Text != "latest ask" || got[1].Text != "latest answer" {
		t.Fatalf("big tail = %v %v", got, err)
	}
}

func TestReadAITitle(t *testing.T) {
	dir := t.TempDir()
	none := writeTranscript(t, dir, "none", `{"type":"user","message":{"role":"user","content":"what is an \"ai-title\"?"}}`)
	if got, err := readAITitle(none); err != nil || got != "" {
		t.Fatalf("no title = %q %v", got, err)
	}
	long := strings.Repeat("é", 200)
	p := writeTranscript(t, dir, "t",
		`{"type":"ai-title","aiTitle":"First","sessionId":"t"}`,
		`{"type":"ai-title","aiTitle":`,
		`{"type":"ai-title","aiTitle":" \n ","sessionId":"t"}`,
		`{"type":"ai-title","aiTitle":"`+long+`","sessionId":"t"}`,
	)
	got, err := readAITitle(p)
	if err != nil || len(got) > maxChatName || !utf8.ValidString(got) || !strings.HasPrefix(long, got) || !validChatName(got) {
		t.Fatalf("long title = %q (%d bytes) %v", got, len(got), err)
	}
	if got := oneLineName("a\tb\r\n c\x00d "); got != "a b cd" {
		t.Fatalf("oneLineName = %q", got)
	}
	if _, err := readAITitle(filepath.Join(dir, "missing.jsonl")); err == nil {
		t.Fatal("missing file read")
	}
}

func TestTailRoute(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	f.s.Store.InsertSession(ctx, store.Session{ID: "s1", CardKey: "DEMO-1", AccountID: "acct", WorkspaceID: "w", Cwd: f.ws, Status: "done"})
	code, out := f.json(t, "GET", "/api/sessions/s1/tail", nil)
	if code != 200 || out["started"] != false || len(out["messages"].([]any)) != 0 {
		t.Fatalf("no transcript %d %v", code, out)
	}
	writeTranscript(t, f.cfgDir, "s1", `{"type":"user","message":{"role":"user","content":"hello"}}`)
	code, out = f.json(t, "GET", "/api/sessions/s1/tail", nil)
	msgs := out["messages"].([]any)
	if code != 200 || out["started"] != true || len(msgs) != 1 || msgs[0].(map[string]any)["role"] != "user" || msgs[0].(map[string]any)["text"] != "hello" {
		t.Fatalf("tail %d %v", code, out)
	}
	if code, _ := f.json(t, "GET", "/api/sessions/nope/tail", nil); code != 404 {
		t.Fatalf("missing session = %d", code)
	}
}
