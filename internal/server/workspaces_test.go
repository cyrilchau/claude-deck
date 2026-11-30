package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"claude-deck/internal/store"
)

// repoDir makes a workspace dir holding symlinks to n fake git repos.
func repoDir(t *testing.T, parent, name string, n int) string {
	t.Helper()
	ws := filepath.Join(parent, name)
	os.MkdirAll(ws, 0o755)
	for i := 0; i < n; i++ {
		real := filepath.Join(t.TempDir(), "repo")
		os.MkdirAll(filepath.Join(real, ".git"), 0o755)
		os.Symlink(real, filepath.Join(ws, "r"+string(rune('a'+i))))
	}
	return ws
}

func savedWorkspaces(t *testing.T, f *fixture) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.s.Config.DataDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Workspaces []map[string]any `json:"workspaces"`
	}
	json.Unmarshal(b, &doc)
	return doc.Workspaces
}

func newWorkspaceFixture(t *testing.T) *fixture {
	f := newFixture(t, false)
	os.MkdirAll(f.s.Config.DataDir, 0o700)
	return f
}

func TestAddWorkspace(t *testing.T) {
	f := newWorkspaceFixture(t)
	parent := t.TempDir()
	ws := repoDir(t, parent, "Foo_Bar-workspace", 2)

	code, out := f.json(t, "POST", "/api/workspaces", map[string]any{"path": ws})
	if code != http.StatusCreated {
		t.Fatalf("add %d %v", code, out)
	}
	got := out["workspace"].(map[string]any)
	if got["id"] != "foo-bar" || got["branchTemplate"] != defaultBranchTemplate || len(got["repos"].([]any)) != 2 || out["warning"] != nil {
		t.Fatalf("added %v", out)
	}
	if saved := savedWorkspaces(t, f); len(saved) != 2 || saved[1]["id"] != "foo-bar" {
		t.Fatalf("saved %v", saved)
	}
	if _, ok := f.s.workspace("foo-bar"); !ok {
		t.Fatal("not live")
	}

	link := filepath.Join(parent, "alias")
	os.Symlink(ws, link)
	empty := repoDir(t, parent, "empty", 0)
	tests := []struct {
		name string
		body map[string]any
		want int
		msg  string
	}{
		{"duplicate path", map[string]any{"path": ws + "/"}, 409, "already configured"},
		{"duplicate via symlink", map[string]any{"path": link}, 409, "already configured"},
		{"taken id", map[string]any{"path": empty, "id": "w"}, 409, "taken"},
		{"bad id", map[string]any{"path": empty, "id": "Bad_ID"}, 400, "id may only"},
		{"bad template", map[string]any{"path": empty, "branchTemplate": "feature/<slug>"}, 400, "<KEY>"},
		{"missing dir", map[string]any{"path": filepath.Join(parent, "nope")}, 400, "not an existing directory"},
		{"relative", map[string]any{"path": "rel/dir"}, 400, "absolute"},
	}
	for _, tc := range tests {
		code, out := f.json(t, "POST", "/api/workspaces", tc.body)
		if code != tc.want || !strings.Contains(out["error"].(string), tc.msg) {
			t.Errorf("%s: %d %v", tc.name, code, out)
		}
	}

	code, out = f.json(t, "POST", "/api/workspaces", map[string]any{"path": empty, "branchTemplate": "x/<KEY>"})
	if code != 201 || out["warning"] != "No git repos found" || out["workspace"].(map[string]any)["id"] != "empty" {
		t.Fatalf("empty %d %v", code, out)
	}
	twin := repoDir(t, t.TempDir(), "empty", 1)
	code, out = f.json(t, "POST", "/api/workspaces", map[string]any{"path": twin})
	if code != 201 || out["workspace"].(map[string]any)["id"] != "empty-2" {
		t.Fatalf("unique id %d %v", code, out)
	}
}

func TestPreviewWorkspace(t *testing.T) {
	f := newWorkspaceFixture(t)
	ws := repoDir(t, t.TempDir(), "hrm-workspace", 1)
	code, out := f.json(t, "POST", "/api/workspaces/preview", map[string]any{"path": ws})
	if code != 200 || out["exists"] != true || out["isDir"] != true || out["suggestedId"] != "hrm" || len(out["repos"].([]any)) != 1 {
		t.Fatalf("preview %d %v", code, out)
	}
	repo := out["repos"].([]any)[0].(map[string]any)
	if repo["rel"] != "ra" || repo["defaultBranch"] == "" {
		t.Fatalf("repo %v", repo)
	}
	code, out = f.json(t, "POST", "/api/workspaces/preview", map[string]any{"path": ws + "-missing"})
	if code != 200 || out["exists"] != false || len(out["repos"].([]any)) != 0 {
		t.Fatalf("missing %d %v", code, out)
	}
	if code, _ = f.json(t, "POST", "/api/workspaces/preview", map[string]any{"path": "x"}); code != 400 {
		t.Fatalf("relative %d", code)
	}
}

func TestWorkspaceSuggestions(t *testing.T) {
	f := newWorkspaceFixture(t)
	sibling := repoDir(t, filepath.Dir(f.ws), "sib-workspace", 2)
	repoDir(t, filepath.Dir(f.ws), "no-repos", 0)
	repoDir(t, filepath.Dir(f.ws), ".hidden", 1)
	root := t.TempDir()
	old := suggestRoot
	suggestRoot = root
	t.Cleanup(func() { suggestRoot = old })
	child := repoDir(t, root, "child", 1)

	code, out := f.json(t, "GET", "/api/workspaces/suggestions", nil)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	got := map[string]float64{}
	for _, s := range out["suggestions"].([]any) {
		m := s.(map[string]any)
		got[m["path"].(string)] = m["repoCount"].(float64)
	}
	if len(got) != 2 || got[sibling] != 2 || got[child] != 1 {
		t.Fatalf("suggestions %v", got)
	}
}

func TestPatchAndDeleteWorkspace(t *testing.T) {
	f := newWorkspaceFixture(t)
	code, out := f.json(t, "PATCH", "/api/workspaces/w", map[string]any{"branchTemplate": "bugfix/<KEY>"})
	if code != 200 || out["workspace"].(map[string]any)["branchTemplate"] != "bugfix/<KEY>" {
		t.Fatalf("patch %d %v", code, out)
	}
	if saved := savedWorkspaces(t, f); saved[0]["branchTemplate"] != "bugfix/<KEY>" {
		t.Fatalf("saved %v", saved)
	}
	if code, _ = f.json(t, "PATCH", "/api/workspaces/w", map[string]any{"branchTemplate": "nokey"}); code != 400 {
		t.Fatalf("bad template %d", code)
	}
	if code, _ = f.json(t, "PATCH", "/api/workspaces/zz", map[string]any{"branchTemplate": "<KEY>"}); code != 404 {
		t.Fatalf("unknown %d", code)
	}

	ctx := context.Background()
	if err := f.s.Store.SaveCardSettings(ctx, "BO-1", store.CardSettings{WorkspaceID: "w", AccountID: "acct"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Store.InsertSession(ctx, store.Session{ID: "s1", CardKey: "BO-1", AccountID: "acct", WorkspaceID: "w", Status: "running"}); err != nil {
		t.Fatal(err)
	}
	code, out = f.json(t, "DELETE", "/api/workspaces/w", nil)
	if code != 409 || !strings.Contains(out["error"].(string), "1 live session") {
		t.Fatalf("delete with live session %d %v", code, out)
	}
	if err := f.s.Store.SetSessionStatus(ctx, "s1", "done", ""); err != nil {
		t.Fatal(err)
	}
	if code, out = f.json(t, "DELETE", "/api/workspaces/w", nil); code != 204 {
		t.Fatalf("delete %d %v", code, out)
	}
	if saved := savedWorkspaces(t, f); len(saved) != 0 {
		t.Fatalf("saved %v", saved)
	}

	code, out = f.json(t, "GET", "/api/cards/BO-1/preview", nil)
	if code != 400 || !strings.Contains(out["error"].(string), "workspace removed") {
		t.Fatalf("preview after removal %d %v", code, out)
	}
	code, out = f.json(t, "POST", "/api/cards/BO-1/execute", nil)
	if code != 400 || !strings.Contains(out["error"].(string), "workspace removed") {
		t.Fatalf("execute after removal %d %v", code, out)
	}
}
