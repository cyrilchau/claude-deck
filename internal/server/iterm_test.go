package server

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestOpenITerm(t *testing.T) {
	f := newFixture(t, true)
	bin, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	f.s.Tmux.Bin = bin
	var calls [][]string
	var script string
	old := itermRunner
	itermRunner = func(_ context.Context, stdin, name string, args ...string) ([]byte, error) {
		script = stdin
		calls = append(calls, append([]string{name}, args...))
		return nil, nil
	}
	t.Cleanup(func() { itermRunner = old })

	if code, _ := f.json(t, "POST", "/api/cards/bad%20key/open-iterm", nil); code != 400 {
		t.Fatalf("invalid key: %d", code)
	}
	if code, _ := f.json(t, "POST", "/api/cards/DEMO-1/open-iterm", nil); code != 404 {
		t.Fatalf("missing session: %d", code)
	}
	if len(calls) != 0 {
		t.Fatalf("osascript ran without a session: %v", calls)
	}

	if err := f.s.Tmux.Start(context.Background(), "deck-DEMO-1", t.TempDir(), "sleep 30"); err != nil {
		t.Fatal(err)
	}
	code, body := f.json(t, "POST", "/api/cards/DEMO-1/open-iterm", nil)
	if code != 200 {
		t.Fatalf("open: %d %v", code, body)
	}
	want := []string{"osascript", "-", bin + " -L " + f.s.Tmux.Socket, "deck-DEMO-1"}
	if len(calls) != 1 || strings.Join(calls[0], "|") != strings.Join(want, "|") {
		t.Fatalf("args %q, want %q", calls, want)
	}
	if strings.Contains(script, "deck-DEMO-1") || !strings.Contains(script, "item 2 of argv") {
		t.Fatalf("session must come from argv, script:\n%s", script)
	}
}
