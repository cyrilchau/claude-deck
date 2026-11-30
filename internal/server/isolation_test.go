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
	return f, filepath.Join(f.s.Config.CardsDir, "BO-1")
}

func TestIsolationExecuteAndCleanup(t *testing.T) {
	f, cardDir := isoFixture(t)
	ctx := context.Background()
	code, saved := f.json(t, "PUT", "/api/cards/BO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}})
	if code != 200 || saved["settings"].(map[string]any)["isolate"] != true {
		t.Fatalf("save %d %v", code, saved)
	}
	branch := "feature/BO-1-sua-loi-it-s"
	code, p := f.json(t, "GET", "/api/cards/BO-1/preview", nil)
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

	f.json(t, "PUT", "/api/cards/BO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}, "isolate": false})
	if _, p := f.json(t, "GET", "/api/cards/BO-1/preview", nil); p["cwd"] != f.ws || p["cardDir"] != "" {
		t.Fatalf("isolate off preview = %#v", p)
	}
	f.json(t, "PUT", "/api/cards/BO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}, "isolate": true})

	code, sess := f.json(t, "POST", "/api/cards/BO-1/execute", nil)
	if code != 200 || sess["cwd"] != cardDir {
		t.Fatalf("execute %d %v", code, sess)
	}
	args := readArgs(t, f, "--session-id")
	if args[4] != "--settings" || args[5] != memory {
		t.Fatalf("args = %q", args)
	}
	if c, _ := f.s.Store.GetCard(ctx, "BO-1"); c.CardDir != cardDir {
		t.Fatalf("card_dir = %q", c.CardDir)
	}
	if got, _ := os.Readlink(filepath.Join(cardDir, "platforms")); got != filepath.Join(f.ws, "platforms") {
		t.Fatalf("platforms link = %q", got)
	}

	code, wl := f.json(t, "GET", "/api/cards/BO-1/worktrees", nil)
	list, _ := wl["worktrees"].([]any)
	if code != 200 || len(list) != 1 || list[0].(map[string]any)["branch"] != branch || list[0].(map[string]any)["rel"] != "api" {
		t.Fatalf("worktrees %d %v", code, wl)
	}

	if code, _ := f.json(t, "POST", "/api/cards/BO-1/cleanup", nil); code != http.StatusConflict {
		t.Fatalf("cleanup while alive = %d", code)
	}
	f.json(t, "POST", "/api/sessions/"+sess["id"].(string)+"/stop", nil)
	code, rep := f.json(t, "POST", "/api/cards/BO-1/cleanup", nil)
	res, _ := rep["results"].([]any)
	if code != 200 || len(res) != 1 || res[0].(map[string]any)["removed"] != true || rep["cardDirRemoved"] != true {
		t.Fatalf("cleanup %d %v", code, rep)
	}
	if c, _ := f.s.Store.GetCard(ctx, "BO-1"); c.CardDir != "" {
		t.Fatalf("card_dir not cleared: %q", c.CardDir)
	}
	if _, err := os.Lstat(cardDir); !os.IsNotExist(err) {
		t.Fatalf("card dir still there: %v", err)
	}

	// master is checked out in the clone itself.
	f.json(t, "PUT", "/api/cards/BO-2", map[string]any{"workspaceId": "w", "repos": []string{"api"}, "branch": "master"})
	code, out := f.json(t, "POST", "/api/cards/BO-2/execute", nil)
	if code != http.StatusUnprocessableEntity || !strings.Contains(out["error"].(string), "already checked out at") {
		t.Fatalf("execute on checked-out branch %d %v", code, out)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-BO-2"); st != tmux.Missing {
		t.Fatalf("session started despite prepare error: %s", st)
	}
}

func TestAutoCleanupDoneCards(t *testing.T) {
	f, cardDir := isoFixture(t)
	ctx := context.Background()
	if _, err := isolation.Prepare(ctx, isolation.Spec{
		Key: "BO-1", WorkspacePath: f.ws, CardsDir: f.s.Config.CardsDir, Branch: "feature/BO-1", Base: "master", Repos: []string{"api"},
	}); err != nil {
		t.Fatal(err)
	}
	gitT(t, filepath.Join(cardDir, "api"), "push", "-q", "-u", "origin", "HEAD")
	f.s.Store.SetCardDir(ctx, "BO-1", cardDir)
	f.s.Store.SaveCardSettings(ctx, "BO-3", store.CardSettings{})
	f.s.Store.SetCardDir(ctx, "BO-3", filepath.Join(f.s.Config.CardsDir, "BO-3"))

	var lookups atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/search/jql":
			w.Write([]byte(`{"issues":[],"isLast":true}`))
		case "/rest/api/3/issue/BO-1":
			w.Write([]byte(`{"key":"BO-1","fields":{"summary":"S","status":{"name":"Closed","statusCategory":{"key":"done"}}}}`))
		case "/rest/api/3/issue/BO-3":
			lookups.Add(1)
			w.Write([]byte(`{"key":"BO-3","fields":{"summary":"S","status":{"name":"Doing","statusCategory":{"key":"indeterminate"}}}}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	f.s.Jira = func(context.Context) (*jira.Client, error) { return jira.New(srv.URL, "me@x.com", "tok"), nil }

	if code, _ := f.json(t, "GET", "/api/board", nil); code != 200 {
		t.Fatalf("board = %d", code)
	}
	f.s.bg.Wait()
	if c, _ := f.s.Store.GetCard(ctx, "BO-1"); c.CardDir != "" || c.StatusCategory != "done" {
		t.Fatalf("card after auto-cleanup = %+v", c)
	}
	if _, err := os.Lstat(cardDir); !os.IsNotExist(err) {
		t.Fatalf("card dir still there: %v", err)
	}
	// BO-3 is not Done: its dir stays and it is not looked up again within 10 minutes.
	f.json(t, "GET", "/api/board", nil)
	f.s.bg.Wait()
	if c, _ := f.s.Store.GetCard(ctx, "BO-3"); c.CardDir == "" || lookups.Load() != 1 {
		t.Fatalf("BO-3 = %+v, lookups %d", c, lookups.Load())
	}
}
