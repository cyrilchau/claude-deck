package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"claude-deck/internal/jira"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

func waitDead(t *testing.T, f *fixture, name string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if st, _ := f.s.Tmux.State(context.Background(), name); st == tmux.Dead {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s never died", name)
}

func TestChatLifecycle(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	var jiraHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jiraHits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	f.s.Jira = func(context.Context) (*jira.Client, error) { return jira.New(srv.URL, "me@x.com", "tok"), nil }

	if code, _ := f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "nope"}); code != 400 {
		t.Fatalf("unknown workspace = %d", code)
	}
	if code, _ := f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w", "accountId": "nope"}); code != 400 {
		t.Fatalf("unknown account = %d", code)
	}
	if code, _ := f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w", "permissionMode": "default"}); code != 400 {
		t.Fatalf("invalid permission mode = %d", code)
	}

	code, out := f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w", "message": "explain it's $(x)"})
	if code != 200 {
		t.Fatalf("create %d %v", code, out)
	}
	card := out["card"].(map[string]any)
	sess := out["session"].(map[string]any)
	if card["key"] != "CHAT-1" || card["project"] != "LOCAL" || card["summary"] != "w chat 1" || card["accountId"] != "acct" {
		t.Fatalf("card = %v", card)
	}
	if sess["tmuxName"] != "deck-CHAT-1" || sess["cwd"] != f.ws || sess["kind"] != "chat" {
		t.Fatalf("session = %v", sess)
	}
	id := sess["id"].(string)
	args := readArgs(t, f, "--session-id")
	if len(args) != 7 || args[1] != id || args[2] != "-n" || args[3] != "w chat 1" || args[4] != "--settings" ||
		!strings.Contains(args[5], "autoMemoryDirectory") || args[6] != "explain it's $(x)" {
		t.Fatalf("args = %q", args)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "savvy-flow") || strings.Contains(joined, "browse") {
		t.Fatalf("chat argv has ticket bits: %q", args)
	}

	// Card endpoint and preview come from the DB; transitions are refused.
	code, detail := f.json(t, "GET", "/api/cards/CHAT-1", nil)
	if is := detail["issue"].(map[string]any); code != 200 || is["status"] != "Chat" || is["type"] != "Chat" || is["url"] != "" {
		t.Fatalf("card detail %d %v", code, detail)
	}
	if code, p := f.json(t, "GET", "/api/cards/CHAT-1/preview", nil); code != 200 || p["prompt"] != "explain it's $(x)" {
		t.Fatalf("preview %d %v", code, p)
	}
	if code, _ := f.json(t, "GET", "/api/cards/CHAT-1/transitions", nil); code != 400 {
		t.Fatalf("transitions = %d", code)
	}
	if code, _ := f.json(t, "POST", "/api/cards/CHAT-1/transitions", map[string]string{"id": "31"}); code != 400 {
		t.Fatalf("transition = %d", code)
	}
	if code, _ := f.json(t, "GET", "/api/cards/CHAT-9", nil); code != 404 {
		t.Fatalf("missing chat = %d", code)
	}
	if n := jiraHits.Load(); n != 0 {
		t.Fatalf("jira hit %d times", n)
	}

	// A hook event for the chat's session id updates it like any other session.
	if code, _ := f.json(t, "POST", "/hook", map[string]string{"session_id": id, "hook_event_name": "Stop"}); code != http.StatusNoContent {
		t.Fatalf("hook = %d", code)
	}
	if got, _ := f.s.Store.GetSession(ctx, id); got.Status != "waiting" || got.Kind != "chat" {
		t.Fatalf("after hook = %+v", got)
	}

	// Second chat, no message: claude starts idle, named as given, in the picked mode.
	os.Remove(f.argsLog)
	code, out = f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w", "accountId": "acct", "name": " Ideas ", "permissionMode": "plan"})
	if code != 200 || out["card"].(map[string]any)["key"] != "CHAT-2" || out["card"].(map[string]any)["permissionMode"] != "plan" ||
		out["session"].(map[string]any)["permissionMode"] != "plan" {
		t.Fatalf("second create %d %v", code, out)
	}
	if args := readArgs(t, f, "--session-id"); len(args) != 8 || args[3] != "Ideas" || args[4] != "--permission-mode" || args[5] != "plan" || args[6] != "--settings" {
		t.Fatalf("idle args = %q", args)
	}

	code, list := f.json(t, "GET", "/api/sessions", nil)
	if rows := list["sessions"].([]any); code != 200 || len(rows) != 2 || rows[0].(map[string]any)["kind"] != "chat" {
		t.Fatalf("sessions %d %v", code, list)
	}

	// Rename, then the resume carries the new name.
	if code, _ := f.json(t, "PATCH", "/api/chats/CHAT-1", map[string]string{"name": "  "}); code != 400 {
		t.Fatalf("blank rename = %d", code)
	}
	if code, _ := f.json(t, "PATCH", "/api/chats/DEMO-1", map[string]string{"name": "x"}); code != 400 {
		t.Fatalf("rename ticket = %d", code)
	}
	code, ren := f.json(t, "PATCH", "/api/chats/CHAT-1", map[string]string{"name": "Renamed"})
	if code != 200 || ren["card"].(map[string]any)["summary"] != "Renamed" {
		t.Fatalf("rename %d %v", code, ren)
	}

	if code, _ := f.json(t, "POST", "/api/sessions/"+id+"/stop", nil); code != 200 {
		t.Fatalf("stop = %d", code)
	}
	os.Remove(f.argsLog)
	writeTranscript(t, f.cfgDir, id)
	if code, _ := f.json(t, "POST", "/api/sessions/"+id+"/resume", nil); code != 200 {
		t.Fatalf("resume = %d", code)
	}
	if args := readArgs(t, f, "--resume"); args[1] != id || len(args) != 6 || args[2] != "--settings" || strings.Join(args[4:], " ") != "-n Renamed" {
		t.Fatalf("resume args = %q", args)
	}

	// The pane exits but tmux keeps it: delete kills the dead session and drops every row.
	f.s.Tmux.Command(ctx, "send-keys", "-t", "=deck-CHAT-1:", "C-d").Run()
	waitDead(t, f, "deck-CHAT-1")
	f.s.Store.AddSessionAlias(ctx, "alias-1", id)
	if code, _ := f.json(t, "DELETE", "/api/chats/CHAT-1", nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-CHAT-1"); st != tmux.Missing {
		t.Fatalf("tmux after delete = %s", st)
	}
	if _, err := f.s.Store.GetCard(ctx, "CHAT-1"); err != store.ErrNotFound {
		t.Fatalf("card after delete: %v", err)
	}
	if _, err := f.s.Store.GetSession(ctx, id); err != store.ErrNotFound {
		t.Fatalf("session after delete: %v", err)
	}
	if _, err := f.s.Store.SessionByAlias(ctx, "alias-1"); err != store.ErrNotFound {
		t.Fatalf("alias after delete: %v", err)
	}
	if code, _ := f.json(t, "DELETE", "/api/chats/CHAT-1", nil); code != 404 {
		t.Fatalf("second delete = %d", code)
	}

	// A running chat is stopped, then deleted. Numbers are never reused, even after a delete.
	if st, _ := f.s.Tmux.State(ctx, "deck-CHAT-2"); st != tmux.Alive {
		t.Fatalf("CHAT-2 before delete = %s", st)
	}
	if code, _ := f.json(t, "DELETE", "/api/chats/CHAT-2", nil); code != http.StatusNoContent {
		t.Fatalf("delete CHAT-2 = %d", code)
	}
	if st, _ := f.s.Tmux.State(ctx, "deck-CHAT-2"); st != tmux.Missing {
		t.Fatalf("CHAT-2 tmux after delete = %s", st)
	}
	if code, out := f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w"}); code != 200 || out["card"].(map[string]any)["key"] != "CHAT-3" {
		t.Fatalf("third create %d %v", code, out)
	}
}

func TestBoardSkipsChatKeys(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	card, err := f.s.Store.CreateChatCard(ctx, func(int) string { return "mine" }, store.CardSettings{WorkspaceID: "w"})
	if err != nil {
		t.Fatal(err)
	}
	issue := func(key string) string {
		return `{"key":"` + key + `","fields":{"summary":"from jira","status":{"name":"Doing","statusCategory":{"key":"indeterminate"}},` +
			`"issuetype":{"name":"Task","subtask":false,"hierarchyLevel":0},"project":{"key":"X"}}}`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/field":
			w.Write([]byte(`[]`))
		case "/rest/api/3/search/jql":
			w.Write([]byte(`{"isLast":true,"issues":[` + issue("DEMO-1") + `,` + issue(card.Key) + `]}`))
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
	var issues []any
	for _, c := range body["columns"].([]any) {
		issues = append(issues, c.(map[string]any)["issues"].([]any)...)
	}
	if len(issues) != 1 || issues[0].(map[string]any)["key"] != "DEMO-1" {
		t.Fatalf("issues = %v", issues)
	}
	if got, _ := f.s.Store.GetCard(ctx, card.Key); got.Project != store.LocalProject || got.Summary != "mine" {
		t.Fatalf("local card overwritten: %+v", got)
	}
}
