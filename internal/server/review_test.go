package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"claude-deck/internal/store"
	"claude-deck/internal/workspace"
)

func TestReviewIsolatedCard(t *testing.T) {
	f, cardDir := isoFixture(t)
	workspace.Forget(f.ws)
	t.Cleanup(func() { workspace.Forget(f.ws) })
	if code, body := f.json(t, "GET", "/api/cards/DEMO-1/review", nil); code != 200 ||
		body["note"] != "No repo on a DEMO-1 branch in this ticket's sessions yet; pick repos in Compose to review changes" ||
		len(body["repos"].([]any)) != 0 {
		t.Fatalf("no repos: %d %v", code, body)
	}
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}})
	if code, sess := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil); code != 200 {
		t.Fatalf("execute %d %v", code, sess)
	}
	wt := filepath.Join(cardDir, "api")
	os.WriteFile(filepath.Join(wt, "main.go"), []byte("package main\n"), 0o644)
	gitT(t, wt, "add", ".")
	gitT(t, wt, "commit", "-q", "-m", "add main")
	os.WriteFile(filepath.Join(wt, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(wt, "todo.txt"), []byte("later\n"), 0o644)

	code, body := f.json(t, "GET", "/api/cards/DEMO-1/review", nil)
	repos, _ := body["repos"].([]any)
	if code != 200 || len(repos) != 1 || body["cardDir"] != cardDir || body["alive"] != true {
		t.Fatalf("review %d %v", code, body)
	}
	r := repos[0].(map[string]any)
	if r["path"] != wt || r["branch"] != "feature/DEMO-1-sua-loi-it-s" || r["base"] != "origin/master" ||
		r["uncommitted"] != true || r["ahead"] != float64(1) || len(r["commits"].([]any)) != 1 {
		t.Fatalf("repo %v", r)
	}
	got := map[string]string{}
	for _, x := range r["files"].([]any) {
		file := x.(map[string]any)
		got[file["path"].(string)] = file["status"].(string)
	}
	if len(got) != 2 || got["main.go"] != "A" || got["todo.txt"] != "A" {
		t.Fatalf("files %v", got)
	}

	if code, _ := f.json(t, "GET", "/api/cards/DEMO-1/review?scope=bad", nil); code != 400 {
		t.Fatalf("bad scope %d", code)
	}
	if code, _ := f.json(t, "GET", "/api/cards/DEMO-1/review?scope=session", nil); code != 400 {
		t.Fatalf("old session scope %d", code)
	}
	code, body = f.json(t, "GET", "/api/cards/DEMO-1/review?scope=unpushed", nil)
	repos, _ = body["repos"].([]any)
	if code != 200 || body["scope"] != "unpushed" || len(repos) != 1 {
		t.Fatalf("unpushed scope %d %v", code, body)
	}
}

func TestReviewSend(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	if code, _ := f.json(t, "POST", "/api/cards/bad/review/send", map[string]any{"message": "x"}); code != 400 {
		t.Fatalf("invalid key %d", code)
	}
	if code, body := f.json(t, "POST", "/api/cards/DEMO-1/review/send", map[string]any{"message": "x"}); code != 409 ||
		body["error"] != "Start or resume the session to send comments" {
		t.Fatalf("missing session %d %v", code, body)
	}
	if err := f.s.Tmux.Start(ctx, "deck-DEMO-1", t.TempDir(), "cat"); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/review/send", map[string]any{"message": "  "}); code != 400 {
		t.Fatalf("empty message %d", code)
	}
	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/review/send", map[string]any{"message": strings.Repeat("x", 20<<10+1)}); code != 413 {
		t.Fatalf("large message %d", code)
	}
	msg := "Review comments for DEMO-1:\n- api/main.go:3 — rename this\nPlease address these."
	if code, body := f.json(t, "POST", "/api/cards/DEMO-1/review/send", map[string]any{"message": msg}); code != 200 {
		t.Fatalf("send %d %v", code, body)
	}
	var pane string
	for i := 0; i < 50; i++ {
		out, _ := f.s.Tmux.Command(ctx, "capture-pane", "-p", "-t", "=deck-DEMO-1:").Output()
		pane = string(out)
		if strings.Contains(pane, "Please address these.") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, want := range []string{"Review comments for DEMO-1:", "- api/main.go:3 — rename this", "Please address these."} {
		if !strings.Contains(pane, want) {
			t.Fatalf("pane missing %q:\n%s", want, pane)
		}
	}
	var n int
	f.s.Store.DB.QueryRow(`SELECT COUNT(*) FROM prompts WHERE card_key = 'DEMO-1' AND command = 'review' AND prompt = ?`, msg).Scan(&n)
	if n != 1 {
		t.Fatalf("prompt rows = %d", n)
	}

	// A pane whose command exited is dead, not alive.
	if err := f.s.Tmux.Start(ctx, "deck-DEMO-2", t.TempDir(), "true"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if code, _ := f.json(t, "POST", "/api/cards/DEMO-2/review/send", map[string]any{"message": "x"}); code != 409 {
		t.Fatalf("dead session %d", code)
	}
}

func TestOpenEndpoints(t *testing.T) {
	f, cardDir := isoFixture(t)
	workspace.Forget(f.ws)
	t.Cleanup(func() { workspace.Forget(f.ws) })
	var calls [][]string
	oldRun, oldRoots, oldITerm := openRunner, appRoots, itermApp
	openRunner = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		return nil, nil
	}
	apps := t.TempDir()
	appRoots = func() []string { return []string{filepath.Join(apps, "none"), apps} }
	itermApp = filepath.Join(apps, "iTerm.app")
	t.Cleanup(func() { openRunner, appRoots, itermApp = oldRun, oldRoots, oldITerm })

	last := func() string {
		if len(calls) == 0 {
			return ""
		}
		return strings.Join(calls[len(calls)-1], "|")
	}
	if code, body := f.json(t, "POST", "/api/workspaces/w/open", map[string]any{"app": "vscode"}); code != 404 ||
		body["error"] != "VS Code is not installed" || len(calls) != 0 {
		t.Fatalf("vscode missing %d %v %v", code, body, calls)
	}
	for _, tc := range []struct {
		path string
		body map[string]any
		want int
	}{
		{"/api/workspaces/w/open", map[string]any{"app": "emacs"}, 400},
		{"/api/workspaces/Bad%20Id/open", map[string]any{"app": "terminal"}, 400},
		{"/api/workspaces/nope/open", map[string]any{"app": "terminal"}, 404},
		{"/api/cards/bad/open", map[string]any{"app": "terminal"}, 400},
		{"/api/cards/DEMO-9/open", map[string]any{"app": "terminal"}, 404},
		{"/api/cards/DEMO-1/open", map[string]any{"app": "terminal"}, 400}, // no workspace saved
	} {
		if code, _ := f.json(t, "POST", tc.path, tc.body); code != tc.want {
			t.Fatalf("%s %v = %d, want %d", tc.path, tc.body, code, tc.want)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("open ran on a rejected request: %v", calls)
	}

	if code, _ := f.json(t, "POST", "/api/workspaces/w/open", map[string]any{"app": "terminal"}); code != 200 || last() != "open|-a|Terminal|"+f.ws {
		t.Fatalf("terminal %d %q", code, last())
	}
	os.MkdirAll(itermApp, 0o755)
	code := filepath.Join(apps, "Visual Studio Code.app")
	os.MkdirAll(code, 0o755)
	if c, _ := f.json(t, "POST", "/api/workspaces/w/open", map[string]any{"app": "terminal"}); c != 200 || last() != "open|-a|iTerm|"+f.ws {
		t.Fatalf("iterm %d %q", c, last())
	}
	if c, _ := f.json(t, "POST", "/api/workspaces/w/open", map[string]any{"app": "vscode"}); c != 200 || last() != "open|-a|"+code+"|"+f.ws {
		t.Fatalf("vscode %d %q", c, last())
	}

	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "repos": []string{"api"}})
	real, _ := filepath.EvalSymlinks(filepath.Join(f.ws, "api"))
	if c, _ := f.json(t, "POST", "/api/cards/DEMO-1/open", map[string]any{"app": "vscode"}); c != 200 || last() != "open|-a|"+code+"|"+f.ws {
		t.Fatalf("card without card dir %d %q", c, last())
	}
	if c, _ := f.json(t, "POST", "/api/cards/DEMO-1/open", map[string]any{"app": "vscode", "repo": "api"}); c != 200 || last() != "open|-a|"+code+"|"+real {
		t.Fatalf("repo without worktree %d %q", c, last())
	}
	if c, _ := f.json(t, "POST", "/api/cards/DEMO-1/open", map[string]any{"app": "vscode", "repo": "../etc"}); c != 404 {
		t.Fatalf("unknown repo %d", c)
	}
	if c, s := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil); c != 200 {
		t.Fatalf("execute %d %v", c, s)
	}
	if c, _ := f.json(t, "POST", "/api/cards/DEMO-1/open", map[string]any{"app": "terminal"}); c != 200 || last() != "open|-a|iTerm|"+cardDir {
		t.Fatalf("card dir %d %q", c, last())
	}
	if c, _ := f.json(t, "POST", "/api/cards/DEMO-1/open", map[string]any{"app": "vscode", "repo": "api"}); c != 200 ||
		last() != "open|-a|"+code+"|"+filepath.Join(cardDir, "api") {
		t.Fatalf("worktree %d %q", c, last())
	}
}

func TestOpenPath(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	var calls [][]string
	oldRun, oldRoots := openRunner, appRoots
	openRunner = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		return nil, nil
	}
	apps := t.TempDir()
	appRoots = func() []string { return []string{apps} }
	t.Cleanup(func() { openRunner, appRoots = oldRun, oldRoots })
	last := func() string {
		if len(calls) == 0 {
			return ""
		}
		return strings.Join(calls[len(calls)-1], "|")
	}
	open := func(body map[string]any) int {
		t.Helper()
		code, _ := f.json(t, "POST", "/api/cards/DEMO-1/open-path", body)
		return code
	}

	if code := open(map[string]any{"path": "readme.md"}); code != 400 {
		t.Fatalf("relative path without workspace = %d", code)
	}
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w"})
	os.WriteFile(filepath.Join(f.ws, "readme.md"), []byte("x"), 0o600)
	if code := open(map[string]any{"path": "readme.md"}); code != 204 || last() != "open|-R|"+filepath.Join(f.ws, "readme.md") {
		t.Fatalf("workspace-relative without VS Code %d %q", code, last())
	}

	cwd := t.TempDir()
	os.MkdirAll(filepath.Join(cwd, "internal", "dir with space"), 0o755)
	os.WriteFile(filepath.Join(cwd, "internal", "a.go"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(cwd, "internal", "dir with space", "b c.go"), []byte("x"), 0o600)
	f.s.Store.InsertSession(ctx, store.Session{ID: "s1", CardKey: "DEMO-1", AccountID: "acct", WorkspaceID: "w", Cwd: cwd, Status: "done"})
	home := t.TempDir()
	f.s.Config.Home = home
	os.WriteFile(filepath.Join(home, "notes.md"), []byte("x"), 0o600)

	code := filepath.Join(apps, "Visual Studio Code.app")
	os.MkdirAll(code, 0o755)
	for _, tc := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"path": "internal/a.go", "line": 12, "col": 3}, "open|vscode://file" + filepath.Join(cwd, "internal", "a.go") + ":12:3"},
		{map[string]any{"path": "./internal/a.go", "line": 7}, "open|vscode://file" + filepath.Join(cwd, "internal", "a.go") + ":7"},
		{map[string]any{"path": "internal/dir with space/b c.go"}, "open|vscode://file" + strings.ReplaceAll(filepath.Join(cwd, "internal", "dir with space", "b c.go"), " ", "%20")},
		{map[string]any{"path": "~/notes.md"}, "open|vscode://file" + filepath.Join(home, "notes.md")},
		{map[string]any{"path": filepath.Join(cwd, "internal")}, "open|-R|" + filepath.Join(cwd, "internal")},
	} {
		if c := open(tc.body); c != 204 || last() != tc.want {
			t.Fatalf("%v = %d %q, want %q", tc.body, c, last(), tc.want)
		}
	}

	n := len(calls)
	for _, tc := range []struct {
		path string
		body any
		want int
	}{
		{"/api/cards/bad/open-path", map[string]any{"path": "internal/a.go"}, 400},
		{"/api/cards/DEMO-9/open-path", map[string]any{"path": "internal/a.go"}, 404},
		{"/api/cards/DEMO-1/open-path", map[string]any{"path": ""}, 400},
		{"/api/cards/DEMO-1/open-path", map[string]any{"path": "a\x00b"}, 400},
		{"/api/cards/DEMO-1/open-path", map[string]any{"path": "internal/a.go", "line": -1}, 400},
		{"/api/cards/DEMO-1/open-path", map[string]any{"path": strings.Repeat("a/", 2049)}, 400},
		{"/api/cards/DEMO-1/open-path", map[string]any{"path": "internal/missing.go"}, 404},
		{"/api/cards/DEMO-1/open-path", "not an object", 400},
	} {
		if c, _ := f.json(t, "POST", tc.path, tc.body); c != tc.want {
			t.Fatalf("%s %v = %d, want %d", tc.path, tc.body, c, tc.want)
		}
	}
	if len(calls) != n {
		t.Fatalf("open ran on a rejected request: %v", calls[n:])
	}
}

func TestReviewChat(t *testing.T) {
	f, _ := isoFixture(t)
	ctx := context.Background()
	card, err := f.s.Store.CreateChatCard(ctx, func(int) string { return "mine" }, store.CardSettings{WorkspaceID: "w", AccountID: "acct"})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/cards/" + card.Key + "/review"
	if code, body := f.json(t, "GET", path, nil); code != 200 || body["note"] != "This chat has not edited files in a git repo" || len(body["repos"].([]any)) != 0 {
		t.Fatalf("no edits %d %v", code, body)
	}

	repo, _ := filepath.EvalSymlinks(filepath.Join(f.ws, "api"))
	gitT(t, repo, "checkout", "-q", "-b", "feature/x")
	os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644)
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-q", "-m", "add a")
	os.WriteFile(filepath.Join(repo, "b.go"), []byte("package a\n"), 0o644)
	outside := filepath.Join(t.TempDir(), "notes.md")
	os.WriteFile(outside, []byte("x\n"), 0o644)
	f.s.Store.InsertSession(ctx, store.Session{ID: "c1", CardKey: card.Key, AccountID: "acct", WorkspaceID: "w", Cwd: f.ws, Status: "done"})
	writeTranscript(t, f.cfgDir, "c1",
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"`+filepath.Join(repo, "a.go")+`"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"`+filepath.Join(repo, "b.go")+`"}},{"type":"tool_use","name":"Write","input":{"file_path":"`+outside+`"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/etc/hosts"}}]}}`,
	)
	sub := filepath.Join(f.cfgDir, "projects", "-tmp-ws", "c1", "subagents")
	os.MkdirAll(sub, 0o755)
	os.WriteFile(filepath.Join(sub, "agent-1.jsonl"), []byte(`{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"tool_use","name":"MultiEdit","input":{"edits":[],"file_path":"`+filepath.Join(repo, "c.go")+`"}}]}}`+"\n"), 0o600)
	os.WriteFile(filepath.Join(repo, "c.go"), []byte("package a\n"), 0o644)

	code, body := f.json(t, "GET", path, nil)
	repos, _ := body["repos"].([]any)
	if code != 200 || len(repos) != 1 {
		t.Fatalf("review %d %v", code, body)
	}
	r := repos[0].(map[string]any)
	if r["rel"] != "api" || r["path"] != repo || r["branch"] != "feature/x" || r["base"] != "origin/master" ||
		r["ahead"] != float64(1) || r["uncommitted"] != true || len(r["files"].([]any)) != 3 {
		t.Fatalf("repo %v", r)
	}

	var calls [][]string
	oldRun := openRunner
	openRunner = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		return nil, nil
	}
	t.Cleanup(func() { openRunner = oldRun })
	if c, _ := f.json(t, "POST", "/api/cards/"+card.Key+"/open", map[string]any{"app": "terminal", "repo": "api"}); c != 200 ||
		len(calls) != 1 || calls[0][len(calls[0])-1] != repo {
		t.Fatalf("open chat repo %d %v", c, calls)
	}
	if c, _ := f.json(t, "POST", "/api/cards/"+card.Key+"/open", map[string]any{"app": "terminal", "repo": "other"}); c != 404 {
		t.Fatalf("open unknown repo %d", c)
	}
}

func TestReviewChatTranscriptsAndBash(t *testing.T) {
	f, _ := isoFixture(t)
	ctx := context.Background()
	card, err := f.s.Store.CreateChatCard(ctx, func(int) string { return "mine" }, store.CardSettings{WorkspaceID: "w", AccountID: "acct"})
	if err != nil {
		t.Fatal(err)
	}
	api, _ := filepath.EvalSymlinks(filepath.Join(f.ws, "api"))
	newRepo := func(name string, branch bool) string {
		dir, _ := filepath.EvalSymlinks(t.TempDir())
		dir = filepath.Join(dir, name)
		os.MkdirAll(dir, 0o755)
		gitT(t, dir, "init", "-q")
		os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644)
		gitT(t, dir, "add", ".")
		gitT(t, dir, "commit", "-q", "-m", "init")
		if branch {
			gitT(t, dir, "checkout", "-q", "-b", "feature/x")
			gitT(t, dir, "mv", "a.txt", "b.txt")
			gitT(t, dir, "commit", "-q", "-m", "move")
		}
		return dir
	}
	web, read := newRepo("web", true), newRepo("read", false)
	os.MkdirAll(filepath.Join(web, "src"), 0o755)

	f.s.Store.InsertSession(ctx, store.Session{ID: "c1", CardKey: card.Key, AccountID: "acct", WorkspaceID: "w", Cwd: f.ws, Status: "waiting"})
	f.s.Store.AddSessionAlias(ctx, "c1-later", "c1")
	writeTranscript(t, f.cfgDir, "c1",
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"`+filepath.Join(api, "x.go")+`"}}]}}`)
	later := writeTranscript(t, f.cfgDir, "c1-later",
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"cd -P `+web+`/src && git mv a b"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"git -C '`+read+`' status --short"}}]}}`)
	soon := time.Now().Add(time.Minute)
	os.Chtimes(later, soon, soon)

	code, body := f.json(t, "GET", "/api/cards/"+card.Key+"/review?scope=branch", nil)
	repos, _ := body["repos"].([]any)
	var got []string
	for _, r := range repos {
		got = append(got, r.(map[string]any)["path"].(string))
	}
	if code != 200 || !slices.Equal(got, []string{api, web}) {
		t.Fatalf("review %d paths %v body %v", code, got, body)
	}
}

func TestCommandDirs(t *testing.T) {
	got := commandDirs(`cd -P /a/b && x; cd "/c d" ; git -C /e log | (cd rel && y); echo cd /f; cd ~/g`)
	if want := []string{"/a/b", "/c d", "/e", "/f"}; !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestLabelRepos(t *testing.T) {
	got := labelRepos([]string{"/x/BO-1/api", "/x/web", "/y/master/api"})
	want := []chatRepo{{Rel: "BO-1/api", Dir: "/x/BO-1/api"}, {Rel: "web", Dir: "/x/web"}, {Rel: "master/api", Dir: "/y/master/api"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestReviewChatRootBranch(t *testing.T) {
	f, cardDir := isoFixture(t)
	ctx := context.Background()
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "baseBranch": "develop"})
	clone, _ := filepath.EvalSymlinks(filepath.Join(f.ws, "api"))
	wt := filepath.Join(cardDir, "nested", "api")
	gitT(t, clone, "worktree", "add", "-q", "-b", "feature/DEMO-1", wt, "origin/master")
	wt, _ = filepath.EvalSymlinks(wt)
	card, err := f.s.Store.CreateChatCard(ctx, func(int) string { return "mine" }, store.CardSettings{WorkspaceID: "w", AccountID: "acct"})
	if err != nil {
		t.Fatal(err)
	}
	f.s.Store.InsertSession(ctx, store.Session{ID: "c1", CardKey: card.Key, AccountID: "acct", WorkspaceID: "w", Cwd: f.ws, Status: "done"})
	writeTranscript(t, f.cfgDir, "c1", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"`+filepath.Join(wt, "x.go")+`"}}]}}`)
	code, body := f.json(t, "GET", "/api/cards/"+card.Key+"/review", nil)
	repos, _ := body["repos"].([]any)
	if code != 200 || len(repos) != 1 {
		t.Fatalf("review %d %v", code, body)
	}
	if r := repos[0].(map[string]any); r["path"] != wt || r["base"] != "develop" {
		t.Fatalf("repo %v", r)
	}
}

func TestReviewTicketWithoutReposUsesTranscript(t *testing.T) {
	f, _ := isoFixture(t)
	ctx := context.Background()
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w", "accountId": "acct"})
	newRepo := func(name, branch string) string {
		dir, _ := filepath.EvalSymlinks(t.TempDir())
		dir = filepath.Join(dir, name)
		os.MkdirAll(dir, 0o755)
		gitT(t, dir, "init", "-q")
		os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644)
		gitT(t, dir, "add", ".")
		gitT(t, dir, "commit", "-q", "-m", "init")
		gitT(t, dir, "checkout", "-q", "-b", branch)
		os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b\n"), 0o644)
		return dir
	}
	mine, other, prefix := newRepo("svc", "feature/DEMO-1-x"), newRepo("svc", "feature/DEMO-2-y"), newRepo("lib", "feature/DEMO-10-z")
	f.s.Store.InsertSession(ctx, store.Session{ID: "t1", CardKey: "DEMO-1", AccountID: "acct", WorkspaceID: "w", Cwd: f.ws, Status: "waiting"})
	writeTranscript(t, f.cfgDir, "t1",
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"cd `+other+` && git diff"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"`+filepath.Join(prefix, "b.txt")+`"}}]}}`)
	sub := filepath.Join(f.cfgDir, "projects", "-tmp-ws", "t1", "subagents")
	os.MkdirAll(sub, 0o755)
	os.WriteFile(filepath.Join(sub, "agent-1.jsonl"), []byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"`+filepath.Join(mine, "b.txt")+`"}}]}}`+"\n"), 0o600)

	code, body := f.json(t, "GET", "/api/cards/DEMO-1/review", nil)
	repos, _ := body["repos"].([]any)
	if code != 200 || len(repos) != 1 {
		t.Fatalf("review %d %v", code, body)
	}
	if r := repos[0].(map[string]any); r["rel"] != "svc" || r["path"] != mine || r["branch"] != "feature/DEMO-1-x" || r["base"] != "master" {
		t.Fatalf("repo %v", r)
	}

	var calls [][]string
	oldRun := openRunner
	openRunner = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		return nil, nil
	}
	t.Cleanup(func() { openRunner = oldRun })
	if c, _ := f.json(t, "POST", "/api/cards/DEMO-1/open", map[string]any{"app": "terminal", "repo": "svc"}); c != 200 ||
		len(calls) != 1 || calls[0][len(calls[0])-1] != mine {
		t.Fatalf("open ticket repo %d %v", c, calls)
	}
}

func TestBranchHasKey(t *testing.T) {
	for _, tc := range []struct {
		branch string
		want   bool
	}{
		{"feature/BO-6007-pa26", true},
		{"BO-6007", true},
		{"feature/BO-60071-x", false},
		{"feature/XBO-6007-x", false},
		{"master", false},
	} {
		if got := branchHasKey(tc.branch, "BO-6007"); got != tc.want {
			t.Errorf("%s = %v", tc.branch, got)
		}
	}
}
