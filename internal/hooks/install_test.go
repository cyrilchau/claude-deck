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
			Hooks []struct {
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
	if n := len(s.Hooks["PreToolUse"]); n != 1 {
		t.Fatalf("PreToolUse entries = %d", n)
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
