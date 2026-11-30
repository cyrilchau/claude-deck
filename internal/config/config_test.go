package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveKeepsOtherFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	orig := `{"port": 7799, "cardsDir": "~/cards", "custom": {"x": 1}, "workspaces": [{"id": "a", "path": "/a", "branchTemplate": "<KEY>"}]}`
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = cfg.UpdateWorkspaces(func(wss []Workspace) ([]Workspace, error) {
		return append(wss, Workspace{ID: "b", Path: "/b", BranchTemplate: "x/<KEY>"}), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["cardsDir"] != "~/cards" || doc["port"] != float64(7799) || doc["custom"] == nil {
		t.Fatalf("other fields changed: %s", b)
	}
	if wss := doc["workspaces"].([]any); len(wss) != 2 {
		t.Fatalf("workspaces = %v", wss)
	}
	if !strings.HasPrefix(string(b), "{\n  \"port\": 7799,\n  \"cardsDir\"") || !strings.Contains(string(b), `"x/<KEY>"`) {
		t.Fatalf("want key order, 2-space indent and unescaped <KEY>:\n%s", b)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
	again, err := Load(dir)
	if err != nil || len(again.WorkspaceList()) != 2 || again.Port != 7799 {
		t.Fatalf("reload: %v %+v", err, again.WorkspaceList())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".config-*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

func TestUpdateWorkspacesErrorKeepsState(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	before := len(cfg.WorkspaceList())
	boom := errors.New("boom")
	err = cfg.UpdateWorkspaces(func(wss []Workspace) ([]Workspace, error) { return nil, boom })
	if !errors.Is(err, boom) || len(cfg.WorkspaceList()) != before {
		t.Fatalf("err %v, %d workspaces", err, len(cfg.WorkspaceList()))
	}
}
