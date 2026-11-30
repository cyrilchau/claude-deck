package launchd

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const Label = "vn.ghn.claude-deck"

// systemPath always ends the job's PATH.
var systemPath = []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}

// tools are the binaries the server execs; their directories go on the job's PATH.
var tools = []string{"tmux", "git", "claude"}

type Paths struct {
	Home, Binary, Plist, Log string
}

func PathsFor(home string) Paths {
	return Paths{
		Home:   home,
		Binary: filepath.Join(home, ".local", "bin", "claude-deck"),
		Plist:  filepath.Join(home, "Library", "LaunchAgents", Label+".plist"),
		Log:    filepath.Join(home, "Library", "Logs", "claude-deck.log"),
	}
}

// JobPath builds the job's PATH from the tools' directories plus the system dirs, and lists tools not found.
func JobPath(lookPath func(string) (string, error)) (string, []string) {
	var dirs, missing []string
	seen := map[string]bool{}
	add := func(d string) {
		if !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	for _, t := range tools {
		p, err := lookPath(t)
		if err != nil {
			missing = append(missing, t)
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		add(filepath.Dir(p))
	}
	for _, d := range systemPath {
		add(d)
	}
	return strings.Join(dirs, ":"), missing
}

// Plist renders the LaunchAgent; AbandonProcessGroup keeps tmux alive when launchd restarts the job.
func Plist(p Paths, jobPath string) []byte {
	var b bytes.Buffer
	str := func(s string) string {
		var e bytes.Buffer
		xml.EscapeText(&e, []byte(s))
		return "<string>" + e.String() + "</string>"
	}
	key := func(k string) { fmt.Fprintf(&b, "\t<key>%s</key>\n", k) }
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`)
	key("Label")
	fmt.Fprintf(&b, "\t%s\n", str(Label))
	key("ProgramArguments")
	fmt.Fprintf(&b, "\t<array>\n\t\t%s\n\t\t%s\n\t</array>\n", str(p.Binary), str("serve"))
	for _, k := range []string{"RunAtLoad", "KeepAlive", "AbandonProcessGroup"} {
		key(k)
		b.WriteString("\t<true/>\n")
	}
	key("ProcessType")
	fmt.Fprintf(&b, "\t%s\n", str("Interactive"))
	key("StandardOutPath")
	fmt.Fprintf(&b, "\t%s\n", str(p.Log))
	key("StandardErrorPath")
	fmt.Fprintf(&b, "\t%s\n", str(p.Log))
	key("EnvironmentVariables")
	fmt.Fprintf(&b, "\t<dict>\n\t\t<key>HOME</key>\n\t\t%s\n\t\t<key>PATH</key>\n\t\t%s\n\t</dict>\n", str(p.Home), str(jobPath))
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}

// Runner executes a command and returns its combined output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

func ExecRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

type Manager struct {
	Home       string
	Port       int
	UID        int
	LookPath   func(string) (string, error)
	Executable func() (string, error)
	Run        Runner
	Out        io.Writer
}

func New(port int, out io.Writer) (*Manager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Manager{
		Home: home, Port: port, UID: os.Getuid(),
		LookPath: exec.LookPath, Executable: os.Executable, Run: ExecRunner, Out: out,
	}, nil
}

func (m *Manager) domain() string  { return fmt.Sprintf("gui/%d", m.UID) }
func (m *Manager) service() string { return m.domain() + "/" + Label }

func (m *Manager) Install(ctx context.Context, dryRun bool) error {
	p := PathsFor(m.Home)
	jobPath, missing := JobPath(m.LookPath)
	plist := Plist(p, jobPath)
	src, err := m.Executable()
	if err != nil {
		return err
	}
	if src, err = filepath.EvalSymlinks(src); err != nil {
		return err
	}
	for _, t := range missing {
		fmt.Fprintf(m.Out, "warning: %s not found on PATH; the job's PATH will not include it\n", t)
	}
	if dryRun {
		fmt.Fprintf(m.Out, "would copy %s -> %s (0755)\nwould write %s:\n%s", src, p.Binary, p.Plist, plist)
		fmt.Fprintf(m.Out, "would run:\n  launchctl bootout %s\n  launchctl bootstrap %s %s\n", m.service(), m.domain(), p.Plist)
		return nil
	}
	if m.foreignInstance(ctx) {
		return fmt.Errorf("another claude-deck already answers on 127.0.0.1:%d and is not the launchd job; stop it first, then re-run install", m.Port)
	}
	if err := copyBinary(src, p.Binary); err != nil {
		return fmt.Errorf("copy binary: %w", err)
	}
	fmt.Fprintf(m.Out, "copied %s -> %s\n", src, p.Binary)
	if err := os.MkdirAll(filepath.Dir(p.Log), 0o755); err != nil {
		return err
	}
	if err := writeAtomic(p.Plist, plist, 0o644); err != nil {
		return fmt.Errorf("write plist: %w", err)
	}
	fmt.Fprintf(m.Out, "wrote %s\n", p.Plist)
	m.bootout(ctx)
	// launchd can still be tearing the old job down right after bootout.
	var out []byte
	for i := 0; i < 5; i++ {
		if out, err = m.Run(ctx, "launchctl", "bootstrap", m.domain(), p.Plist); err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		return fmt.Errorf("launchctl bootstrap: %w: %s", err, strings.TrimSpace(string(out)))
	}
	fmt.Fprintf(m.Out, "loaded %s; logs in %s\n", m.service(), p.Log)
	return nil
}

func (m *Manager) Uninstall(ctx context.Context, dryRun bool) error {
	p := PathsFor(m.Home)
	if dryRun {
		fmt.Fprintf(m.Out, "would run:\n  launchctl bootout %s\nwould remove %s\n", m.service(), p.Plist)
	} else {
		m.bootout(ctx)
		if err := os.Remove(p.Plist); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		fmt.Fprintf(m.Out, "unloaded %s and removed %s\n", m.service(), p.Plist)
	}
	fmt.Fprintf(m.Out, "the binary %s and the data dir are kept; delete them by hand if you no longer want them\n", p.Binary)
	return nil
}

func (m *Manager) Status(ctx context.Context) error {
	info := m.jobInfo(ctx)
	if info == nil {
		fmt.Fprintf(m.Out, "launchd: %s not loaded\n", m.service())
	} else {
		fmt.Fprintf(m.Out, "launchd: %s", m.service())
		for _, k := range []string{"state", "pid", "last exit code"} {
			if v, ok := info[k]; ok {
				fmt.Fprintf(m.Out, " · %s=%s", k, v)
			}
		}
		fmt.Fprintln(m.Out)
	}
	if v, ok := m.health(ctx); ok {
		fmt.Fprintf(m.Out, "health: ok on 127.0.0.1:%d (version %s)\n", m.Port, v)
		if m.foreignInstance(ctx) {
			fmt.Fprintln(m.Out, "instance: running on demand, not under launchd (stop it with `claude-deck stop`)")
		}
	} else {
		fmt.Fprintf(m.Out, "health: no answer on 127.0.0.1:%d\n", m.Port)
	}
	return nil
}

// bootout unloads the job; "not loaded" is the expected failure on a first install.
func (m *Manager) bootout(ctx context.Context) {
	out, err := m.Run(ctx, "launchctl", "bootout", m.service())
	if err != nil && !notLoaded(string(out)) {
		fmt.Fprintf(m.Out, "warning: launchctl bootout: %v: %s\n", err, strings.TrimSpace(string(out)))
	}
}

func notLoaded(out string) bool {
	out = strings.ToLower(out)
	return strings.Contains(out, "no such process") || strings.Contains(out, "could not find") || strings.Contains(out, "not find service")
}

// jobInfo returns the top-level "key = value" lines of launchctl print, or nil when the job is not loaded.
func (m *Manager) jobInfo(ctx context.Context) map[string]string {
	out, err := m.Run(ctx, "launchctl", "print", m.service())
	if err != nil {
		return nil
	}
	info := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(l, "\t") || strings.HasPrefix(l, "\t\t") {
			continue
		}
		k, v, ok := strings.Cut(strings.TrimSpace(l), " = ")
		if ok {
			if _, dup := info[k]; !dup {
				info[k] = v
			}
		}
	}
	return info
}

func (m *Manager) health(ctx context.Context) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/health", m.Port), nil)
	if err != nil {
		return "", false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", false
	}
	defer res.Body.Close()
	var body struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&body) != nil || !body.OK {
		return "", false
	}
	return body.Version, true
}

// foreignInstance reports a deck answering on the port that is not the launchd job's process.
func (m *Manager) foreignInstance(ctx context.Context) bool {
	if _, ok := m.health(ctx); !ok {
		return false
	}
	jobPID, _ := strconv.Atoi(m.jobInfo(ctx)["pid"])
	if jobPID == 0 {
		return true
	}
	out, err := m.Run(ctx, "lsof", "-nP", fmt.Sprintf("-iTCP:%d", m.Port), "-sTCP:LISTEN", "-t")
	if err != nil {
		return false
	}
	for _, f := range strings.Fields(string(out)) {
		if pid, _ := strconv.Atoi(f); pid != 0 && pid != jobPID {
			return true
		}
	}
	return false
}

func copyBinary(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeAtomic(dst, b, 0o755)
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
