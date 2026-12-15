package jira

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestTextToADF(t *testing.T) {
	got, _ := json.Marshal(TextToADF("line one\r\nline two\n\n\n  \nsecond para\n"))
	want := `{"content":[{"content":[{"text":"line one","type":"text"},{"type":"hardBreak"},{"text":"line two","type":"text"}],"type":"paragraph"},` +
		`{"content":[{"text":"second para","type":"text"}],"type":"paragraph"}],"type":"doc","version":1}`
	if string(got) != want {
		t.Fatalf("adf =\n%s\nwant\n%s", got, want)
	}
}

func TestWritesFallBackToGateway(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_edge/tenant_info" {
			w.Write([]byte(`{"cloudId":"cloud-w"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer site.Close()
	var gotBody string
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/ex/jira/cloud-w/rest/api/3/issue/DEMO-7/transitions" {
			t.Errorf("gateway got %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer gw.Close()
	old := gatewayRoot
	gatewayRoot = gw.URL
	t.Cleanup(func() { gatewayRoot = old; apiBases.Delete(site.URL) })

	if err := New(site.URL, "me@x.com", "tok").Transition(context.Background(), "DEMO-7", "31"); err != nil {
		t.Fatal(err)
	}
	if gotBody != `{"transition":{"id":"31"}}` {
		t.Fatalf("body = %s", gotBody)
	}
}

func TestValidationError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"errorMessages":["Nope"],"errors":{"customfield_10010":"Team is required."}}`))
	}))
	defer srv.Close()
	_, err := New(srv.URL, "e", "t").CreateIssue(context.Background(), NewIssue{Project: "DEMO", IssueTypeID: "1", Summary: "x"})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(ve.Messages, []string{"Nope"}) || ve.Fields["customfield_10010"] != "Team is required." {
		t.Fatalf("ve = %+v", ve)
	}
	if err.Error() != "jira: Nope; customfield_10010: Team is required." {
		t.Fatalf("msg = %s", err.Error())
	}
}

func TestReadsProjectsTypesTransitions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/project/search":
			if r.URL.RawQuery != "action=create&maxResults=50&orderBy=lastIssueUpdatedTime" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"values":[{"key":"DEMO","name":"Demo"},{"key":"bad key","name":"x"}]}`))
		case "/rest/api/3/issue/createmeta/DEMO/issuetypes":
			w.Write([]byte(`{"issueTypes":[{"id":"10001","name":"Task","subtask":false},{"id":"10002","name":"Sub-task","subtask":true}]}`))
		case "/rest/api/3/issue/DEMO-1/transitions":
			w.Write([]byte(`{"transitions":[{"id":"21","name":"Start","to":{"name":"In Progress","statusCategory":{"key":"indeterminate"}}}]}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "e", "t")
	ctx := context.Background()
	ps, err := c.Projects(ctx)
	if err != nil || len(ps) != 1 || ps[0].Key != "DEMO" {
		t.Fatalf("projects = %+v, %v", ps, err)
	}
	ts, err := c.IssueTypes(ctx, "DEMO")
	if err != nil || len(ts) != 1 || ts[0].Name != "Task" {
		t.Fatalf("types = %+v, %v", ts, err)
	}
	tr, err := c.Transitions(ctx, "DEMO-1")
	if err != nil || len(tr) != 1 || tr[0].To.Name != "In Progress" || tr[0].To.Category != "indeterminate" {
		t.Fatalf("transitions = %+v, %v", tr, err)
	}
}

func TestCreateSubtaskSendsParent(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Write([]byte(`{"key":"DEMO-9"}`))
	}))
	defer srv.Close()
	key, err := New(srv.URL, "e", "t").CreateIssue(context.Background(), NewIssue{Project: "DEMO", IssueTypeID: "10013", Summary: "[BE] x", ParentKey: "DEMO-1"})
	if err != nil || key != "DEMO-9" {
		t.Fatalf("create = %q, %v", key, err)
	}
	want := `{"fields":{"issuetype":{"id":"10013"},"parent":{"key":"DEMO-1"},"project":{"key":"DEMO"},"summary":"[BE] x"}}`
	if body != want {
		t.Fatalf("body = %s", body)
	}
}

func TestSubtaskTypeID(t *testing.T) {
	meta := `{"issueTypes":[{"id":"10001","name":"Task","subtask":false},{"id":"10013","name":"Sub-task","subtask":true}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(meta)) }))
	defer srv.Close()
	c := New(srv.URL, "e", "t")
	if id, err := c.SubtaskTypeID(context.Background(), "DEMO"); err != nil || id != "10013" {
		t.Fatalf("id = %q, %v", id, err)
	}
	meta = `{"issueTypes":[{"id":"10001","name":"Task","subtask":false}]}`
	if _, err := c.SubtaskTypeID(context.Background(), "DEMO"); err == nil {
		t.Fatal("no error for a project without a sub-task type")
	}
}
