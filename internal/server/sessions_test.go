package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"claude-deck/internal/config"
	"claude-deck/internal/events"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

type fixture struct {
	s       *Server
	h       http.Handler
	ws      string
	cfgDir  string
	argsLog string
}

// newFixture builds a server on temp dirs; withTmux adds a private tmux server and a fake claude on PATH.
func newFixture(t *testing.T, withTmux bool) *fixture {
	t.Helper()
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "ws")
	real := filepath.Join(tmp, "real", "svc")
	os.MkdirAll(filepath.Join(real, ".git"), 0o755)
	os.MkdirAll(filepath.Join(ws, "platforms"), 0o755)
	os.Symlink(real, filepath.Join(ws, "platforms", "svc"))
	cfgDir := filepath.Join(tmp, "claude-cfg")
	os.MkdirAll(filepath.Join(cfgDir, "plugins"), 0o755)
	os.WriteFile(filepath.Join(cfgDir, "plugins", "installed_plugins.json"), []byte(`{"version":2,"plugins":{"savvy-flow@kit":[]}}`), 0o600)
	st, err := store.Open(filepath.Join(tmp, "deck.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := &config.Config{
		Port:           7777,
		Accounts:       []config.Account{{ID: "acct", Label: "A", ConfigDir: cfgDir}},
		Workspaces:     []config.Workspace{{ID: "w", Path: ws, BranchTemplate: "feature/<KEY>-<slug>"}},
		DefaultAccount: "acct",
		DataDir:        filepath.Join(tmp, "data"),
	}
	s := &Server{Config: cfg, Store: st, Bus: events.NewBus(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	f := &fixture{s: s, ws: ws, cfgDir: cfgDir, argsLog: filepath.Join(cfgDir, "args")}
	if withTmux {
		if testing.Short() {
			t.Skip("needs tmux")
		}
		if _, err := exec.LookPath("tmux"); err != nil {
			t.Skip("tmux not installed")
		}
		bin := filepath.Join(tmp, "bin")
		os.MkdirAll(bin, 0o755)
		fake := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$CLAUDE_CONFIG_DIR/args\"\nexec cat\n"
		os.WriteFile(filepath.Join(bin, "claude"), []byte(fake), 0o755)
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("SHELL", "/bin/sh") // tmux's default-shell; keeps user rc files out of the test
		old := tmux.Shebang
		tmux.Shebang = "#!/bin/sh"
		t.Cleanup(func() { tmux.Shebang = old })
		b := make([]byte, 6)
		rand.Read(b)
		s.Tmux = tmux.Tmux{Socket: "deck-test-" + hex.EncodeToString(b)}
		t.Cleanup(func() {
			s.Tmux.Command(context.Background(), "kill-server").Run()
			dir := os.Getenv("TMUX_TMPDIR")
			if dir == "" {
				dir = "/tmp"
			}
			os.Remove(filepath.Join(dir, fmt.Sprintf("tmux-%d", os.Getuid()), s.Tmux.Socket))
		})
	}
	f.h = s.Handler()
	if err := st.UpsertCardMirror(context.Background(), store.CardMirror{
		Key: "DEMO-1", Summary: "Sửa lỗi it's", URL: "https://j/browse/DEMO-1",
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) do(t *testing.T, method, path string, body io.Reader, ctype string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	req.Host = "localhost:7777"
	req.Header.Set("X-Deck", "test")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	out := map[string]any{}
	if rec.Body.Len() > 0 {
		json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec.Code, out
}

func (f *fixture) json(t *testing.T, method, path string, v any) (int, map[string]any) {
	t.Helper()
	var body io.Reader
	if v != nil {
		b, _ := json.Marshal(v)
		body = bytes.NewReader(b)
	}
	return f.do(t, method, path, body, "application/json")
}

func upload(t *testing.T, f *fixture, name string, data []byte) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	return f.do(t, "POST", "/api/cards/DEMO-1/knowledge", &buf, mw.FormDataContentType())
}

func TestConfigAndCompose(t *testing.T) {
	f := newFixture(t, false)

	code, cfg := f.json(t, "GET", "/api/config", nil)
	if code != 200 || cfg["defaultAccount"] != "acct" {
		t.Fatalf("config %d %v", code, cfg)
	}
	repos := cfg["workspaces"].([]any)[0].(map[string]any)["repos"].([]any)
	if len(repos) != 1 || repos[0].(map[string]any)["rel"] != "platforms/svc" {
		t.Fatalf("repos = %v", repos)
	}

	if code, _ := upload(t, f, "a.txt", []byte("x")); code != http.StatusBadRequest {
		t.Fatalf("upload without workspace = %d", code)
	}
	if code, _ := f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "nope"}); code != 400 {
		t.Fatalf("unknown workspace = %d", code)
	}
	code, saved := f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{
		"workspaceId": "w", "repos": []string{"platforms/svc"}, "extraInfo": "note",
		"links": []map[string]string{{"label": "Doc", "url": " https://doc "}, {"url": ""}},
	})
	if code != 200 || len(saved["knowledge"].([]any)) != 1 {
		t.Fatalf("save %d %v", code, saved)
	}

	for _, bad := range []string{"..", ".", "a/b", `a\b`} {
		if code, _ := upload(t, f, bad, []byte("x")); code != http.StatusBadRequest {
			t.Errorf("upload %q = %d", bad, code)
		}
	}
	code, k := upload(t, f, "spec.md", []byte("hello"))
	if code != 200 {
		t.Fatalf("upload %d %v", code, k)
	}
	copied := filepath.Join(f.ws, "tasks", "DEMO-1", "context", "spec.md")
	if b, err := os.ReadFile(copied); err != nil || string(b) != "hello" {
		t.Fatalf("copied file: %q %v", b, err)
	}

	code, p := f.json(t, "GET", "/api/cards/DEMO-1/preview", nil)
	if code != 200 {
		t.Fatalf("preview %d %v", code, p)
	}
	wantPrompt := "https://j/browse/DEMO-1\nRoot branch: master. Ticket branch: feature/DEMO-1-sua-loi-it-s.\n" +
		"Workspace: " + f.ws + "\nRepos in scope: platforms/svc\nExtra context:\nnote\n" +
		"Knowledge:\n- tasks/DEMO-1/context/spec.md\n- Doc: https://doc"
	if p["prompt"] != wantPrompt || p["branch"] != "feature/DEMO-1-sua-loi-it-s" || p["cwd"] != f.ws {
		t.Fatalf("preview = %#v", p)
	}
	if cmd := p["command"].(string); !strings.HasPrefix(cmd, "CLAUDE_CONFIG_DIR='"+f.cfgDir+"' 'claude' '--session-id' '<session-id>' '-n' 'DEMO-1 · Sửa lỗi it'\\''s'") {
		t.Fatalf("command = %s", cmd)
	}

	if code, _ := f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "permissionMode": "yolo"}); code != 400 {
		t.Fatalf("invalid permission mode = %d", code)
	}
	modeSave := map[string]any{"workspaceId": "w", "repos": []string{"platforms/svc"}, "extraInfo": "note", "permissionMode": "plan"}
	if code, saved := f.json(t, "PUT", "/api/cards/DEMO-1", modeSave); code != 200 || saved["settings"].(map[string]any)["permissionMode"] != "plan" {
		t.Fatalf("save plan %d %v", code, saved)
	}
	if _, p := f.json(t, "GET", "/api/cards/DEMO-1/preview", nil); !strings.Contains(p["command"].(string), "'--permission-mode' 'plan'") {
		t.Fatalf("plan command = %s", p["command"])
	}
	modeSave["permissionMode"] = ""
	f.json(t, "PUT", "/api/cards/DEMO-1", modeSave)
	if _, p := f.json(t, "GET", "/api/cards/DEMO-1/preview", nil); strings.Contains(p["command"].(string), "--permission-mode") {
		t.Fatalf("default command = %s", p["command"])
	}

	id := fmt.Sprint(int64(k["id"].(float64)))
	if code, _ := f.json(t, "DELETE", "/api/cards/DEMO-2/knowledge/"+id, nil); code != 404 {
		t.Fatalf("delete via other card = %d", code)
	}
	if code, _ := f.json(t, "DELETE", "/api/cards/DEMO-1/knowledge/"+id, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if _, err := os.Stat(copied); !os.IsNotExist(err) {
		t.Fatalf("file still there: %v", err)
	}
	if code, _ := f.json(t, "GET", "/api/cards/bad/preview", nil); code != 400 {
		t.Fatalf("bad key = %d", code)
	}
}

func readArgs(t *testing.T, f *fixture, first string) []string {
	t.Helper()
	for i := 0; i < 300; i++ {
		if b, err := os.ReadFile(f.argsLog); err == nil && strings.HasPrefix(string(b), first) {
			return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("fake claude never ran with %s", first)
	return nil
}

func TestExecuteResumeStop(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil); code != 400 {
		t.Fatalf("execute without workspace = %d", code)
	}
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "extraInfo": "it's $(echo no)"})

	events, cancel := f.s.Bus.Subscribe()
	defer cancel()
	code, sess := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 || sess["status"] != "starting" || sess["tmuxName"] != "deck-DEMO-1" || sess["cwd"] != f.ws {
		t.Fatalf("execute %d %v", code, sess)
	}
	select {
	case ev := <-events:
		if ev.Type != "session" {
			t.Fatalf("event %v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no session event")
	}
	id := sess["id"].(string)
	writeTranscript(t, f.cfgDir, id)
	args := readArgs(t, f, "--session-id")
	if args[1] != id || args[3] != "DEMO-1 · Sửa lỗi it's" || args[4] != "--settings" || !strings.Contains(args[5], "autoMemoryDirectory") ||
		!strings.HasPrefix(args[6], "/savvy-flow:savvy-flow https://j/browse/DEMO-1") {
		t.Fatalf("args = %q", args)
	}
	if !strings.Contains(strings.Join(args, "\n"), "Extra context:\nit's $(echo no)") {
		t.Fatalf("prompt not passed verbatim: %q", args)
	}
	script, _ := os.ReadFile(filepath.Join(f.s.Config.DataDir, "run", "DEMO-1-"+id+".sh"))
	if !strings.Contains(string(script), "export CLAUDE_DECK_CARD='DEMO-1'") || !strings.Contains(string(script), "export CLAUDE_CODE_SCROLL_SPEED='3'") {
		t.Fatalf("script = %s", script)
	}

	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil); code != http.StatusConflict {
		t.Fatalf("second execute = %d", code)
	}
	if code, _ := f.json(t, "POST", "/api/sessions/"+id+"/resume", nil); code != http.StatusConflict {
		t.Fatalf("resume while alive = %d", code)
	}

	code, board := f.json(t, "GET", "/api/sessions", nil)
	if list := board["sessions"].([]any); code != 200 || len(list) != 1 || list[0].(map[string]any)["summary"] != "Sửa lỗi it's" {
		t.Fatalf("sessions %d %v", code, board)
	}

	code, stopped := f.json(t, "POST", "/api/sessions/"+id+"/stop", nil)
	if code != 200 || stopped["status"] != "done" {
		t.Fatalf("stop %d %v", code, stopped)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-DEMO-1"); st != tmux.Missing {
		t.Fatalf("tmux after stop = %s", st)
	}

	if sess["permissionMode"] != "" {
		t.Fatalf("launched mode = %v", sess["permissionMode"])
	}
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "extraInfo": "it's $(echo no)", "permissionMode": "plan"})
	os.Remove(f.argsLog)
	code, resumed := f.json(t, "POST", "/api/sessions/"+id+"/resume", nil)
	if code != 200 || resumed["status"] != "starting" || resumed["resumedFrom"] != id || resumed["permissionMode"] != "plan" {
		t.Fatalf("resume %d %v", code, resumed)
	}
	if args := readArgs(t, f, "--resume"); args[1] != id || args[2] != "--permission-mode" || args[3] != "plan" {
		t.Fatalf("resume args = %q", args)
	}

	// The pane exits: reconcile closes the session but leaves nothing else running.
	f.s.Tmux.Command(ctx, "send-keys", "-t", "=deck-DEMO-1:", "C-d").Run()
	for i := 0; i < 100; i++ {
		if st, _ := f.s.Tmux.State(ctx, "deck-DEMO-1"); st == tmux.Dead {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := f.s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Store.GetSession(ctx, id); got.Status != "done" {
		t.Fatalf("after reconcile = %+v", got)
	}

	// A dead pane does not block a new execute.
	code, again := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 || again["id"] == id {
		t.Fatalf("execute after dead %d %v", code, again)
	}
	if latest, _ := f.s.Store.LatestSession(ctx, "DEMO-1"); latest.ID != again["id"] {
		t.Fatalf("latest = %+v", latest)
	}
}

func TestUploadTooLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates 51 MB")
	}
	f := newFixture(t, false)
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w"})
	if code, out := upload(t, f, "big.bin", make([]byte, maxUpload+1<<20)); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("big upload = %d %v", code, out)
	}
}

func TestHookRoute(t *testing.T) {
	f := newFixture(t, false)
	if err := f.s.Store.InsertSession(context.Background(), store.Session{ID: "s1", CardKey: "DEMO-1", Status: "starting"}); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.json(t, "POST", "/hook", map[string]string{"session_id": "nope", "hook_event_name": "Stop"}); code != http.StatusNoContent {
		t.Fatalf("unknown code = %d", code)
	}
	if code, _ := f.json(t, "POST", "/hook", map[string]string{"session_id": "s1", "hook_event_name": "Stop"}); code != http.StatusNoContent {
		t.Fatalf("known code = %d", code)
	}
	if sess, _ := f.s.Store.GetSession(context.Background(), "s1"); sess.Status != "waiting" {
		t.Fatalf("status = %q", sess.Status)
	}
}

func TestExecuteExitedImmediately(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	fake, err := exec.LookPath("claude")
	if b, _ := os.ReadFile(fake); err != nil || !strings.Contains(string(b), "$CLAUDE_CONFIG_DIR/args") {
		t.Fatalf("not the fixture's fake claude: %s %v", fake, err)
	}
	os.WriteFile(fake, []byte("#!/bin/sh\nexit 3\n"), 0o755)
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w"})
	events, cancel := f.s.Bus.Subscribe()
	defer cancel()
	code, sess := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 {
		t.Fatalf("execute %d %v", code, sess)
	}
	f.s.bg.Wait()
	got, _ := f.s.Store.GetSession(ctx, sess["id"].(string))
	if got.Status != "done" || got.Detail != "exited immediately" {
		t.Fatalf("session = %+v", got)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case ev := <-events:
			if m, _ := json.Marshal(ev.Data); ev.Type == "session" && strings.Contains(string(m), "exited immediately") {
				return
			}
		case <-deadline:
			t.Fatal("no done event published")
		}
	}
}

func TestBackgroundReconcilePublishes(t *testing.T) {
	f := newFixture(t, true)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	f.s.Store.InsertSession(ctx, store.Session{ID: "orphan", CardKey: "DEMO-1", TmuxName: "deck-DEMO-1", Status: "running"})
	oldR, oldF, oldC := reconcileEvery, cleanupFirst, cleanupEvery
	reconcileEvery, cleanupFirst, cleanupEvery = 20*time.Millisecond, time.Hour, time.Hour
	t.Cleanup(func() { reconcileEvery, cleanupFirst, cleanupEvery = oldR, oldF, oldC })
	events, cancel := f.s.Bus.Subscribe()
	defer cancel()
	done := make(chan struct{})
	go func() { f.s.RunBackground(ctx); close(done) }()
	select {
	case ev := <-events:
		if s, ok := ev.Data.(*store.Session); ev.Type != "session" || !ok || s.ID != "orphan" || s.Status != "done" {
			t.Fatalf("event %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no reconcile event")
	}
	stop()
	<-done
}

func TestResumeInterrupted(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	chat := func(msg string) string {
		t.Helper()
		code, out := f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w", "message": msg})
		if code != 200 {
			t.Fatalf("create %d %v", code, out)
		}
		id := out["session"].(map[string]any)["id"].(string)
		readArgs(t, f, "--session-id")
		os.Remove(f.argsLog)
		return id
	}
	running := chat("one")  // CHAT-1: has a conversation, taken down with the server
	stopped := chat("two")  // CHAT-2: stopped by the user
	unstarted := chat("go") // CHAT-3: no transcript
	writeTranscript(t, f.cfgDir, running)
	writeTranscript(t, f.cfgDir, stopped)
	if code, _ := f.json(t, "POST", "/api/sessions/"+stopped+"/stop", nil); code != 200 {
		t.Fatalf("stop = %d", code)
	}

	f.s.Tmux.Command(ctx, "kill-server").Run()
	if err := f.s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{running, unstarted} {
		if sess, _ := f.s.Store.GetSession(ctx, id); sess.Status != "done" || sess.Detail != detailInterrupted {
			t.Fatalf("%s after the server went away = %s %q", id, sess.Status, sess.Detail)
		}
	}
	if sess, _ := f.s.Store.GetSession(ctx, stopped); sess.Detail == detailInterrupted {
		t.Fatal("a stopped session was marked interrupted")
	}

	// Nothing happens while no server runs; the deck starts one first.
	f.s.ResumeInterrupted(ctx)
	if _, err := os.Stat(f.argsLog); err == nil {
		t.Fatal("resumed without a tmux server")
	}
	if err := f.s.Tmux.Command(ctx, "new-session", "-d", "-s", "keep").Run(); err != nil {
		t.Fatal(err)
	}
	f.s.ResumeInterrupted(ctx)
	if args := readArgs(t, f, "--resume"); args[1] != running {
		t.Fatalf("resume args = %q", args)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-CHAT-1"); st != tmux.Alive {
		t.Fatalf("CHAT-1 tmux = %s", st)
	}
	for key, want := range map[string]tmux.State{"deck-CHAT-2": tmux.Missing, "deck-CHAT-3": tmux.Missing} {
		if st, _ := f.s.Tmux.State(ctx, key); st != want {
			t.Fatalf("%s tmux = %s", key, st)
		}
	}
	// A session with nothing to resume loses the mark, so the next start leaves it alone.
	if sess, _ := f.s.Store.GetSession(ctx, unstarted); sess.Status != "done" || sess.Detail != "" {
		t.Fatalf("unstarted after resume = %s %q", sess.Status, sess.Detail)
	}
}
