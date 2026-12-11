package tmux

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// newTest returns a Tmux on a private socket, killed when the test ends.
func newTest(t *testing.T) Tmux {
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
	tm := Tmux{Socket: "deck-test-" + hex.EncodeToString(b)}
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

func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "run.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func waitState(t *testing.T, tm Tmux, name string, want State) {
	t.Helper()
	ctx := context.Background()
	var st State
	for i := 0; i < 50; i++ {
		var err error
		if st, err = tm.State(ctx, name); err != nil {
			t.Fatal(err)
		}
		if st == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s state = %s, want %s", name, st, want)
}

func TestSessionLifecycle(t *testing.T) {
	tm := newTest(t)
	ctx := context.Background()
	if names, err := tm.List(ctx); err != nil || len(names) != 0 {
		t.Fatalf("list before server = %v, %v", names, err)
	}
	waitState(t, tm, "deck-DEMO-1", Missing)

	if err := tm.Start(ctx, "deck-DEMO-12", t.TempDir(), script(t, "sleep 30")); err != nil {
		t.Fatal(err)
	}
	waitState(t, tm, "deck-DEMO-12", Alive)
	waitState(t, tm, "deck-DEMO-1", Missing) // no prefix match

	if err := tm.Start(ctx, "deck-DEMO-2", t.TempDir(), script(t, "exit 0")); err != nil {
		t.Fatal(err)
	}
	waitState(t, tm, "deck-DEMO-2", Dead)

	tm.Command(ctx, "new-session", "-d", "-s", "other", "sleep 30").Run()
	names, err := tm.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names, []string{"deck-DEMO-12", "deck-DEMO-2"}) {
		t.Fatalf("list = %v", names)
	}

	if err := tm.Kill(ctx, "deck-DEMO-1"); err != nil {
		t.Fatalf("kill missing: %v", err)
	}
	waitState(t, tm, "deck-DEMO-12", Alive)
	if err := tm.Kill(ctx, "deck-DEMO-2"); err != nil {
		t.Fatal(err)
	}
	waitState(t, tm, "deck-DEMO-2", Missing)
}

func TestWriteScript(t *testing.T) {
	data := t.TempDir()
	cwd := filepath.Join(t.TempDir(), "dir with 'quote'")
	os.MkdirAll(cwd, 0o755)
	nasty := "it's $(echo no) `id` \"x\"\nĐồng bộ"
	argv := []string{"sh", "-c", `printf '%s|%s|%s' "$CLAUDE_DECK_CARD" "$CLAUDE_CONFIG_DIR" "$1"`, "_", nasty}
	env := map[string]string{"CLAUDE_DECK_CARD": "DEMO-1", "CLAUDE_CONFIG_DIR": "/x/y z"}
	p, err := WriteScript(data, "DEMO-1", "uuid-1", env, cwd, argv)
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(data, "run", "DEMO-1-uuid-1.sh") {
		t.Fatalf("path = %s", p)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("mode = %v", st.Mode())
	}
	body, _ := os.ReadFile(p)
	lines := strings.Split(string(body), "\n")
	want := []string{"#!/bin/zsh -il", "export CLAUDE_CONFIG_DIR='/x/y z'", "export CLAUDE_DECK_CARD='DEMO-1'"}
	if !reflect.DeepEqual(lines[:3], want) {
		t.Fatalf("head = %q", lines[:3])
	}
	if _, err := WriteScript(data, "../x", "u", nil, cwd, argv); err == nil {
		t.Fatal("accepted a path in the key")
	}
	if _, err := WriteScript(data, "DEMO-1", "u", map[string]string{"A B": "x"}, cwd, argv); err == nil {
		t.Fatal("accepted a bad env name")
	}
	if testing.Short() {
		return
	}
	out, err := exec.Command("/bin/zsh", "-f", p).Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "DEMO-1|/x/y z|"+nasty {
		t.Fatalf("script output = %q", out)
	}
}

func TestProbe(t *testing.T) {
	tm := newTest(t)
	ctx := context.Background()
	if err := tm.Probe(ctx, "/no/such/dir"); err != nil {
		t.Fatalf("probe without a server = %v", err)
	}
	if tm.ServerPID(ctx) != 0 {
		t.Fatal("server pid before start")
	}
	if err := tm.Start(ctx, "deck-DEMO-1", t.TempDir(), script(t, "sleep 30")); err != nil {
		t.Fatal(err)
	}
	if tm.ServerPID(ctx) == 0 {
		t.Fatal("no server pid after start")
	}
	dir := filepath.Join(t.TempDir(), "it's #1")
	os.Mkdir(dir, 0o700)
	if err := tm.Probe(ctx, dir); err != nil {
		t.Fatalf("probe readable dir = %v", err)
	}
	err := tm.Probe(ctx, filepath.Join(dir, "missing"))
	if err == nil || errors.Is(err, ErrNoAccess) || !strings.Contains(err.Error(), "No such file") {
		t.Fatalf("probe missing dir = %v", err)
	}
}

func TestEnsureServer(t *testing.T) {
	tm := newTest(t)
	ctx := context.Background()
	if err := tm.EnsureServer(ctx); err != nil {
		t.Fatalf("no host app = %v", err)
	}
	tm.HostApp = filepath.Join(t.TempDir(), "Missing Host.app")
	if err := tm.EnsureServer(ctx); err == nil || !strings.Contains(err.Error(), "make install-tmux-host") {
		t.Fatalf("missing host app = %v", err)
	}
	if err := tm.Start(ctx, "deck-DEMO-1", t.TempDir(), script(t, "sleep 30")); err != nil {
		t.Fatal(err)
	}
	if err := tm.EnsureServer(ctx); err != nil {
		t.Fatalf("running server = %v", err)
	}
}

// attachOutput attaches cmd in a PTY as the bridge does and returns what it prints within wait.
func attachOutput(t *testing.T, cmd *exec.Cmd, wait time.Duration) string {
	t.Helper()
	env := []string{"TERM=xterm-256color"}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TERM=") && !strings.HasPrefix(kv, "TMUX=") && !strings.HasPrefix(kv, "TMUX_PANE=") {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 80, Rows: 10})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		io.Copy(&out, f)
		close(done)
	}()
	time.Sleep(wait)
	cmd.Process.Kill()
	cmd.Wait()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("attach output never closed")
	}
	return out.String()
}

func TestAttachPassesHyperlinks(t *testing.T) {
	tm := newTest(t)
	ctx := context.Background()
	body := `printf '\033]8;;https://example.com/x\033\\link\033]8;;\033\\\n'; sleep 30`
	if err := tm.Start(ctx, "deck-DEMO-1", t.TempDir(), script(t, body)); err != nil {
		t.Fatal(err)
	}
	waitState(t, tm, "deck-DEMO-1", Alive)
	time.Sleep(200 * time.Millisecond)
	if out := attachOutput(t, tm.AttachCommand(ctx, "deck-DEMO-1"), time.Second); !strings.Contains(out, "\x1b]8;") || !strings.Contains(out, "https://example.com/x") {
		t.Fatalf("attach output has no OSC 8 link: %q", out)
	}
	plain := tm.Command(ctx, "-u", "attach-session", "-t", sessionTarget("deck-DEMO-1"))
	if out := attachOutput(t, plain, time.Second); strings.Contains(out, "https://example.com/x") {
		t.Fatalf("a client without hyperlinks got the link, so the test proves nothing: %q", out)
	}
}

func TestScrubEnv(t *testing.T) {
	tm := newTest(t)
	ctx := context.Background()
	if err := tm.ScrubEnv(ctx); err != nil {
		t.Fatalf("no server: %v", err)
	}
	if err := tm.Start(ctx, "deck-KEEP-1", t.TempDir(), script(t, "sleep 30")); err != nil {
		t.Fatal(err)
	}
	set := map[string]string{
		"CLAUDECODE": "1", "CLAUDE_CODE_ENTRYPOINT": "claude-desktop", "CLAUDE_AGENT_SDK_VERSION": "1",
		"CLAUDE_EFFORT": "xhigh", "CLAUDE_DECK_DATA_DIR": "/tmp/x", "CLAUDE_CONFIG_DIR": "/keep", "KEEP_ME": "yes",
	}
	for k, v := range set {
		if out, err := tm.Command(ctx, "set-environment", "-g", k, v).CombinedOutput(); err != nil {
			t.Fatalf("set %s: %v %s", k, err, out)
		}
	}
	if err := tm.ScrubEnv(ctx); err != nil {
		t.Fatal(err)
	}
	out, err := tm.Command(ctx, "show-environment", "-g").Output()
	if err != nil {
		t.Fatal(err)
	}
	global := string(out)
	for _, k := range []string{"CLAUDECODE=", "CLAUDE_CODE_ENTRYPOINT=", "CLAUDE_AGENT_SDK_VERSION=", "CLAUDE_EFFORT=", "CLAUDE_DECK_DATA_DIR="} {
		if strings.Contains(global, "\n"+k) || strings.HasPrefix(global, k) {
			t.Fatalf("%s survived:\n%s", k, global)
		}
	}
	if !strings.Contains(global, "KEEP_ME=yes") || !strings.Contains(global, "CLAUDE_CONFIG_DIR=/keep") {
		t.Fatalf("scrubbed too much:\n%s", global)
	}

	// A pane started afterwards sees the clean environment.
	dump := filepath.Join(t.TempDir(), "env")
	if err := tm.Start(ctx, "deck-ENV-1", t.TempDir(), script(t, "env > "+dump)); err != nil {
		t.Fatal(err)
	}
	var env []byte
	for i := 0; i < 100 && len(env) == 0; i++ {
		time.Sleep(50 * time.Millisecond)
		env, _ = os.ReadFile(dump)
	}
	if !bytes.Contains(env, []byte("KEEP_ME=yes")) || bytes.Contains(env, []byte("CLAUDECODE=")) || bytes.Contains(env, []byte("CLAUDE_CODE_ENTRYPOINT=")) {
		t.Fatalf("pane env:\n%s", env)
	}
}

func TestHostEnv(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "claude-desktop")
	t.Setenv("HOME", "/Users/x")
	for _, kv := range hostEnv() {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains([]string{"HOME", "USER", "LOGNAME", "SHELL", "PATH", "TMPDIR"}, name) {
			t.Fatalf("host env passes %s", kv)
		}
	}
	if !slices.Contains(hostEnv(), "HOME=/Users/x") {
		t.Fatalf("host env = %q", hostEnv())
	}
}

func TestWriteScriptSecrets(t *testing.T) {
	data := t.TempDir()
	cwd := t.TempDir()
	secret := "mongodb://u:p'w$(id)@h/db"
	argv := []string{"sh", "-c", `printf '%s|%s' "$HRM_MONGO_URI" "$DEBUG_ENV"`}
	p, err := WriteScriptSecrets(data, "DEBUG-1", "u1", map[string]string{"DEBUG_ENV": "test"},
		map[string]string{"HRM_MONGO_URI": secret}, cwd, argv)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(p)
	envPath := filepath.Join(data, "run", "DEBUG-1-u1.env")
	if strings.Contains(string(body), "mongodb") || !strings.Contains(string(body), ". '"+envPath+"'; rm -f '"+envPath+"'") {
		t.Fatalf("script:\n%s", body)
	}
	if st, err := os.Stat(envPath); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("env file %v %v", st, err)
	}
	if _, err := WriteScriptSecrets(data, "DEBUG-1", "u2", nil, map[string]string{"BAD NAME": "x"}, cwd, argv); err == nil {
		t.Fatal("accepted a bad secret name")
	}
	if testing.Short() {
		return
	}
	out, err := exec.Command("/bin/zsh", "-f", p).Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != secret+"|test" {
		t.Fatalf("out = %q", out)
	}
	if _, err := os.Stat(envPath); !os.IsNotExist(err) {
		t.Fatalf("env file left behind: %v", err)
	}
}
