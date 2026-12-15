package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"claude-deck/internal/jira"
)

// subtaskFixture fakes Jira (issue DEMO-1 with one sub-task) and a claude that prints out.json.
func subtaskFixture(t *testing.T) (*fixture, *[]string, string) {
	f := newFixture(t, false)
	var mu sync.Mutex
	creates := []string{}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /rest/api/3/issue/DEMO-1":
			w.Write([]byte(`{"key":"DEMO-1","fields":{"summary":"Xuất báo cáo","project":{"key":"DEMO"},` +
				`"description":{"type":"doc","version":1,"content":[{"type":"paragraph","content":[{"type":"text","text":"Thêm nút export"}]}]},` +
				`"subtasks":[{"key":"DEMO-2","fields":{"summary":"[BE] API export","status":{"name":"To Do"}}}]}}`))
		case "GET /rest/api/3/issue/createmeta/DEMO/issuetypes":
			w.Write([]byte(`{"issueTypes":[{"id":"10001","name":"Task","subtask":false},{"id":"10013","name":"Sub-task","subtask":true}]}`))
		case "GET /rest/api/3/myself":
			w.Write([]byte(`{"accountId":"acc-me"}`))
		case "POST /rest/api/3/issue":
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			defer mu.Unlock()
			n++
			if strings.Contains(string(b), "FAIL") {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"errorMessages":["Nope"]}`))
				return
			}
			creates = append(creates, string(b))
			w.Write([]byte(`{"key":"DEMO-` + string(rune('2'+n)) + `"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	f.s.Jira = func(context.Context) (*jira.Client, error) { return jira.New(srv.URL, "me@x.com", "tok"), nil }
	dir := t.TempDir()
	fake := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + dir + "/args\"\necho \"$CLAUDE_CONFIG_DIR\" > \"" + dir + "/env\"\n" +
		"cat > \"" + dir + "/prompt\"\ncat \"" + dir + "/out.json\"\n"
	os.WriteFile(filepath.Join(dir, "claude"), []byte(fake), 0o755)
	f.s.Claude = filepath.Join(dir, "claude")
	return f, &creates, dir
}

func TestProposeSubtasks(t *testing.T) {
	f, _, dir := subtaskFixture(t)
	os.WriteFile(filepath.Join(dir, "out.json"), []byte(`{"type":"result","is_error":false,"structured_output":{"subtasks":[`+
		`{"summary":" [FE] Nút export ","description":"- Nút export ở danh sách\n"},{"summary":"[QE] Kiểm thử","description":"- Export đúng dữ liệu"}]}}`), 0o644)
	code, out := f.json(t, "POST", "/api/cards/DEMO-1/subtasks/propose", nil)
	if code != 200 {
		t.Fatalf("propose %d %v", code, out)
	}
	got, _ := json.Marshal(out)
	want := `{"existing":[{"key":"DEMO-2","status":"To Do","summary":"[BE] API export"}],` +
		`"proposals":[{"assignToMe":true,"description":"- Nút export ở danh sách","summary":"[FE] Nút export"},` +
		`{"assignToMe":false,"description":"- Export đúng dữ liệu","summary":"[QE] Kiểm thử"}]}`
	if string(got) != want {
		t.Fatalf("propose =\n%s\nwant\n%s", got, want)
	}
	prompt, _ := os.ReadFile(filepath.Join(dir, "prompt"))
	for _, s := range []string{"Xuất báo cáo", "Thêm nút export", "- [BE] API export"} {
		if !strings.Contains(string(prompt), s) {
			t.Errorf("prompt lacks %q:\n%s", s, prompt)
		}
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if !strings.Contains(string(args), "--json-schema\n") || !strings.Contains(string(args), "--model\nsonnet\n") {
		t.Errorf("args = %s", args)
	}
	env, _ := os.ReadFile(filepath.Join(dir, "env"))
	if strings.TrimSpace(string(env)) != f.cfgDir {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want the default account's dir", env)
	}
}

func TestProposeSubtasksRejectsBadOutput(t *testing.T) {
	f, _, dir := subtaskFixture(t)
	nine := strings.Repeat(`{"summary":"[BE] x"},`, 8) + `{"summary":"[BE] x"}`
	for _, body := range []string{
		``,
		`{"type":"result","is_error":true,"result":"declined"}`,
		`{"type":"result","structured_output":{"subtasks":[` + nine + `]}}`,
		`{"type":"result","structured_output":{"subtasks":[{"summary":"[BE] a\nb"}]}}`,
		`{"type":"result","structured_output":{"subtasks":[{"summary":"  "}]}}`,
		`{"type":"result","structured_output":{"subtasks":[{"summary":"[BE] x","description":"` + strings.Repeat("x", 4001) + `"}]}}`,
	} {
		os.WriteFile(filepath.Join(dir, "out.json"), []byte(body), 0o644)
		if code, out := f.json(t, "POST", "/api/cards/DEMO-1/subtasks/propose", nil); code != http.StatusBadGateway {
			t.Errorf("%q → %d %v", body, code, out)
		}
	}
}

func TestCreateSubtasks(t *testing.T) {
	f, creates, _ := subtaskFixture(t)
	code, out := f.json(t, "POST", "/api/cards/DEMO-1/subtasks", map[string]any{"subtasks": []map[string]any{
		{"summary": " [FE] Nút export ", "description": "- Nút export", "assignToMe": true},
		{"summary": "[QE] Xuất báo cáo", "assignToMe": false},
	}})
	if code != http.StatusCreated {
		t.Fatalf("create %d %v", code, out)
	}
	want := []string{
		`{"fields":{"assignee":{"accountId":"acc-me"},"description":{"content":[{"content":[{"text":"- Nút export","type":"text"}],"type":"paragraph"}],"type":"doc","version":1},` +
			`"issuetype":{"id":"10013"},"parent":{"key":"DEMO-1"},"project":{"key":"DEMO"},"summary":"[FE] Nút export"}}`,
		`{"fields":{"issuetype":{"id":"10013"},"parent":{"key":"DEMO-1"},"project":{"key":"DEMO"},"summary":"[QE] Xuất báo cáo"}}`,
	}
	if strings.Join(*creates, "\n") != strings.Join(want, "\n") {
		t.Fatalf("creates =\n%s", strings.Join(*creates, "\n"))
	}
	if got, _ := json.Marshal(out["created"]); string(got) != `[{"key":"DEMO-3","summary":"[FE] Nút export"},{"key":"DEMO-4","summary":"[QE] Xuất báo cáo"}]` {
		t.Fatalf("created = %s", got)
	}
}

func TestCreateSubtasksStopsAtJiraError(t *testing.T) {
	f, creates, _ := subtaskFixture(t)
	code, out := f.json(t, "POST", "/api/cards/DEMO-1/subtasks", map[string]any{"subtasks": []map[string]any{
		{"summary": "[BE] ok", "assignToMe": true},
		{"summary": "[BE] FAIL", "assignToMe": true},
		{"summary": "[QE] never sent"},
	}})
	if code != http.StatusBadGateway || out["error"] != "Nope" {
		t.Fatalf("got %d %v", code, out)
	}
	if got, _ := json.Marshal(out["created"]); string(got) != `[{"key":"DEMO-3","summary":"[BE] ok"}]` {
		t.Fatalf("created = %s", got)
	}
	if len(*creates) != 1 {
		t.Fatalf("creates = %v", *creates)
	}
}

func TestSubtasksValidation(t *testing.T) {
	f, creates, _ := subtaskFixture(t)
	for _, body := range []map[string]any{
		{"subtasks": []map[string]any{}},
		{"subtasks": []map[string]any{{"summary": " "}}},
		{"subtasks": []map[string]any{{"summary": "a\nb"}}},
		{"subtasks": []map[string]any{{"summary": "[BE] x", "description": strings.Repeat("x", 4001)}}},
	} {
		if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/subtasks", body); code != 400 {
			t.Errorf("%v → %d", body, code)
		}
	}
	for _, path := range []string{"/api/cards/CHAT-1/subtasks/propose", "/api/cards/CHAT-1/subtasks"} {
		if code, _ := f.json(t, "POST", path, map[string]any{"subtasks": []map[string]any{{"summary": "[BE] x"}}}); code != 400 {
			t.Errorf("%s → %d", path, code)
		}
	}
	if len(*creates) != 0 {
		t.Fatalf("creates = %v", *creates)
	}
}
