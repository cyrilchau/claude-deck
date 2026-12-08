package hooks

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"claude-deck/internal/store"
)

func TestNext(t *testing.T) {
	cases := []struct {
		name, cur string
		p         Payload
		status    string
		detail    string
		ok        bool
	}{
		{"start", "starting", Payload{Event: "SessionStart", Source: "startup"}, "running", "", true},
		{"resume waits at the prompt", "starting", Payload{Event: "SessionStart", Source: "resume"}, "waiting", "Your turn", true},
		{"clear waits at the prompt", "waiting", Payload{Event: "SessionStart", Source: "clear"}, "waiting", "Your turn", true},
		{"compact mid-turn keeps running", "running", Payload{Event: "SessionStart", Source: "compact"}, "", "", false},
		{"compact at the prompt keeps waiting", "waiting", Payload{Event: "SessionStart", Source: "compact"}, "", "", false},
		{"prompt clears detail", "waiting", Payload{Event: "UserPromptSubmit"}, "running", "", true},
		{"tool", "waiting", Payload{Event: "PostToolUse"}, "running", "", true},
		{"notification", "running", Payload{Event: "Notification", Message: "Claude needs your permission", NotificationType: "permission_prompt"}, "waiting", "Claude needs your permission", true},
		{"auth success ignored", "running", Payload{Event: "Notification", NotificationType: "auth_success"}, "", "", false},
		{"stop", "running", Payload{Event: "Stop"}, "waiting", "Your turn", true},
		{"end", "waiting", Payload{Event: "SessionEnd", Reason: "prompt_input_exit"}, "done", "", true},
		{"end by clear ignored", "running", Payload{Event: "SessionEnd", Reason: "clear"}, "", "", false},
		{"end by /resume ignored", "waiting", Payload{Event: "SessionEnd", Reason: "resume"}, "", "", false},
		{"unknown event", "running", Payload{Event: "PreToolUse"}, "", "", false},
		{"done stays done", "done", Payload{Event: "UserPromptSubmit"}, "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, d, ok := Next(c.cur, c.p)
			if s != c.status || d != c.detail || ok != c.ok {
				t.Fatalf("Next = (%q, %q, %v), want (%q, %q, %v)", s, d, ok, c.status, c.detail, c.ok)
			}
		})
	}
}

type note struct{ msg, title string }

type harness struct {
	st     *store.Store
	h      *Handler
	pubs   []any
	notify chan note
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "deck.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	if err := st.UpsertCardMirror(ctx, store.CardMirror{Key: "DEMO-1", Summary: "Fix it"}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []store.Session{
		{ID: "old", CardKey: "DEMO-1", Status: "done", StartedAt: "2026-01-01T00:00:00Z"},
		{ID: "s1", CardKey: "DEMO-1", Status: "starting", StartedAt: "2026-01-02T00:00:00Z"},
	} {
		if err := st.InsertSession(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	x := &harness{st: st, notify: make(chan note, 4)}
	x.h = &Handler{
		Store:   st,
		Publish: func(_ string, d any) { x.pubs = append(x.pubs, d) },
		Notify:  func(m, ti string) { x.notify <- note{m, ti} },
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return x
}

func (x *harness) post(t *testing.T, card, body string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/hook", strings.NewReader(body))
	req.Header.Set("X-Deck", card)
	rec := httptest.NewRecorder()
	x.h.ServeHTTP(rec, req)
	return rec.Code
}

func (x *harness) status(t *testing.T, id string) *store.Session {
	t.Helper()
	s, err := x.st.GetSession(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestHandler(t *testing.T) {
	ctx := context.Background()
	t.Run("unknown session without card is ignored", func(t *testing.T) {
		x := newHarness(t)
		for _, card := range []string{"none", "bad key", ""} {
			if code := x.post(t, card, `{"session_id":"nope","hook_event_name":"Stop"}`); code != http.StatusNoContent {
				t.Fatalf("code = %d", code)
			}
		}
		if n, _ := x.st.CountHookEvents(ctx); n != 0 || len(x.pubs) != 0 {
			t.Fatalf("events = %d, pubs = %d", n, len(x.pubs))
		}
		if s := x.status(t, "s1"); s.Status != "starting" {
			t.Fatalf("status = %q", s.Status)
		}
	})
	t.Run("resume start by card header aliases the latest open session", func(t *testing.T) {
		x := newHarness(t)
		if code := x.post(t, "DEMO-1", `{"session_id":"forked","hook_event_name":"SessionStart","source":"resume"}`); code != http.StatusNoContent {
			t.Fatalf("code = %d", code)
		}
		if s := x.status(t, "s1"); s.Status != "waiting" || s.Detail != "Your turn" {
			t.Fatalf("s1 = %q %q", s.Status, s.Detail)
		}
		select {
		case n := <-x.notify:
			t.Fatalf("resume notified %+v", n)
		case <-time.After(50 * time.Millisecond):
		}
		if s := x.status(t, "old"); s.Status != "done" {
			t.Fatalf("old = %q", s.Status)
		}
		if n, _ := x.st.CountHookEvents(ctx); n != 1 || len(x.pubs) != 1 {
			t.Fatalf("events = %d, pubs = %d", n, len(x.pubs))
		}
		// Later events under the new id reach s1 even without the card header.
		x.post(t, "none", `{"session_id":"forked","hook_event_name":"Stop"}`)
		if s := x.status(t, "s1"); s.Status != "waiting" || s.Detail != "Your turn" {
			t.Fatalf("s1 after aliased Stop = %q %q", s.Status, s.Detail)
		}
		x.post(t, "DEMO-1", `{"session_id":"forked","hook_event_name":"SessionEnd","reason":"other"}`)
		if s := x.status(t, "s1"); s.Status != "done" {
			t.Fatalf("s1 after aliased SessionEnd = %q", s.Status)
		}
	})
	t.Run("clear start by card header aliases too", func(t *testing.T) {
		x := newHarness(t)
		x.post(t, "DEMO-1", `{"session_id":"cleared","hook_event_name":"SessionStart","source":"clear"}`)
		x.post(t, "none", `{"session_id":"cleared","hook_event_name":"UserPromptSubmit"}`)
		if s := x.status(t, "s1"); s.Status != "running" {
			t.Fatalf("s1 = %q", s.Status)
		}
	})
	t.Run("foreign session events with card header are ignored", func(t *testing.T) {
		x := newHarness(t)
		x.post(t, "none", `{"session_id":"s1","hook_event_name":"UserPromptSubmit"}`)
		pubs := len(x.pubs)
		for _, body := range []string{
			`{"session_id":"sub","hook_event_name":"Stop"}`,
			`{"session_id":"sub","hook_event_name":"Notification","message":"Allow?","notification_type":"permission_prompt"}`,
			`{"session_id":"sub","hook_event_name":"SessionEnd","reason":"other"}`,
			`{"session_id":"sub","hook_event_name":"SessionStart","source":"startup"}`,
			`{"session_id":"sub","hook_event_name":"Stop"}`,
		} {
			if code := x.post(t, "DEMO-1", body); code != http.StatusNoContent {
				t.Fatalf("code = %d", code)
			}
		}
		if s := x.status(t, "s1"); s.Status != "running" || s.EndedAt != "" {
			t.Fatalf("s1 = %q ended %q", s.Status, s.EndedAt)
		}
		if n, _ := x.st.CountHookEvents(ctx); n != 1 || len(x.pubs) != pubs {
			t.Fatalf("events = %d, pubs = %d", n, len(x.pubs))
		}
		select {
		case n := <-x.notify:
			t.Fatalf("unexpected notify %+v", n)
		case <-time.After(50 * time.Millisecond):
		}
	})
	t.Run("waiting notifies once, repeats only publish", func(t *testing.T) {
		x := newHarness(t)
		x.post(t, "none", `{"session_id":"s1","hook_event_name":"UserPromptSubmit"}`)
		x.post(t, "none", `{"session_id":"s1","hook_event_name":"PostToolUse"}`)
		if len(x.pubs) != 1 {
			t.Fatalf("pubs after running = %d", len(x.pubs))
		}
		x.post(t, "none", `{"session_id":"s1","hook_event_name":"Notification","message":"Allow Bash?","notification_type":"permission_prompt"}`)
		select {
		case n := <-x.notify:
			if n.msg != "Allow Bash?" || n.title != "DEMO-1 · Fix it" {
				t.Fatalf("notify = %+v", n)
			}
		case <-time.After(time.Second):
			t.Fatal("no notification")
		}
		if s := x.status(t, "s1"); s.Status != "waiting" || s.Detail != "Allow Bash?" {
			t.Fatalf("s1 = %q %q", s.Status, s.Detail)
		}
		x.post(t, "none", `{"session_id":"s1","hook_event_name":"Stop"}`)
		select {
		case n := <-x.notify:
			t.Fatalf("unexpected notify %+v", n)
		case <-time.After(50 * time.Millisecond):
		}
		if s := x.status(t, "s1"); s.Detail != "Your turn" || len(x.pubs) != 3 {
			t.Fatalf("detail = %q, pubs = %d", s.Detail, len(x.pubs))
		}
		x.post(t, "none", `{"session_id":"s1","hook_event_name":"SessionEnd","reason":"other"}`)
		if s := x.status(t, "s1"); s.Status != "done" || s.EndedAt == "" {
			t.Fatalf("end = %q ended %q", s.Status, s.EndedAt)
		}
	})
	t.Run("bad json", func(t *testing.T) {
		x := newHarness(t)
		if code := x.post(t, "DEMO-1", `{`); code != http.StatusBadRequest {
			t.Fatalf("code = %d", code)
		}
	})
}

func TestHookEventsCapped(t *testing.T) {
	x := newHarness(t)
	ctx := context.Background()
	for i := 0; i < 505; i++ {
		if err := x.st.InsertHookEvent(ctx, "s1", "PostToolUse", "{}"); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := x.st.CountHookEvents(ctx); n != 500 {
		t.Fatalf("rows = %d", n)
	}
}

func TestHandlerTracksPlan(t *testing.T) {
	ctx := context.Background()
	x := newHarness(t)
	x.post(t, "none", `{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Read"}`)
	pubs := len(x.pubs)

	// Another tool's PreToolUse is ignored.
	x.post(t, "none", `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}`)
	if s := x.status(t, "s1"); s.HasPlan || s.PlanPending || len(x.pubs) != pubs {
		t.Fatalf("Bash PreToolUse touched the plan: %+v, pubs %d", s, len(x.pubs))
	}

	x.post(t, "none", `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"ExitPlanMode","tool_input":{"plan":"# Plan\n- step"}}`)
	s := x.status(t, "s1")
	if !s.HasPlan || !s.PlanPending || s.Status != "running" || len(x.pubs) != pubs+1 {
		t.Fatalf("after ExitPlanMode: %+v, pubs %d", s, len(x.pubs))
	}
	if plan, at, err := x.st.SessionPlan(ctx, "s1"); err != nil || plan != "# Plan\n- step" || at == "" {
		t.Fatalf("plan = %q %q %v", plan, at, err)
	}
	// The approval dialog's notification keeps the plan pending.
	x.post(t, "none", `{"session_id":"s1","hook_event_name":"Notification","message":"Claude Code needs your approval for the plan"}`)
	if s := x.status(t, "s1"); !s.PlanPending || s.Status != "waiting" {
		t.Fatalf("after notification: %+v", s)
	}

	for _, ev := range []string{
		`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"ExitPlanMode"}`,
		`{"session_id":"s1","hook_event_name":"UserPromptSubmit"}`,
		`{"session_id":"s1","hook_event_name":"Stop"}`,
	} {
		x.post(t, "none", `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"ExitPlanMode","tool_input":{"plan":"v2"}}`)
		x.post(t, "none", ev)
		if s := x.status(t, "s1"); s.PlanPending || !s.HasPlan {
			t.Fatalf("%s left the plan pending: %+v", ev, s)
		}
	}
}

func TestHandlerTracksMode(t *testing.T) {
	x := newHarness(t)
	x.post(t, "none", `{"session_id":"s1","hook_event_name":"UserPromptSubmit","permission_mode":"plan"}`)
	if s := x.status(t, "s1"); s.PermissionMode != "plan" {
		t.Fatalf("mode = %q", s.PermissionMode)
	}
	pubs := len(x.pubs)

	// Same status, new mode: stored and published.
	x.post(t, "none", `{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Read","permission_mode":"auto"}`)
	if s := x.status(t, "s1"); s.PermissionMode != "auto" || len(x.pubs) != pubs+1 {
		t.Fatalf("after auto: %q, pubs %d", s.PermissionMode, len(x.pubs))
	}

	// No mode (Notification) or the same mode leaves it alone.
	x.post(t, "none", `{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Read","permission_mode":"auto"}`)
	x.post(t, "none", `{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Read"}`)
	if s := x.status(t, "s1"); s.PermissionMode != "auto" || len(x.pubs) != pubs+1 {
		t.Fatalf("unchanged mode republished or cleared: %q, pubs %d", s.PermissionMode, len(x.pubs))
	}
}
