package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"claude-deck/internal/jira"
	"claude-deck/internal/store"
)

func TestColumnOf(t *testing.T) {
	tests := []struct{ status, category, want string }{
		{"Todo", "new", colTodo},
		{"To Do", "new", colTodo},
		{"Developing", "indeterminate", colDeveloping},
		{"Ready for Test", "indeterminate", colTesting},
		{"testing", "indeterminate", colTesting},
		{"Reviewing", "indeterminate", colDone},
		{"Done", "done", colDone},
		{"LIVE", "done", colDone},
		{"Cancelled", "done", ""},
		{"Backlog", "new", colTodo},
		{"Blocked", "indeterminate", colDeveloping},
		{"Closed", "done", colDone},
	}
	for _, tc := range tests {
		if got := columnOf(tc.status, tc.category); got != tc.want {
			t.Errorf("columnOf(%q, %q) = %q, want %q", tc.status, tc.category, got, tc.want)
		}
	}
}

// workflowJira serves one issue whose transitions are given; POSTed transition ids are recorded.
type workflowJira struct {
	mu          sync.Mutex
	transitions string
	posted      []string
}

func (wj *workflowJira) serve(t *testing.T, f *fixture) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /rest/api/3/issue/DEMO-1/transitions":
			w.Write([]byte(`{"transitions":[` + wj.transitions + `]}`))
		case "POST /rest/api/3/issue/DEMO-1/transitions":
			b, _ := io.ReadAll(r.Body)
			wj.mu.Lock()
			wj.posted = append(wj.posted, string(b))
			wj.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case "GET /rest/api/3/issue/DEMO-1":
			w.Write([]byte(`{"key":"DEMO-1","fields":{"summary":"S","status":{"name":"Developing","statusCategory":{"key":"indeterminate"}},"issuetype":{"name":"Task"},"project":{"key":"DEMO"}}}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	f.s.Jira = func(context.Context) (*jira.Client, error) { return jira.New(srv.URL, "me@x.com", "tok"), nil }
}

func (wj *workflowJira) posts() []string {
	wj.mu.Lock()
	defer wj.mu.Unlock()
	return append([]string(nil), wj.posted...)
}

const boWorkflow = `{"id":"11","name":"Todo","to":{"name":"Todo","statusCategory":{"key":"new"}}},` +
	`{"id":"21","name":"Developing","to":{"name":"Developing","statusCategory":{"key":"indeterminate"}}},` +
	`{"id":"101","name":"Ready for Test","to":{"name":"Ready for Test","statusCategory":{"key":"indeterminate"}}}`

func TestMoveCardStatus(t *testing.T) {
	f := newFixture(t, false)
	wj := &workflowJira{transitions: boWorkflow}
	wj.serve(t, f)
	for _, body := range []map[string]string{{"status": "Done"}, {"status": "Live"}, {"status": ""}} {
		if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/status", body); code != http.StatusBadRequest {
			t.Fatalf("%v → %d", body, code)
		}
	}
	code, out := f.json(t, "POST", "/api/cards/DEMO-1/status", map[string]string{"status": "ready for test"})
	if code != 200 || out["status"] != "Ready for Test" {
		t.Fatalf("move %d %v", code, out)
	}
	if got := wj.posts(); len(got) != 1 || got[0] != `{"transition":{"id":"101"}}` {
		t.Fatalf("posted = %q", got)
	}
	if card, _ := f.s.Store.GetCard(context.Background(), "DEMO-1"); card.Status != "Developing" {
		t.Fatalf("mirror not refreshed: %+v", card)
	}

	wj.transitions = `{"id":"91","name":"Done","to":{"name":"Done","statusCategory":{"key":"done"}}}`
	code, out = f.json(t, "POST", "/api/cards/DEMO-1/status", map[string]string{"status": "Developing"})
	if code != http.StatusConflict || out["error"] != "DEMO-1 has no transition to Developing" {
		t.Fatalf("missing transition %d %v", code, out)
	}
}

func TestExecuteMovesTodoToDeveloping(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w"})
	setStatus := func(status, category string) {
		if err := f.s.Store.UpsertCardMirror(ctx, store.CardMirror{Key: "DEMO-1", Summary: "S", Status: status, StatusCategory: category}); err != nil {
			t.Fatal(err)
		}
	}
	stop := func(id string) {
		if code, _ := f.json(t, "POST", "/api/sessions/"+id+"/stop", nil); code != 200 {
			t.Fatalf("stop = %d", code)
		}
	}

	setStatus("Todo", "new")
	wj := &workflowJira{transitions: boWorkflow}
	wj.serve(t, f)
	code, sess := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 || sess["jiraError"] != nil {
		t.Fatalf("execute %d %v", code, sess)
	}
	if got := wj.posts(); len(got) != 1 || got[0] != `{"transition":{"id":"21"}}` {
		t.Fatalf("posted = %q", got)
	}
	stop(sess["id"].(string))

	// Already past Todo: no Jira call at all (the fake would flag one).
	setStatus("Developing", "indeterminate")
	wj = &workflowJira{}
	wj.serve(t, f)
	code, sess = f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 || sess["jiraError"] != nil || len(wj.posts()) != 0 {
		t.Fatalf("execute from developing %d %v %q", code, sess, wj.posts())
	}
	stop(sess["id"].(string))

	// Jira refuses: the session still starts and the error comes back for the UI.
	setStatus("Todo", "new")
	wj = &workflowJira{transitions: `{"id":"91","name":"Done","to":{"name":"Done","statusCategory":{"key":"done"}}}`}
	wj.serve(t, f)
	code, sess = f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 || sess["status"] != "starting" || sess["jiraError"] != "DEMO-1 has no transition to Developing" {
		t.Fatalf("execute with jira error %d %v", code, sess)
	}
	stop(sess["id"].(string))
}
