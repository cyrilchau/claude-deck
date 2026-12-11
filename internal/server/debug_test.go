package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"claude-deck/internal/config"
	"claude-deck/internal/debug"
)

const debugSecret = "mongodb://u:s3cret@h/hrm"

func debugFixture(t *testing.T) (*fixture, string) {
	t.Helper()
	f := newFixture(t, true)
	envFile := filepath.Join(t.TempDir(), "debug.env")
	f.s.Config.Debug = config.Debug{EnvFile: envFile, Skill: "/ghn-debug", Services: []config.DebugService{
		{ID: "hrm", Cluster: "online", Workspace: "w"},
		{ID: "aligno", Cluster: "aligno", Workspace: "w"},
	}}
	// The fixture's fake claude records argv; this one also records its environment.
	bin, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal(err)
	}
	fake := "#!/bin/sh\nenv > \"$CLAUDE_CONFIG_DIR/env\"\nprintf '%s\\n' \"$@\" > \"$CLAUDE_CONFIG_DIR/args\"\nexec cat\n"
	if err := os.WriteFile(bin, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	return f, envFile
}

func rawGet(t *testing.T, f *fixture, path string) string {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	req.Host = "localhost:7777"
	rec := httptest.NewRecorder()
	f.s.Handler().ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Result().Body)
	return string(b)
}

func TestDebugLifecycle(t *testing.T) {
	f, envFile := debugFixture(t)
	create := map[string]any{"service": "hrm", "env": "test", "description": "save fails\nwith 500", "ticket": "BO-12"}

	if code, out := f.json(t, "POST", "/api/debugs", create); code != 409 || !strings.Contains(out["error"].(string), "missing") {
		t.Fatalf("no env file = %d %v", code, out)
	}
	os.WriteFile(envFile, []byte("ONLINE_TEST_HRM_MONGO_URI="+debugSecret+"\n"), 0o644)
	os.Chmod(envFile, 0o644)
	if code, _ := f.json(t, "POST", "/api/debugs", create); code != 409 {
		t.Fatalf("0644 env file = %d", code)
	}
	os.WriteFile(envFile, []byte("ONLINE_TEST_HRM_MONGO_URI="+debugSecret+"\nONLINE_PROD_HRM_MONGO_URI=prod-value\nALIGNO_TEST_PG_URI=pg-value\n"), 0o600)
	os.Chmod(envFile, 0o600)
	for _, bad := range []map[string]any{
		{"service": "nope", "env": "test", "description": "x"},
		{"service": "hrm", "env": "stg", "description": "x"},
		{"service": "hrm", "env": "test", "description": " "},
		{"service": "hrm", "env": "test", "description": "x", "ticket": "CHAT-1"},
	} {
		if code, _ := f.json(t, "POST", "/api/debugs", bad); code != 400 {
			t.Fatalf("%v = %d", bad, code)
		}
	}
	if code, out := f.json(t, "POST", "/api/debugs", map[string]any{"service": "aligno", "env": "prod", "description": "x"}); code != 409 ||
		!strings.Contains(out["error"].(string), "ALIGNO_PROD_") {
		t.Fatalf("empty profile = %d %v", code, out)
	}

	cfg := rawGet(t, f, "/api/config")
	if strings.Contains(cfg, "s3cret") || !strings.Contains(cfg, `"online/test":["HRM_MONGO_URI"]`) {
		t.Fatalf("config view: %s", cfg)
	}

	code, out := f.json(t, "POST", "/api/debugs", create)
	if code != 200 {
		t.Fatalf("create %d %v", code, out)
	}
	card, sess := out["card"].(map[string]any), out["session"].(map[string]any)
	if card["key"] != "DEBUG-1" || card["summary"] != "hrm test: BO-12 save fails" || card["debugService"] != "hrm" || card["debugEnv"] != "test" {
		t.Fatalf("card = %v", card)
	}
	if sess["kind"] != "debug" || sess["debugEnv"] != "test" || sess["tmuxName"] != "deck-DEBUG-1" {
		t.Fatalf("session = %v", sess)
	}
	id := sess["id"].(string)
	args := readArgs(t, f, "--session-id")
	joined := strings.Join(args, "\n")
	dir := debug.Dir(f.s.Config.DataDir)
	if !strings.Contains(joined, "--add-dir\n"+dir+"\n--settings\n") || !strings.Contains(joined, "/ghn-debug Debug session. Service: hrm (cluster online), env: test.") ||
		!strings.Contains(joined, "Ticket: BO-12\nsave fails\nwith 500") || !strings.Contains(joined, "HRM_MONGO_URI") || strings.Contains(joined, "s3cret") {
		t.Fatalf("args = %q", args)
	}
	var env string
	for i := 0; i < 100 && env == ""; i++ {
		b, _ := os.ReadFile(filepath.Join(f.cfgDir, "env"))
		env = string(b)
		time.Sleep(20 * time.Millisecond)
	}
	for _, want := range []string{"HRM_MONGO_URI=" + debugSecret, "DEBUG_ENV=test", "DEBUG_SERVICE=hrm", "DEBUG_CLUSTER=online",
		"DEBUG_REPORT_FILE=" + debug.ReportFile(f.s.Config.DataDir, "DEBUG-1")} {
		if !strings.Contains(env, want) {
			t.Fatalf("env lacks %q:\n%s", want, env)
		}
	}
	if strings.Contains(env, "prod-value") || strings.Contains(env, "pg-value") || strings.Contains(env, "ONLINE_TEST_") {
		t.Fatalf("env has other profiles:\n%s", env)
	}
	script, _ := os.ReadFile(filepath.Join(f.s.Config.DataDir, "run", "DEBUG-1-"+id+".sh"))
	if strings.Contains(string(script), "s3cret") {
		t.Fatalf("script holds the secret:\n%s", script)
	}
	if _, err := os.Stat(filepath.Join(f.s.Config.DataDir, "run", "DEBUG-1-"+id+".env")); !os.IsNotExist(err) {
		t.Fatalf("secrets file left behind: %v", err)
	}
	var stored int
	f.s.Store.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM prompts WHERE prompt LIKE '%s3cret%' OR command LIKE '%s3cret%'`).Scan(&stored)
	if stored != 0 {
		t.Fatal("a prompt row holds the secret")
	}
	if code, detail := f.json(t, "GET", "/api/cards/DEBUG-1", nil); code != 200 || detail["issue"].(map[string]any)["type"] != "Debug" {
		t.Fatalf("card detail %d %v", code, detail)
	}
	if code, _ := f.json(t, "GET", "/api/cards/DEBUG-1/transitions", nil); code != 400 {
		t.Fatalf("transitions = %d", code)
	}

	// Report.
	if code, r := f.json(t, "GET", "/api/debugs/DEBUG-1/report", nil); code != 200 || r["exists"] != false {
		t.Fatalf("report before %d %v", code, r)
	}
	os.WriteFile(debug.ReportFile(f.s.Config.DataDir, "DEBUG-1"), []byte("## Nguyên nhân\nx"), 0o600)
	if code, r := f.json(t, "GET", "/api/debugs/DEBUG-1/report", nil); code != 200 || r["exists"] != true || r["markdown"] != "## Nguyên nhân\nx" {
		t.Fatalf("report after %d %v", code, r)
	}
	if code, _ := f.json(t, "GET", "/api/debugs/CHAT-1/report", nil); code != 400 {
		t.Fatalf("chat report = %d", code)
	}
}

func TestDebugPatternsAPI(t *testing.T) {
	f := newFixture(t, false)
	f.s.Config.Debug.Services = []config.DebugService{{ID: "hrm", Cluster: "online", Workspace: "w"}}
	doc := "---\ntitle: T\nservices: [hrm]\nsymptoms: [boom]\n---\nbody"
	if code, _ := f.json(t, "PUT", "/api/debug/patterns/online/Bad_Slug", map[string]any{"markdown": doc}); code != 400 {
		t.Fatalf("bad slug = %d", code)
	}
	if code, _ := f.json(t, "PUT", "/api/debug/patterns/..%2F..%2Fetc/x", map[string]any{"markdown": doc}); code != 400 && code != 404 {
		t.Fatalf("bad cluster = %d", code)
	}
	if code, _ := f.json(t, "PUT", "/api/debug/patterns/aligno/x", map[string]any{"markdown": doc}); code != 400 {
		t.Fatalf("unconfigured cluster = %d", code)
	}
	if code, out := f.json(t, "PUT", "/api/debug/patterns/online/boom", map[string]any{"markdown": doc}); code != 200 ||
		out["pattern"].(map[string]any)["title"] != "T" {
		t.Fatalf("put %d %v", code, out)
	}
	code, out := f.json(t, "GET", "/api/debug/patterns", nil)
	if ps := out["patterns"].([]any); code != 200 || len(ps) != 1 || ps[0].(map[string]any)["slug"] != "boom" {
		t.Fatalf("list %d %v", code, out)
	}
	if code, out := f.json(t, "GET", "/api/debug/patterns/online/boom", nil); code != 200 || out["markdown"] != doc {
		t.Fatalf("get %d %v", code, out)
	}
	idx, _ := os.ReadFile(filepath.Join(debug.PatternsDir(f.s.Config.DataDir), "INDEX.md"))
	if !strings.Contains(string(idx), "online/boom.md") {
		t.Fatalf("index:\n%s", idx)
	}
	if code, _ := f.json(t, "DELETE", "/api/debug/patterns/online/boom", nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := f.json(t, "GET", "/api/debug/patterns/online/boom", nil); code != 404 {
		t.Fatalf("get after delete = %d", code)
	}
	var v map[string]any
	json.Unmarshal([]byte(rawGet(t, f, "/api/config")), &v)
	if d := v["debug"].(map[string]any); d["error"] == nil {
		t.Fatalf("missing env file not reported: %v", d)
	}
}
