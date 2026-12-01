package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"claude-deck/internal/jira"
)

func TestBoardRollsUpSubtasksAndSprints(t *testing.T) {
	f := newFixture(t, false)
	issue := func(key, typ string, level int, sprints, extra string) string {
		return fmt.Sprintf(`{"key":%q,"fields":{"summary":"S %s","status":{"name":"Doing","statusCategory":{"key":"indeterminate"}},`+
			`"issuetype":{"name":%q,"subtask":%t,"hierarchyLevel":%d},"customfield_10099":%s%s}}`, key, key, typ, level < 0, level, sprints, extra)
	}
	parentOf := func(k string) string { return `,"parent":{"key":"` + k + `","fields":{"summary":"P"}}` }
	main := []string{
		issue("DEMO-1", "Task", 0, `[{"id":75,"name":"S75","state":"closed"},{"id":76,"name":"S76","state":"active"}]`, ""),
		issue("DEMO-2", "Epic", 1, `null`, ""),
		issue("DEMO-3", "Story", 0, `[{"id":78,"name":"S78","state":"future"},{"id":77,"name":"S77","state":"future"}]`, ""),
		issue("DEMO-4", "Sub-task", -1, `null`, parentOf("DEMO-1")),
		issue("DEMO-5", "Sub-task", -1, `null`, parentOf("DEMO-20")),
	}
	var keyInJQL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/field":
			w.Write([]byte(`[{"id":"summary","schema":{}},{"id":"customfield_10099","schema":{"custom":"com.pyxis.greenhopper.jira:gh-sprint"}}]`))
		case "/rest/api/3/search/jql":
			if fl := r.URL.Query().Get("fields"); !strings.Contains(fl, "parent") || !strings.Contains(fl, "customfield_10099") {
				t.Errorf("fields = %q", fl)
			}
			jql := r.URL.Query().Get("jql")
			if strings.HasPrefix(jql, "key in") {
				keyInJQL = jql
				w.Write([]byte(`{"isLast":true,"issues":[` +
					strings.Replace(issue("DEMO-20", "Story", 0, `[{"id":70,"name":"S70","state":"closed"}]`, ""), `"Doing"`, `"Live"`, 1) + `]}`))
				return
			}
			w.Write([]byte(`{"isLast":true,"issues":[` + strings.Join(main, ",") + `]}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	f.s.Jira = func(context.Context) (*jira.Client, error) { return jira.New(srv.URL, "me@x.com", "tok"), nil }

	code, body := f.json(t, "GET", "/api/board", nil)
	if code != 200 {
		t.Fatalf("board = %d %v", code, body)
	}
	if keyInJQL != "key in (DEMO-20)" {
		t.Fatalf("parent fetch jql = %q", keyInJQL)
	}
	b, _ := json.Marshal(body)
	var got struct {
		Columns []struct {
			Name   string
			Issues []struct {
				Key      string
				Mine     bool
				Subtasks []struct{ Key string }
				Sprint   *jira.Sprint
			}
		}
		Sprints []jira.Sprint
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	type row struct {
		mine   bool
		subs   string
		sprint string
	}
	rows := map[string]row{}
	for _, c := range got.Columns {
		for _, is := range c.Issues {
			var ks []string
			for _, s := range is.Subtasks {
				ks = append(ks, s.Key)
			}
			sp := ""
			if is.Sprint != nil {
				sp = is.Sprint.Name
			}
			rows[is.Key] = row{is.Mine, strings.Join(ks, ","), sp}
		}
	}
	want := map[string]row{
		"DEMO-1":  {true, "DEMO-4", "S76"},
		"DEMO-3":  {true, "", "S77"},
		"DEMO-20": {false, "DEMO-5", ""},
	}
	if len(rows) != len(want) {
		t.Fatalf("cards = %v", rows)
	}
	for k, w := range want {
		if rows[k] != w {
			t.Errorf("%s = %+v, want %+v", k, rows[k], w)
		}
	}
	if len(got.Sprints) != 2 || got.Sprints[0].Name != "S76" || got.Sprints[1].Name != "S77" {
		t.Errorf("sprints = %+v", got.Sprints)
	}
	card, err := f.s.Store.GetCard(context.Background(), "DEMO-20")
	if err != nil || len(card.Subtasks) != 1 || card.Subtasks[0].Key != "DEMO-5" {
		t.Fatalf("stored subtasks = %+v, %v", card, err)
	}
}
