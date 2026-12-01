package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"claude-deck/internal/jira"
)

type fakeJira struct {
	mu       sync.Mutex
	writes   map[string]string // "METHOD path" → body
	failWith string            // body for a 400 on writes
}

func (fj *fakeJira) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			fj.mu.Lock()
			fj.writes[r.Method+" "+r.URL.Path] = string(b)
			fj.mu.Unlock()
			if fj.failWith != "" {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(fj.failWith))
				return
			}
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /rest/api/3/myself":
			w.Write([]byte(`{"accountId":"acc-me","displayName":"Me"}`))
		case "POST /rest/api/3/issue":
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":"1","key":"DEMO-42","self":"x"}`))
		case "POST /rest/api/3/issue/DEMO-1/transitions":
			w.WriteHeader(http.StatusNoContent)
		case "GET /rest/api/3/issue/DEMO-42", "GET /rest/api/3/issue/DEMO-1":
			key := r.URL.Path[len("/rest/api/3/issue/"):]
			w.Write([]byte(`{"key":"` + key + `","fields":{"summary":"New thing","status":{"name":"Doing","statusCategory":{"key":"indeterminate"}},"issuetype":{"name":"Task"},"project":{"key":"DEMO"}}}`))
		case "GET /rest/api/3/issue/DEMO-1/transitions":
			w.Write([]byte(`{"transitions":[{"id":"31","name":"Done","to":{"name":"Done","statusCategory":{"key":"done"}}}]}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func jiraFixture(t *testing.T) (*fixture, *fakeJira) {
	f := newFixture(t, false)
	fj := &fakeJira{writes: map[string]string{}}
	srv := httptest.NewServer(fj.handler(t))
	t.Cleanup(srv.Close)
	f.s.Jira = func(context.Context) (*jira.Client, error) { return jira.New(srv.URL, "me@x.com", "tok"), nil }
	return f, fj
}

func TestCreateIssue(t *testing.T) {
	f, fj := jiraFixture(t)
	events, cancel := f.s.Bus.Subscribe()
	defer cancel()
	code, out := f.json(t, "POST", "/api/jira/issues", map[string]string{
		"project": "DEMO", "issueTypeId": "10001", "summary": "  New thing ", "description": "a\nb\n\nc",
	})
	if code != http.StatusCreated || out["key"] != "DEMO-42" {
		t.Fatalf("create %d %v", code, out)
	}
	var got any
	json.Unmarshal([]byte(fj.writes["POST /rest/api/3/issue"]), &got)
	var want any
	json.Unmarshal([]byte(`{"fields":{
		"project":{"key":"DEMO"},"issuetype":{"id":"10001"},"summary":"New thing",
		"assignee":{"accountId":"acc-me"},
		"description":{"type":"doc","version":1,"content":[
			{"type":"paragraph","content":[{"type":"text","text":"a"},{"type":"hardBreak"},{"type":"text","text":"b"}]},
			{"type":"paragraph","content":[{"type":"text","text":"c"}]}]}}}`), &want)
	if !jsonEqual(got, want) {
		t.Fatalf("create body = %s", fj.writes["POST /rest/api/3/issue"])
	}
	card, err := f.s.Store.GetCard(context.Background(), "DEMO-42")
	if err != nil || card == nil || card.Summary != "New thing" {
		t.Fatalf("mirror not stored: %v", err)
	}
	if ev := <-events; ev.Type != "card" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestCreateIssueOmitsEmptyDescription(t *testing.T) {
	f, fj := jiraFixture(t)
	if code, out := f.json(t, "POST", "/api/jira/issues", map[string]string{"project": "DEMO", "issueTypeId": "1", "summary": "x", "description": " \n "}); code != 201 {
		t.Fatalf("create %d %v", code, out)
	}
	var got map[string]map[string]any
	json.Unmarshal([]byte(fj.writes["POST /rest/api/3/issue"]), &got)
	if _, ok := got["fields"]["description"]; ok {
		t.Fatalf("description sent: %v", got)
	}
}

func TestCreateIssueValidation(t *testing.T) {
	f, fj := jiraFixture(t)
	for _, body := range []map[string]string{
		{"project": "demo", "issueTypeId": "1", "summary": "x"},
		{"project": "DEMO", "issueTypeId": "1/../2", "summary": "x"},
		{"project": "DEMO", "issueTypeId": "1", "summary": "  "},
	} {
		if code, _ := f.json(t, "POST", "/api/jira/issues", body); code != 400 {
			t.Fatalf("%v → %d", body, code)
		}
	}
	if len(fj.writes) != 0 {
		t.Fatalf("writes = %v", fj.writes)
	}
}

func TestCreateIssueJiraFieldErrors(t *testing.T) {
	f, fj := jiraFixture(t)
	fj.failWith = `{"errorMessages":[],"errors":{"customfield_10010":"Team is required."}}`
	code, out := f.json(t, "POST", "/api/jira/issues", map[string]string{"project": "DEMO", "issueTypeId": "1", "summary": "x"})
	if code != 400 || out["error"] != "customfield_10010: Team is required." {
		t.Fatalf("got %d %v", code, out)
	}
	if fields, _ := out["errors"].(map[string]any); fields["customfield_10010"] != "Team is required." {
		t.Fatalf("errors = %v", out["errors"])
	}
}

func TestTransitions(t *testing.T) {
	f, fj := jiraFixture(t)
	code, out := f.json(t, "GET", "/api/cards/DEMO-1/transitions", nil)
	ts, _ := out["transitions"].([]any)
	if code != 200 || len(ts) != 1 {
		t.Fatalf("list %d %v", code, out)
	}
	to := ts[0].(map[string]any)["to"].(map[string]any)
	if to["name"] != "Done" || to["category"] != "done" {
		t.Fatalf("to = %v", to)
	}
	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/transitions", map[string]string{"id": "3 1"}); code != 400 {
		t.Fatalf("bad id → %d", code)
	}
	if code, _ := f.json(t, "POST", "/api/cards/demo-1/transitions", map[string]string{"id": "31"}); code != 400 {
		t.Fatalf("bad key → %d", code)
	}
	if code, out := f.json(t, "POST", "/api/cards/DEMO-1/transitions", map[string]string{"id": "31"}); code != 200 {
		t.Fatalf("transition %d %v", code, out)
	}
	if got := fj.writes["POST /rest/api/3/issue/DEMO-1/transitions"]; got != `{"transition":{"id":"31"}}` {
		t.Fatalf("transition body = %s", got)
	}
	card, _ := f.s.Store.GetCard(context.Background(), "DEMO-1")
	if card == nil || card.Status != "Doing" {
		t.Fatalf("mirror = %+v", card)
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
