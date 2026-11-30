package term

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"claude-deck/internal/tmux"
)

func newTmux(t *testing.T) tmux.Tmux {
	t.Helper()
	if testing.Short() {
		t.Skip("needs tmux")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	t.Setenv("SHELL", "/bin/sh") // tmux's default-shell; keeps user rc files out of the test
	b := make([]byte, 6)
	rand.Read(b)
	tm := tmux.Tmux{Socket: "deck-test-" + hex.EncodeToString(b)}
	t.Cleanup(func() {
		tm.Command(context.Background(), "kill-server").Run()
		dir := os.Getenv("TMUX_TMPDIR")
		if dir == "" {
			dir = "/tmp"
		}
		os.Remove(filepath.Join(dir, fmt.Sprintf("tmux-%d", os.Getuid()), tm.Socket))
	})
	return tm
}

// serve returns the ws base URL and a channel receiving one value each time a handler call returns.
func serve(t *testing.T, tm tmux.Tmux) (string, <-chan struct{}) {
	returned := make(chan struct{}, 8)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/term/{key}", func(w http.ResponseWriter, r *http.Request) {
		Handler{Tmux: tm}.ServeHTTP(w, r)
		returned <- struct{}{}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http"), returned
}

// readUntil reads binary frames until the accumulated output contains want.
func readUntil(t *testing.T, ctx context.Context, c *websocket.Conn, want string) {
	t.Helper()
	var got strings.Builder
	for !strings.Contains(got.String(), want) {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("waiting for %q: %v (got %q)", want, err, got.String())
		}
		got.Write(data)
	}
}

func poll(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestBridge(t *testing.T) {
	tm := newTmux(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	script := filepath.Join(t.TempDir(), "run.sh")
	os.WriteFile(script, []byte("#!/bin/sh\nsh -c 'echo hello; cat'\n"), 0o700)
	name := tmux.SessionName("TEST-1")
	if err := tm.Start(ctx, name, t.TempDir(), script); err != nil {
		t.Fatal(err)
	}
	base, returned := serve(t, tm)

	c, _, err := websocket.Dial(ctx, base+"/ws/term/TEST-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, ctx, c, "hello")
	if err := c.Write(ctx, websocket.MessageBinary, []byte("hi-from-ws\n")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, ctx, c, "hi-from-ws")

	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	poll(t, "window resize", func() bool {
		out, _ := tm.Command(ctx, "display-message", "-p", "-t", "="+name+":", "#{window_width}x#{window_height}").Output()
		return strings.TrimSpace(string(out)) == "100x30" // deck sessions run with status off
	})

	c.Close(websocket.StatusNormalClosure, "")
	select {
	case <-returned:
	case <-ctx.Done():
		t.Fatal("handler did not return after close")
	}
	poll(t, "attach client exit", func() bool {
		out, _ := tm.Command(ctx, "list-clients", "-t", "="+name).Output()
		return strings.TrimSpace(string(out)) == ""
	})
	st, err := tm.State(ctx, name)
	if err != nil || st != tmux.Alive {
		t.Fatalf("session state after close = %s, %v", st, err)
	}
}

func TestMissingSessionAndOrigin(t *testing.T) {
	tm := newTmux(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	base, _ := serve(t, tm)

	c, _, err := websocket.Dial(ctx, base+"/ws/term/TEST-2", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.Read(ctx)
	if websocket.CloseStatus(err) != StatusNoSession {
		t.Fatalf("read err = %v, want close %d", err, StatusNoSession)
	}

	h := http.Header{"Origin": []string{"http://evil.example"}}
	if _, _, err := websocket.Dial(ctx, base+"/ws/term/TEST-2", &websocket.DialOptions{HTTPHeader: h}); err == nil {
		t.Fatal("foreign origin accepted")
	}
	h.Set("Origin", "http://localhost:5173")
	t.Setenv("CLAUDE_DECK_DEV", "")
	if _, _, err := websocket.Dial(ctx, base+"/ws/term/TEST-2", &websocket.DialOptions{HTTPHeader: h}); err == nil {
		t.Fatal("vite origin accepted outside dev mode")
	}
	t.Setenv("CLAUDE_DECK_DEV", "1")
	c, _, err = websocket.Dial(ctx, base+"/ws/term/TEST-2", &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatalf("vite origin refused in dev mode: %v", err)
	}
	c.CloseNow()

	resp, err := http.Get(strings.Replace(base, "ws", "http", 1) + "/ws/term/bad-key")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad key status = %d", resp.StatusCode)
	}
}

func TestSessionEndClosesSocket(t *testing.T) {
	tm := newTmux(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	script := filepath.Join(t.TempDir(), "run.sh")
	os.WriteFile(script, []byte("#!/bin/sh\necho ready; exec cat\n"), 0o700)
	name := tmux.SessionName("TEST-3")
	if err := tm.Start(ctx, name, t.TempDir(), script); err != nil {
		t.Fatal(err)
	}
	base, returned := serve(t, tm)
	c, _, err := websocket.Dial(ctx, base+"/ws/term/TEST-3", nil)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, ctx, c, "ready")
	if err := tm.Kill(ctx, name); err != nil {
		t.Fatal(err)
	}
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
				t.Fatalf("close = %v", err)
			}
			break
		}
	}
	select {
	case <-returned:
	case <-ctx.Done():
		t.Fatal("handler did not return after the session ended")
	}
}

func TestFocusedViewerSizesWindow(t *testing.T) {
	tm := newTmux(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	name := tmux.SessionName("TEST-3")
	if err := tm.Start(ctx, name, t.TempDir(), "cat"); err != nil {
		t.Fatal(err)
	}
	base, _ := serve(t, tm)
	size := func() string {
		out, _ := tm.Command(ctx, "display-message", "-p", "-t", "="+name+":", "#{window_width}x#{window_height}").Output()
		return strings.TrimSpace(string(out))
	}
	send := func(c *websocket.Conn, msg string) {
		if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}
	a, _, err := websocket.Dial(ctx, base+"/ws/term/TEST-3", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.CloseNow()
	b, _, err := websocket.Dial(ctx, base+"/ws/term/TEST-3", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.CloseNow()

	send(a, `{"type":"resize","cols":100,"rows":30}`)
	poll(t, "a sizes window", func() bool { return size() == "100x30" })
	send(b, `{"type":"resize","cols":80,"rows":20}`)
	poll(t, "b sizes window", func() bool { return size() == "80x20" })
	send(a, `{"type":"focus"}`)
	poll(t, "focus returns window to a", func() bool { return size() == "100x30" })
}
