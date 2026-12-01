package launchd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fakeDeck(t *testing.T) (*httptest.Server, int, *int) {
	t.Helper()
	shut := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/health":
			w.Write([]byte(`{"ok":true,"version":"t"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/shutdown" && r.Header.Get("X-Deck") != "":
			shut++
			w.WriteHeader(http.StatusAccepted)
			go srv.Config.Close()
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, srv.Listener.Addr().(*net.TCPAddr).Port, &shut
}

func testManager(port int, out *bytes.Buffer, runs *[]string) *Manager {
	return &Manager{
		Home: "/nonexistent", Port: port,
		Executable: func() (string, error) { return "", errors.New("must not start") },
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			call := name + " " + strings.Join(args, " ")
			*runs = append(*runs, call)
			if strings.HasPrefix(call, "launchctl print") {
				return nil, errors.New("not loaded")
			}
			return nil, nil
		},
		Out: out,
	}
}

func TestOpenWhenRunningDoesNotStart(t *testing.T) {
	_, port, _ := fakeDeck(t)
	var out bytes.Buffer
	var runs []string
	m := testManager(port, &out, &runs)
	if err := m.Open(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("open http://localhost:%d", port)
	if !strings.Contains(out.String(), "already running") || len(runs) != 1 || runs[0] != want {
		t.Fatalf("out %q runs %v", out.String(), runs)
	}
}

func TestStop(t *testing.T) {
	_, port, shut := fakeDeck(t)
	startWait = 2 * time.Second
	var out bytes.Buffer
	var runs []string
	m := testManager(port, &out, &runs)
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *shut != 1 || !strings.Contains(out.String(), "stopped") || strings.Contains(out.String(), "KeepAlive") {
		t.Fatalf("shut %d out %q", *shut, out.String())
	}
	out.Reset()
	if err := m.Stop(context.Background()); err != nil || strings.TrimSpace(out.String()) != "not running" {
		t.Fatalf("second stop: %v %q", err, out.String())
	}
}

func TestDetachedPath(t *testing.T) {
	got := detachedPath("/Users/u", "/usr/bin:/bin:/opt/homebrew/bin")
	want := "/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin:/Users/u/.local/bin:/usr/sbin:/sbin"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
