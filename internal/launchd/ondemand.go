package launchd

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const chromeApp = "/Applications/Google Chrome.app"

// startWait bounds how long open and stop wait for health to flip.
var startWait = 8 * time.Second

// Open starts a detached serve when nothing answers on the port, then opens the UI unless noBrowser.
func (m *Manager) Open(ctx context.Context, noBrowser bool) error {
	url := fmt.Sprintf("http://localhost:%d", m.Port)
	if _, ok := m.health(ctx); ok {
		fmt.Fprintf(m.Out, "claude-deck already running on %s\n", url)
	} else {
		if err := m.startDetached(); err != nil {
			return err
		}
		if !m.waitHealth(ctx, true) {
			return fmt.Errorf("claude-deck did not answer on %s within %s; see %s", url, startWait, PathsFor(m.Home).Log)
		}
		fmt.Fprintf(m.Out, "started claude-deck on %s (logs in %s)\n", url, PathsFor(m.Home).Log)
	}
	if noBrowser {
		return nil
	}
	args := []string{url}
	if _, err := os.Stat(chromeApp); err == nil {
		args = []string{"-na", "Google Chrome", "--args", "--app=" + url}
	}
	if out, err := m.Run(ctx, "open", args...); err != nil {
		return fmt.Errorf("open %s: %w: %s", url, err, out)
	}
	return nil
}

// Stop asks the running server to shut down over HTTP and waits until it stops answering.
func (m *Manager) Stop(ctx context.Context) error {
	if _, ok := m.health(ctx); !ok {
		fmt.Fprintln(m.Out, "not running")
		return nil
	}
	underLaunchd := m.jobInfo(ctx) != nil && !m.foreignInstance(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/shutdown", m.Port), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Deck", "cli")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("shutdown request: %w", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		return fmt.Errorf("shutdown request: %s", res.Status)
	}
	if !m.waitHealth(ctx, false) {
		return fmt.Errorf("claude-deck still answers on 127.0.0.1:%d after %s", m.Port, startWait)
	}
	fmt.Fprintln(m.Out, "stopped claude-deck; Claude sessions keep running in tmux")
	if underLaunchd {
		fmt.Fprintf(m.Out, "note: the launchd job %s has KeepAlive and will restart it; run `claude-deck uninstall` to stop autostart\n", Label)
	}
	return nil
}

func (m *Manager) startDetached() error {
	exe, err := m.Executable()
	if err != nil {
		return err
	}
	logPath := PathsFor(m.Home).Log
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return err
	}
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer logf.Close()
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer devnull.Close()
	cmd := exec.Command(exe, "serve")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(os.Environ(), "PATH="+detachedPath(m.Home, os.Getenv("PATH")))
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start serve: %w", err)
	}
	return cmd.Process.Release()
}

// waitHealth polls until health answers (up=true) or stops answering (up=false).
func (m *Manager) waitHealth(ctx context.Context, up bool) bool {
	deadline := time.Now().Add(startWait)
	for {
		if _, ok := m.health(ctx); ok == up {
			return true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// detachedPath appends the usual tool dirs, since an app launched from Finder only gets the system PATH.
func detachedPath(home, cur string) string {
	var dirs []string
	seen := map[string]bool{}
	for _, d := range append(strings.Split(cur, ":"), "/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local", "bin")) {
		if d != "" && !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	for _, d := range systemPath {
		if !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	return strings.Join(dirs, ":")
}
