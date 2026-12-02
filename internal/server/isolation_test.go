package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"claude-deck/internal/isolation"
	"claude-deck/internal/jira"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
	"claude-deck/internal/workspace"
)

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// isoFixture adds a real git repo (bare remote + clone) at <ws>/api and a temp cards dir.
func isoFixture(t *testing.T) (*fixture, string) {
	t.Helper()
	f := newFixture(t, true)
	tmp := t.TempDir()
	cfg := filepath.Join(tmp, "gitconfig")
	os.WriteFile(cfg, []byte("[user]\n\tname = t\n\temail = t@t\n[init]\n\tdefaultBranch = master\n"), 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	bare, seed, clone := filepath.Join(tmp, "api.git"), filepath.Join(tmp, "seed"), filepath.Join(tmp, "api")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	gitT(t, tmp, "clone", "-q", bare, seed)
	gitT(t, seed, "commit", "-q", "--allow-empty", "-m", "init")
	gitT(t, seed, "push", "-q", "origin", "master")
	gitT(t, tmp, "clone", "-q", bare, clone)
	os.Symlink(clone, filepath.Join(f.ws, "api"))
	f.s.Config.CardsDir = filepath.Join(tmp, "cards")
	return f, filepath.Join(f.s.Config.CardsDir, "DEMO-1")
}

func TestIsolationExecuteAndCleanup(t *testing.T) {
	f, cardDir := isoFixture(t)
	ctx := context.Background()
	code, saved := f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}})
	if code != 200 || saved["settings"].(map[string]any)["isolate"] != true {
		t.Fatalf("save %d %v", code, saved)
	}
	branch := "feature/DEMO-1-sua-loi-it-s"
	code, p := f.json(t, "GET", "/api/cards/DEMO-1/preview", nil)
	if code != 200 || p["cwd"] != cardDir || p["cardDir"] != cardDir ||
		!strings.Contains(p["prompt"].(string), "\nRepos in scope: api\nWorktrees (already on "+branch+"): "+cardDir+"/api") {
		t.Fatalf("preview %d %#v", code, p)
	}
	memory := `{"autoMemoryDirectory":"` + workspace.MemoryDir(f.ws) + `"}`
	if !strings.Contains(p["command"].(string), "'--settings' '"+memory+"'") {
		t.Fatalf("command = %s", p["command"])
	}
	if _, err := os.Lstat(cardDir); !os.IsNotExist(err) {
		t.Fatal("preview must not build the card dir")
	}

	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}, "isolate": false})
	if _, p := f.json(t, "GET", "/api/cards/DEMO-1/preview", nil); p["cwd"] != f.ws || p["cardDir"] != "" {
		t.Fatalf("isolate off preview = %#v", p)
	}
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}, "isolate": true})

	code, sess := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 || sess["cwd"] != cardDir {
		t.Fatalf("execute %d %v", code, sess)
	}
	args := readArgs(t, f, "--session-id")
	if args[4] != "--settings" || args[5] != memory {
		t.Fatalf("args = %q", args)
	}
	if c, _ := f.s.Store.GetCard(ctx, "DEMO-1"); c.CardDir != cardDir {
		t.Fatalf("card_dir = %q", c.CardDir)
	}
	if got, _ := os.Readlink(filepath.Join(cardDir, "platforms")); got != filepath.Join(f.ws, "platforms") {
		t.Fatalf("platforms link = %q", got)
	}

	code, wl := f.json(t, "GET", "/api/cards/DEMO-1/worktrees", nil)
	list, _ := wl["worktrees"].([]any)
	if code != 200 || len(list) != 1 || list[0].(map[string]any)["branch"] != branch || list[0].(map[string]any)["rel"] != "api" {
		t.Fatalf("worktrees %d %v", code, wl)
	}

	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/cleanup", nil); code != http.StatusConflict {
		t.Fatalf("cleanup while alive = %d", code)
	}
	f.json(t, "POST", "/api/sessions/"+sess["id"].(string)+"/stop", nil)
	if code, rep := f.json(t, "POST", "/api/cards/DEMO-1/cleanup", nil); code != 200 ||
		rep["results"].([]any)[0].(map[string]any)["reason"] != "no upstream" {
		t.Fatalf("cleanup before push %d %v", code, rep)
	}
	gitT(t, filepath.Join(cardDir, "api"), "push", "-q", "-u", "origin", "HEAD")
	code, rep := f.json(t, "POST", "/api/cards/DEMO-1/cleanup", nil)
	res, _ := rep["results"].([]any)
	if code != 200 || len(res) != 1 || res[0].(map[string]any)["removed"] != true || rep["cardDirRemoved"] != true {
		t.Fatalf("cleanup %d %v", code, rep)
	}
	if c, _ := f.s.Store.GetCard(ctx, "DEMO-1"); c.CardDir != "" {
		t.Fatalf("card_dir not cleared: %q", c.CardDir)
	}
	if _, err := os.Lstat(cardDir); !os.IsNotExist(err) {
		t.Fatalf("card dir still there: %v", err)
	}

	// master is checked out in the clone itself.
	f.json(t, "PUT", "/api/cards/DEMO-2", map[string]any{"workspaceId": "w", "repos": []string{"api"}, "branch": "master"})
	code, out := f.json(t, "POST", "/api/cards/DEMO-2/execute", nil)
	if code != http.StatusUnprocessableEntity || !strings.Contains(out["error"].(string), "already checked out at") {
		t.Fatalf("execute on checked-out branch %d %v", code, out)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-DEMO-2"); st != tmux.Missing {
		t.Fatalf("session started despite prepare error: %s", st)
	}
}

func TestAutoCleanupDoneCards(t *testing.T) {
	f, cardDir := isoFixture(t)
	ctx := context.Background()
	if _, err := isolation.Prepare(ctx, isolation.Spec{
		Key: "DEMO-1", WorkspacePath: f.ws, CardsDir: f.s.Config.CardsDir, Branch: "feature/DEMO-1", Base: "master", Repos: []string{"api"},
	}); err != nil {
		t.Fatal(err)
	}
	gitT(t, filepath.Join(cardDir, "api"), "push", "-q", "-u", "origin", "HEAD")
	f.s.Store.SetCardDir(ctx, "DEMO-1", cardDir)
	f.s.Store.SaveCardSettings(ctx, "DEMO-3", store.CardSettings{})
	f.s.Store.SetCardDir(ctx, "DEMO-3", filepath.Join(f.s.Config.CardsDir, "DEMO-3"))

	var lookups atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/search/jql":
			w.Write([]byte(`{"issues":[],"isLast":true}`))
		case "/rest/api/3/field":
			w.Write([]byte(`[]`))
		case "/rest/api/3/issue/DEMO-1":
			w.Write([]byte(`{"key":"DEMO-1","fields":{"summary":"S","status":{"name":"Closed","statusCategory":{"key":"done"}}}}`))
		case "/rest/api/3/issue/DEMO-3":
			lookups.Add(1)
			w.Write([]byte(`{"key":"DEMO-3","fields":{"summary":"S","status":{"name":"Doing","statusCategory":{"key":"indeterminate"}}}}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	f.s.Jira = func(context.Context) (*jira.Client, error) { return jira.New(srv.URL, "me@x.com", "tok"), nil }

	// The board no longer triggers cleanup; the background loop does.
	if code, _ := f.json(t, "GET", "/api/board", nil); code != 200 {
		t.Fatalf("board = %d", code)
	}
	if _, err := os.Lstat(cardDir); err != nil {
		t.Fatalf("board request cleaned up: %v", err)
	}
	f.s.AutoCleanup(ctx)
	if c, _ := f.s.Store.GetCard(ctx, "DEMO-1"); c.CardDir != "" || c.StatusCategory != "done" {
		t.Fatalf("card after auto-cleanup = %+v", c)
	}
	if _, err := os.Lstat(cardDir); !os.IsNotExist(err) {
		t.Fatalf("card dir still there: %v", err)
	}
	// DEMO-3 is not Done: its dir stays and it is not looked up again within 10 minutes.
	f.s.AutoCleanup(ctx)
	if c, _ := f.s.Store.GetCard(ctx, "DEMO-3"); c.CardDir == "" || lookups.Load() != 1 {
		t.Fatalf("DEMO-3 = %+v, lookups %d", c, lookups.Load())
	}
}

// executeThenClean runs DEMO-1 in worktrees, stops it and cleans its card dir away.
func executeThenClean(t *testing.T, f *fixture, cardDir string) string {
	t.Helper()
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}})
	code, sess := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 {
		t.Fatalf("execute %d %v", code, sess)
	}
	id := sess["id"].(string)
	writeTranscript(t, f.cfgDir, id)
	readArgs(t, f, "--session-id")
	gitT(t, filepath.Join(cardDir, "api"), "push", "-q", "-u", "origin", "HEAD")
	f.json(t, "POST", "/api/sessions/"+id+"/stop", nil)
	if code, rep := f.json(t, "POST", "/api/cards/DEMO-1/cleanup", nil); code != 200 || rep["cardDirRemoved"] != true {
		t.Fatalf("cleanup %d %v", code, rep)
	}
	os.Remove(f.argsLog)
	return id
}

func TestResumeRebuildsCleanedCardDir(t *testing.T) {
	f, cardDir := isoFixture(t)
	ctx := context.Background()
	id := executeThenClean(t, f, cardDir)
	code, resumed := f.json(t, "POST", "/api/sessions/"+id+"/resume", nil)
	if code != 200 || resumed["cwd"] != cardDir {
		t.Fatalf("resume %d %v", code, resumed)
	}
	if args := readArgs(t, f, "--resume"); args[1] != id {
		t.Fatalf("resume args = %q", args)
	}
	out, err := exec.Command("git", "-C", filepath.Join(cardDir, "api"), "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(out)) != "feature/DEMO-1-sua-loi-it-s" {
		t.Fatalf("rebuilt worktree branch = %q %v", out, err)
	}
	if c, _ := f.s.Store.GetCard(ctx, "DEMO-1"); c.CardDir != cardDir {
		t.Fatalf("card_dir = %q", c.CardDir)
	}
	f.s.bg.Wait()
	if got, _ := f.s.Store.GetSession(ctx, id); got.Status == "done" {
		t.Fatalf("resumed session = %+v", got)
	}
}

func TestResumeRefusesUnrebuildableCwd(t *testing.T) {
	f, cardDir := isoFixture(t)
	ctx := context.Background()
	id := executeThenClean(t, f, cardDir)
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}, "isolate": false})
	code, out := f.json(t, "POST", "/api/sessions/"+id+"/resume", nil)
	if code != http.StatusConflict || !strings.Contains(out["error"].(string), cardDir) {
		t.Fatalf("resume %d %v", code, out)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-DEMO-1"); st != tmux.Missing {
		t.Fatalf("tmux started: %s", st)
	}
	if got, _ := f.s.Store.GetSession(ctx, id); got.Status != "done" {
		t.Fatalf("session = %+v", got)
	}

	// A missing cwd outside the cards dir is refused as well.
	gone := filepath.Join(t.TempDir(), "gone")
	f.s.Store.InsertSession(ctx, store.Session{ID: "s-gone", CardKey: "DEMO-1", AccountID: "acct", WorkspaceID: "w", Cwd: gone, Status: "done"})
	writeTranscript(t, f.cfgDir, "s-gone")
	if code, out := f.json(t, "POST", "/api/sessions/s-gone/resume", nil); code != http.StatusConflict ||
		!strings.Contains(out["error"].(string), "no longer exists") {
		t.Fatalf("resume outside cards dir %d %v", code, out)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-DEMO-1"); st != tmux.Missing {
		t.Fatalf("tmux started: %s", st)
	}
}
