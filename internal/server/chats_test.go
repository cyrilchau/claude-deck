package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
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
	if code, _ := f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w", "model": "gpt"}); code != 400 {
		t.Fatalf("invalid model = %d", code)
	}
	if code, _ := f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w", "effort": "ultra"}); code != 400 {
		t.Fatalf("invalid effort = %d", code)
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
	// No name given: no -n, so Claude Code titles the conversation itself.
	if len(args) != 5 || args[1] != id || args[2] != "--settings" ||
		!strings.Contains(args[3], "autoMemoryDirectory") || args[4] != "explain it's $(x)" {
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

	// Second chat, no message: claude starts idle, named as given, in the picked mode and model.
	os.Remove(f.argsLog)
	code, out = f.json(t, "POST", "/api/chats", map[string]any{"workspaceId": "w", "accountId": "acct", "name": " Ideas ", "permissionMode": "plan", "model": "sonnet", "effort": "high"})
	if code != 200 || out["card"].(map[string]any)["key"] != "CHAT-2" || out["card"].(map[string]any)["permissionMode"] != "plan" ||
		out["card"].(map[string]any)["model"] != "sonnet" || out["card"].(map[string]any)["effort"] != "high" ||
		out["session"].(map[string]any)["permissionMode"] != "plan" {
		t.Fatalf("second create %d %v", code, out)
	}
	if args := readArgs(t, f, "--session-id"); len(args) != 12 || args[3] != "Ideas" || args[4] != "--permission-mode" || args[5] != "plan" ||
		args[6] != "--model" || args[7] != "sonnet" || args[8] != "--effort" || args[9] != "high" || args[10] != "--settings" {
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

func TestChatTitleFromTranscript(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	hook := func(id, event string) {
		t.Helper()
		if code, _ := f.json(t, "POST", "/hook", map[string]string{"session_id": id, "hook_event_name": event}); code != http.StatusNoContent {
			t.Fatalf("hook %s = %d", event, code)
		}
	}
	summary := func(key string) string {
		t.Helper()
		card, err := f.s.Store.GetCard(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		return card.Summary
	}
	create := func(body map[string]any) string {
		t.Helper()
		os.Remove(f.argsLog)
		code, out := f.json(t, "POST", "/api/chats", body)
		if code != 200 {
			t.Fatalf("create %d %v", code, out)
		}
		readArgs(t, f, "--session-id")
		return out["session"].(map[string]any)["id"].(string)
	}
	title := func(text string) string {
		return `{"type":"ai-title","aiTitle":` + strconv.Quote(text) + `,"sessionId":"x"}`
	}
	user := `{"type":"user","message":{"role":"user","content":"say \"ai-title\" twice"}}`

	id := create(map[string]any{"workspaceId": "w", "message": "explain the cache"})
	hook(id, "Stop")
	if got := summary("CHAT-1"); got != "w chat 1" {
		t.Fatalf("before any transcript = %q", got)
	}
	writeTranscript(t, f.cfgDir, id, user, title("First"), `{"type":"ai-title","aiTitle":`, title("Explain the\n  cache layer"))
	hook(id, "PostToolUse")
	if got := summary("CHAT-1"); got != "w chat 1" {
		t.Fatalf("after a tool hook = %q", got)
	}
	hook(id, "Stop")
	if got := summary("CHAT-1"); got != "Explain the cache layer" {
		t.Fatalf("after Stop = %q", got)
	}
	if got, _ := f.s.Store.GetSession(ctx, id); got.Summary != "Explain the cache layer" || got.Status != "waiting" {
		t.Fatalf("session after Stop = %+v", got)
	}
	// Once titled the name stays, and resume passes it on.
	writeTranscript(t, f.cfgDir, id, title("Later"))
	hook(id, "Notification")
	if got := summary("CHAT-1"); got != "Explain the cache layer" {
		t.Fatalf("titled chat renamed to %q", got)
	}
	if code, _ := f.json(t, "POST", "/api/sessions/"+id+"/stop", nil); code != 200 {
		t.Fatalf("stop = %d", code)
	}
	os.Remove(f.argsLog)
	if code, _ := f.json(t, "POST", "/api/sessions/"+id+"/resume", nil); code != 200 {
		t.Fatalf("resume = %d", code)
	}
	if args := readArgs(t, f, "--resume"); strings.Join(args[len(args)-2:], " ") != "-n Explain the cache layer" {
		t.Fatalf("titled resume args = %q", args)
	}

	// Still untitled: resume leaves out -n so Claude can title it later.
	id2 := create(map[string]any{"workspaceId": "w"})
	if code, _ := f.json(t, "POST", "/api/sessions/"+id2+"/stop", nil); code != 200 {
		t.Fatalf("stop 2 = %d", code)
	}
	writeTranscript(t, f.cfgDir, id2, user)
	os.Remove(f.argsLog)
	if code, _ := f.json(t, "POST", "/api/sessions/"+id2+"/resume", nil); code != 200 {
		t.Fatalf("resume 2 = %d", code)
	}
	if args := readArgs(t, f, "--resume"); slices.Contains(args, "-n") {
		t.Fatalf("untitled resume args = %q", args)
	}

	// A name the user gave is never replaced.
	id3 := create(map[string]any{"workspaceId": "w", "name": "Mine"})
	writeTranscript(t, f.cfgDir, id3, title("Claude's idea"))
	hook(id3, "Stop")
	if got := summary("CHAT-3"); got != "Mine" {
		t.Fatalf("named chat = %q", got)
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
