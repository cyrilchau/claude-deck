package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"claude-deck/internal/composer"
)

const Prefix = "deck-"

type State string

const (
	Missing State = "missing"
	Alive   State = "alive"
	Dead    State = "dead"
)

// DeckSocket is the deck's own server, hosted by HostApp, apart from the user's default tmux server.
const DeckSocket = "claude-deck"

// ErrNoAccess means the server's processes may not read a directory (macOS privacy rules apply to the server, not the deck).
var ErrNoAccess = errors.New("tmux server cannot read the directory")

// hostWait bounds how long EnsureServer waits for the host app's server.
var hostWait = 5 * time.Second

// Tmux talks to one tmux server; an empty Socket means the default server.
type Tmux struct {
	Socket string
	// Bin is the absolute tmux path resolved at startup; empty falls back to a PATH lookup.
	Bin string
	// HostApp runs the server so its panes get that app's Documents access; empty lets new-session start one.
	HostApp string
}

// Path returns the tmux binary used for every invocation.
func (t Tmux) Path() string {
	if t.Bin != "" {
		return t.Bin
	}
	return "tmux"
}

func SessionName(key string) string { return Prefix + key }

// Targets are prefixed with "=" because tmux otherwise prefix-matches (deck-DEMO-1 would hit deck-DEMO-12).
func sessionTarget(name string) string { return "=" + name }
func paneTarget(name string) string    { return "=" + name + ":" }

// Command builds a tmux invocation against this server.
func (t Tmux) Command(ctx context.Context, args ...string) *exec.Cmd {
	if t.Socket != "" {
		args = append([]string{"-L", t.Socket}, args...)
	}
	return exec.CommandContext(ctx, t.Path(), args...)
}

func (t Tmux) run(ctx context.Context, args ...string) (string, error) {
	out, err := t.Command(ctx, args...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("tmux %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// Start runs script detached in a new session that keeps its pane after exit.
func (t Tmux) Start(ctx context.Context, name, cwd, script string) error {
	_, err := t.run(ctx,
		"new-session", "-d", "-s", name, "-x", "200", "-y", "50", "-c", cwd, composer.ShellQuote(script),
		";", "set-option", "-t", paneTarget(name), "remain-on-exit", "on",
		";", "set-option", "-t", paneTarget(name), "window-size", "latest",
		";", "set-option", "-t", paneTarget(name), "status", "off")
	return err
}

// ServerPID returns the running server's pid, or 0 when none answers.
func (t Tmux) ServerPID(ctx context.Context) int {
	out, err := t.Command(ctx, "display", "-p", "#{pid}").Output()
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return pid
}

// EnsureServer opens HostApp when no server answers and waits for its server.
func (t Tmux) EnsureServer(ctx context.Context) error {
	if t.HostApp == "" || t.ServerPID(ctx) != 0 {
		return nil
	}
	name := strings.TrimSuffix(filepath.Base(t.HostApp), ".app")
	if _, err := os.Stat(t.HostApp); err != nil {
		return fmt.Errorf("%s is not installed; run make install-tmux-host", name)
	}
	open := exec.CommandContext(ctx, "open", "-g", "-j", t.HostApp)
	open.Env = hostEnv()
	if out, err := open.CombinedOutput(); err != nil {
		return fmt.Errorf("open %s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	deadline := time.Now().Add(hostWait)
	for t.ServerPID(ctx) == 0 {
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not start a tmux server within %s", name, hostWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil
}

// hostEnv is the environment the host app opens with: open hands its own environment to the app, and the
// server's global environment reaches every pane, so a deck started from a Claude session must not pass that on.
func hostEnv() []string {
	var env []string
	for _, k := range []string{"HOME", "USER", "LOGNAME", "SHELL", "PATH", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// inheritedEnv matches what a parent Claude Code session exports; with it claude runs as that parent's child.
var inheritedEnv = regexp.MustCompile(`^(CLAUDECODE|CLAUDE_CODE_\w+|CLAUDE_AGENT_SDK_\w+|CLAUDE_EFFORT|CLAUDE_PID|CLAUDE_PREVIEW_\w+|CLAUDE_DECK_DATA_DIR)$`)

// ScrubEnv removes a parent Claude session's variables from the server's global environment; running panes keep theirs.
func (t Tmux) ScrubEnv(ctx context.Context) error {
	if t.ServerPID(ctx) == 0 {
		return nil
	}
	out, err := t.run(ctx, "show-environment", "-g")
	if err != nil {
		return err
	}
	var args []string
	for _, line := range strings.Split(out, "\n") {
		name, _, _ := strings.Cut(line, "=")
		if !inheritedEnv.MatchString(name) {
			continue
		}
		if len(args) > 0 {
			args = append(args, ";")
		}
		args = append(args, "set-environment", "-g", "-u", name)
	}
	if len(args) == 0 {
		return nil
	}
	_, err = t.run(ctx, args...)
	return err
}

// Probe lists dir from inside the running server; ErrNoAccess when macOS denies it, nil when no server runs yet.
func (t Tmux) Probe(ctx context.Context, dir string) error {
	if t.ServerPID(ctx) == 0 {
		return nil
	}
	// run-shell expands formats, so a literal # is doubled.
	cmd := "ls " + composer.ShellQuote(dir) + " 2>&1 >/dev/null && echo ok"
	// run-shell exits 1 when ls fails; the output says why.
	b, err := t.Command(ctx, "run-shell", strings.ReplaceAll(cmd, "#", "##")).CombinedOutput()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return err
	}
	switch out := strings.TrimSpace(string(b)); {
	case out == "ok":
		return nil
	case strings.Contains(out, "not permitted"):
		return fmt.Errorf("%w: %s", ErrNoAccess, dir)
	default:
		return fmt.Errorf("tmux server cannot list %s: %s", dir, out)
	}
}

// State reports whether the session exists and whether any of its panes still runs.
func (t Tmux) State(ctx context.Context, name string) (State, error) {
	out, err := t.Command(ctx, "list-panes", "-t", paneTarget(name), "-F", "#{pane_dead}").Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return Missing, nil
	}
	if err != nil {
		return "", err
	}
	for _, l := range strings.Fields(string(out)) {
		if l == "0" {
			return Alive, nil
		}
	}
	return Dead, nil
}

// Kill removes the session; a missing session is not an error.
func (t Tmux) Kill(ctx context.Context, name string) error {
	st, err := t.State(ctx, name)
	if err != nil || st == Missing {
		return err
	}
	_, err = t.run(ctx, "kill-session", "-t", sessionTarget(name))
	return err
}

// List returns deck session names; no server means none.
func (t Tmux) List(ctx context.Context) ([]string, error) {
	out, err := t.Command(ctx, "list-sessions", "-F", "#{session_name}").Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, n := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.HasPrefix(n, Prefix) {
			names = append(names, n)
		}
	}
	return names, nil
}

// ResizeWindow pins the session's window to cols x rows (tmux switches it to window-size manual).
func (t Tmux) ResizeWindow(ctx context.Context, name string, cols, rows int) error {
	_, err := t.run(ctx, "resize-window", "-t", paneTarget(name), "-x", fmt.Sprint(cols), "-y", fmt.Sprint(rows))
	return err
}

// AttachCommand attaches a UTF-8 client to the session; killing it never kills the session.
func (t Tmux) AttachCommand(ctx context.Context, name string) *exec.Cmd {
	// -T hyperlinks: without it tmux drops the OSC 8 links Claude Code prints before they reach xterm.js.
	return t.Command(ctx, "-u", "-T", "hyperlinks", "attach-session", "-t", sessionTarget(name))
}

// Shebang gives scripts the login PATH under launchd; tests swap it for a plain shell.
var Shebang = "#!/bin/zsh -il"

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// WriteScript writes <dataDir>/run/<key>-<id>.sh, quoting every value.
func WriteScript(dataDir, key, id string, env map[string]string, cwd string, argv []string) (string, error) {
	return WriteScriptSecrets(dataDir, key, id, env, nil, cwd, argv)
}

// WriteScriptSecrets is WriteScript plus secrets, which go to <key>-<id>.env (0600) instead of the script;
// the script sources that file and deletes it before claude starts, so the values stay off disk.
func WriteScriptSecrets(dataDir, key, id string, env, secrets map[string]string, cwd string, argv []string) (string, error) {
	if strings.ContainsAny(key+id, "/\\") || key == "" || id == "" {
		return "", fmt.Errorf("invalid script name %q-%q", key, id)
	}
	dir := filepath.Join(dataDir, "run")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	exports := func(vars map[string]string) (string, error) {
		names := make([]string, 0, len(vars))
		for k := range vars {
			if !envName.MatchString(k) {
				return "", fmt.Errorf("invalid env name %q", k)
			}
			names = append(names, k)
		}
		sort.Strings(names)
		var b strings.Builder
		for _, k := range names {
			fmt.Fprintf(&b, "export %s=%s\n", k, composer.ShellQuote(vars[k]))
		}
		return b.String(), nil
	}
	envLines, err := exports(env)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(Shebang + "\n")
	b.WriteString(envLines)
	if len(secrets) > 0 {
		secretLines, err := exports(secrets)
		if err != nil {
			return "", err
		}
		envPath := filepath.Join(dir, key+"-"+id+".env")
		if err := os.WriteFile(envPath, []byte(secretLines), 0o600); err != nil {
			return "", err
		}
		if err := os.Chmod(envPath, 0o600); err != nil {
			return "", err
		}
		q := composer.ShellQuote(envPath)
		fmt.Fprintf(&b, ". %s; rm -f %s\n", q, q)
	}
	fmt.Fprintf(&b, "cd %s || exit 1\n", composer.ShellQuote(cwd))
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = composer.ShellQuote(a)
	}
	fmt.Fprintf(&b, "exec %s\n", strings.Join(quoted, " "))
	path := filepath.Join(dir, key+"-"+id+".sh")
	if err := os.WriteFile(path, []byte(b.String()), 0o700); err != nil {
		return "", err
	}
	return path, os.Chmod(path, 0o700)
}

// SendKey presses one tmux key name (e.g. Escape) in the session's pane.
func (t Tmux) SendKey(ctx context.Context, name, key string) error {
	_, err := t.run(ctx, "send-keys", "-t", paneTarget(name), key)
	return err
}

// Paste delivers text as one bracketed paste into the session's pane, then presses Enter.
func (t Tmux) Paste(ctx context.Context, name, buffer, text string) error {
	load := t.Command(ctx, "load-buffer", "-b", buffer, "-")
	load.Stdin = strings.NewReader(text)
	if out, err := load.CombinedOutput(); err != nil {
		return fmt.Errorf("tmux load-buffer: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if _, err := t.run(ctx, "paste-buffer", "-p", "-d", "-b", buffer, "-t", paneTarget(name)); err != nil {
		t.Command(ctx, "delete-buffer", "-b", buffer).Run()
		return err
	}
	// Give the app a moment to take the paste before Enter, or it can land inside the pasted text.
	select {
	case <-time.After(PasteSettle):
	case <-ctx.Done():
		return ctx.Err()
	}
	_, err := t.run(ctx, "send-keys", "-t", paneTarget(name), "Enter")
	return err
}

// PasteSettle is the pause between a paste and its Enter.
var PasteSettle = 150 * time.Millisecond
