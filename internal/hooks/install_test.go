package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const it2 = `"\"/Users/x/.config/iterm2/it2\" handle-agent-hook"`

var fixtureSettings = `{
  "env": {
    "A": "b"
  },
  "permissions": {
    "allow": [],
    "defaultMode": "auto"
  },
  "hooks": {
    "Notification": [
      {
        "hooks": [
          {
            "type": "command",
            "command": ` + it2 + `
          }
        ]
      }
    ],
    "PreToolUse": [
      {
        "hooks": [
          {
            "type": "command",
            "command": ` + it2 + `
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": ` + it2 + `
          }
        ]
      }
    ]
  },
  "model": "opus",
  "tui": {
    "z": 1,
    "a": "<&>"
  }
}
`

func topKeys(t *testing.T, b []byte) []string {
	t.Helper()
	o, err := parseObject(b)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, m := range o {
		keys = append(keys, m.key)
	}
	return keys
}

func TestMergeInstallUninstall(t *testing.T) {
	cmd := Command(7777)
	out, err := Merge([]byte(fixtureSettings), cmd, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(topKeys(t, out), ","); got != "env,permissions,hooks,model,tui" {
		t.Fatalf("top keys = %s", got)
	}
	var s struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
				Async   bool   `json:"async"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(out, &s); err != nil {
		t.Fatal(err)
	}
	for _, ev := range Events {
		entries := s.Hooks[ev]
		last := entries[len(entries)-1]
		if last.Hooks[0].Command != cmd || !last.Hooks[0].Async {
			t.Fatalf("%s: last entry = %+v", ev, last)
		}
	}
	if n := len(s.Hooks["Notification"]); n != 2 {
		t.Fatalf("Notification entries = %d", n)
	}
	// The fixture's own PreToolUse hook stays; the deck's entry only matches ExitPlanMode.
	if pre := s.Hooks["PreToolUse"]; len(pre) != 2 || pre[0].Hooks[0].Command == cmd || pre[1].Matcher != "ExitPlanMode" {
		t.Fatalf("PreToolUse entries = %+v", pre)
	}
	if m := s.Hooks["PostToolUse"][len(s.Hooks["PostToolUse"])-1].Matcher; m != "" {
		t.Fatalf("PostToolUse matcher = %q", m)
	}
	if !bytes.Contains(out, []byte(`"a": "<&>"`)) || !bytes.Contains(out, []byte(`2>&1 || true`)) {
		t.Fatalf("HTML escaping leaked:\n%s", out)
	}
	if !strings.HasPrefix(string(out), "{\n  \"env\": {\n    \"A\": \"b\"\n  },") {
		t.Fatalf("indentation changed:\n%s", out)
	}

	again, err := Merge(out, Command(7791), true)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(again, []byte("/hook")) != len(Events) || !bytes.Contains(again, []byte("localhost:7791/hook")) {
		t.Fatalf("reinstall duplicated or kept old port:\n%s", again)
	}

	back, err := Merge(again, cmd, false)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != fixtureSettings {
		t.Fatalf("uninstall did not restore the original:\n%s", Diff("settings", fixtureSettings, string(back)))
	}
	same, err := Merge(back, cmd, false)
	if err != nil || string(same) != fixtureSettings {
		t.Fatalf("second uninstall changed the file: %v", err)
	}
}

func TestRunDryRunAndBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	os.WriteFile(path, []byte(fixtureSettings), 0o600)
	var out, errb bytes.Buffer
	o := Options{Install: true, Settings: path, Port: 7777, DryRun: true}
	if err := Run(o, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != fixtureSettings {
		t.Fatal("dry run wrote the file")
	}
	if !strings.Contains(out.String(), "+") || !strings.Contains(out.String(), "X-Deck") {
		t.Fatalf("dry run output:\n%s", out.String())
	}
	o.DryRun, o.NoSync = false, true
	out.Reset()
	if err := Run(o, &out, &errb); err != nil {
		t.Fatal(err)
	}
	baks, _ := filepath.Glob(path + ".bak-*")
	if len(baks) != 1 {
		t.Fatalf("backups = %v", baks)
	}
	if b, _ := os.ReadFile(baks[0]); string(b) != fixtureSettings {
		t.Fatal("backup differs from original")
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode())
	}
	out.Reset()
	if err := Run(o, &out, &errb); err != nil || !strings.Contains(out.String(), "already up to date") {
		t.Fatalf("second run: %v %s", err, out.String())
	}
}

func TestRunBackupsNeverCollide(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	os.WriteFile(path, []byte(fixtureSettings), 0o600)
	var out, errb bytes.Buffer
	for _, install := range []bool{true, false, true} {
		if err := Run(Options{Install: install, Settings: path, Port: 7777, NoSync: true}, &out, &errb); err != nil {
			t.Fatal(err)
		}
	}
	baks, _ := filepath.Glob(path + ".bak-*")
	if len(baks) != 3 {
		t.Fatalf("backups = %v", baks)
	}
	originals := 0
	for _, b := range baks {
		if got, _ := os.ReadFile(b); string(got) == fixtureSettings {
			originals++
		}
	}
	if originals != 2 { // before the first install and after the uninstall
		t.Fatalf("original content kept in %d backups", originals)
	}
}

func TestRunFollowsSymlinkAtomically(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "settings.json")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.WriteFile(real, []byte(fixtureSettings), 0o640)
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if err := Run(Options{Install: true, Settings: link, Port: 7777, NoSync: true}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink replaced: %v", err)
	}
	b, _ := os.ReadFile(real)
	if !strings.Contains(string(b), "X-Deck") {
		t.Fatal("target not updated")
	}
	if st, _ := os.Stat(real); st.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v", st.Mode())
	}
	if tmp, _ := filepath.Glob(filepath.Join(filepath.Dir(real), ".settings.json.tmp*")); len(tmp) != 0 {
		t.Fatalf("temp files left: %v", tmp)
	}
}

func TestRunSyncsWhenHubIsUpToDate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	installed, err := Merge([]byte(fixtureSettings), Command(7777), true)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, installed, 0o600)
	marker := filepath.Join(dir, "synced")
	script := filepath.Join(dir, "sync.sh")
	os.WriteFile(script, []byte("#!/bin/sh\necho x >> '"+marker+"'\n"), 0o700)
	runs := func() int {
		b, _ := os.ReadFile(marker)
		return strings.Count(string(b), "x")
	}
	o := Options{Install: true, Settings: path, Sync: script, Port: 7777}
	for _, c := range []struct {
		name         string
		dryRun, skip bool
		want         int
	}{
		{"dry run never syncs", true, false, 0},
		{"no-sync skips it", false, true, 0},
		{"up to date still syncs", false, false, 1},
	} {
		o.DryRun, o.NoSync = c.dryRun, c.skip
		var out, errb bytes.Buffer
		if err := Run(o, &out, &errb); err != nil || !strings.Contains(out.String(), "already up to date") {
			t.Fatalf("%s: %v %s", c.name, err, out.String())
		}
		if got := runs(); got != c.want {
			t.Fatalf("%s: sync ran %d times, want %d", c.name, got, c.want)
		}
	}
}

func TestInstalled(t *testing.T) {
	full, err := Merge([]byte(fixtureSettings), Command(7777), true)
	if err != nil {
		t.Fatal(err)
	}
	if !Installed(full) {
		t.Fatal("installed settings not recognised")
	}
	partial := strings.Replace(string(full), `"Stop"`, `"StopX"`, 1)
	for name, body := range map[string]string{"empty": "", "no hooks": fixtureSettings, "missing an event": partial, "not json": "{"} {
		if Installed([]byte(body)) {
			t.Fatalf("%s: reported installed", name)
		}
	}
}

func TestRunWritesAccountSettings(t *testing.T) {
	dir := t.TempDir()
	hub := filepath.Join(dir, "hub.json")
	os.WriteFile(hub, []byte(fixtureSettings), 0o600)
	kept := filepath.Join(dir, "a", "settings.json")
	os.MkdirAll(filepath.Dir(kept), 0o700)
	os.WriteFile(kept, []byte(`{"theme":"dark"}`), 0o600)
	fresh := filepath.Join(dir, "b", "settings.json")
	os.MkdirAll(filepath.Dir(fresh), 0o700)
	untouched := filepath.Join(dir, "c", "settings.json")
	os.MkdirAll(filepath.Dir(untouched), 0o700)

	var out, errb bytes.Buffer
	o := Options{Install: true, Settings: hub, Accounts: []string{kept, fresh}, Port: 7777, NoSync: true}
	if err := Run(o, &out, &errb); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{hub, kept, fresh} {
		if b, _ := os.ReadFile(p); !Installed(b) {
			t.Fatalf("%s: hooks missing:\n%s", p, b)
		}
	}
	if b, _ := os.ReadFile(kept); !strings.Contains(string(b), `"theme": "dark"`) {
		t.Fatalf("other keys lost: %s", b)
	}

	o.Install, o.Accounts = false, []string{kept, fresh, untouched}
	if err := Run(o, &out, &errb); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{hub, kept, fresh} {
		if b, _ := os.ReadFile(p); Installed(b) || strings.Contains(string(b), "X-Deck") {
			t.Fatalf("%s: hooks left after uninstall:\n%s", p, b)
		}
	}
	if _, err := os.Stat(untouched); err == nil {
		t.Fatal("uninstall created a settings file")
	}
}

func TestRunCreatesMissingHubDir(t *testing.T) {
	hub := filepath.Join(t.TempDir(), "never-ran-claude", "settings.json")
	var out, errb bytes.Buffer
	if err := Run(Options{Install: true, Settings: hub, Port: 7777, NoSync: true}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(hub); !Installed(b) {
		t.Fatalf("hub = %s", b)
	}
}
