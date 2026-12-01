package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchPaging(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/rest/api/3/search/jql" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if u, p, ok := r.BasicAuth(); !ok || u != "me@x.com" || p != "secret-token" {
			t.Errorf("bad basic auth")
		}
		q := r.URL.Query()
		if q.Get("jql") != "assignee = currentUser()" || q.Get("fields") != searchFields {
			t.Errorf("query = %v", q)
		}
		resp := map[string]any{}
		switch q.Get("nextPageToken") {
		case "":
			resp["issues"] = []map[string]any{{"key": "DEMO-1"}, {"key": "DEMO-2"}}
			resp["nextPageToken"] = "p2"
			resp["isLast"] = false
		case "p2":
			resp["issues"] = []map[string]any{{"key": "DEMO-3"}}
			resp["isLast"] = true
		default:
			t.Errorf("unexpected token %q", q.Get("nextPageToken"))
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := New(srv.URL, "me@x.com", "secret-token")
	issues, err := c.Search(context.Background(), "assignee = currentUser()")
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, is := range issues {
		keys = append(keys, is.Key)
	}
	if got := strings.Join(keys, ","); got != "DEMO-1,DEMO-2,DEMO-3" || calls != 2 {
		t.Fatalf("keys = %s, calls = %d", got, calls)
	}
}

func TestUnauthorizedAndErrorsHideToken(t *testing.T) {
	status := http.StatusUnauthorized
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, `{"errorMessages":["nope"]}`)
	}))
	defer srv.Close()
	c := New(srv.URL, "me@x.com", "secret-token")

	if _, err := c.Myself(context.Background()); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Myself err = %v, want ErrUnauthorized", err)
	}
	if _, err := c.Search(context.Background(), "x"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Search err = %v, want ErrUnauthorized", err)
	}

	status = http.StatusInternalServerError
	_, err := c.Search(context.Background(), "x")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 500 {
		t.Fatalf("err = %v, want APIError 500", err)
	}
	if strings.Contains(err.Error(), "secret-token") || strings.Contains(err.Error(), "Basic ") {
		t.Fatalf("error leaks credentials: %v", err)
	}
}

func TestIssueRejectsBadKey(t *testing.T) {
	c := New("http://127.0.0.1:1", "a", "b")
	if _, err := c.Issue(context.Background(), "../myself"); err == nil {
		t.Fatal("want error for invalid key")
	}
}
