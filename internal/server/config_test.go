package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"claude-deck/internal/hooks"
)

func TestConfigAccounts(t *testing.T) {
	f := newFixture(t, false)
	os.WriteFile(filepath.Join(f.cfgDir, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"acct@x.test"}}`), 0o600)
	settings, err := hooks.Merge(nil, hooks.Command(7777), true)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(f.cfgDir, "settings.json"), settings, 0o600)
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".claude-new"), 0o700)
	os.WriteFile(filepath.Join(home, ".claude-new", ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"new@x.test"}}`), 0o600)
	f.s.Config.Home = home

	code, cfg := f.json(t, "GET", "/api/config", nil)
	if code != 200 {
		t.Fatalf("config %d %v", code, cfg)
	}
	accts := cfg["accounts"].([]any)
	if len(accts) != 2 {
		t.Fatalf("accounts = %v", accts)
	}
	want := []map[string]any{
		{"id": "acct", "label": "A", "email": "acct@x.test", "hooks": true},
		{"id": "new", "label": "new", "email": "new@x.test", "hooks": false},
	}
	for i, w := range want {
		got := accts[i].(map[string]any)
		if len(got) != len(w) {
			t.Fatalf("account %d fields = %v", i, got)
		}
		for k, v := range w {
			if got[k] != v {
				t.Fatalf("account %d %s = %v, want %v", i, k, got[k], v)
			}
		}
	}
}

func TestDefaultAccountLaunch(t *testing.T) {
	f := newFixture(t, true)
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"me@x.test"}}`), 0o600)
	f.s.Config.Accounts, f.s.Config.DefaultAccount, f.s.Config.Home = nil, "", home

	_, cfg := f.json(t, "GET", "/api/config", nil)
	accts := cfg["accounts"].([]any)
	if len(accts) != 1 || accts[0].(map[string]any)["id"] != "default" || accts[0].(map[string]any)["email"] != "me@x.test" {
		t.Fatalf("accounts = %v", accts)
	}
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w"})
	code, sess := f.json(t, "POST", "/api/cards/DEMO-1/execute", nil)
	if code != 200 || sess["accountId"] != "default" {
		t.Fatalf("execute %d %v", code, sess)
	}
	script, _ := os.ReadFile(filepath.Join(f.s.Config.DataDir, "run", "DEMO-1-"+sess["id"].(string)+".sh"))
	if strings.Contains(string(script), "CLAUDE_CONFIG_DIR") || !strings.Contains(string(script), "export CLAUDE_DECK_CARD='DEMO-1'") {
		t.Fatalf("script = %s", script)
	}
}

func TestSavvyFlowPrefix(t *testing.T) {
	f := newFixture(t, false)
	f.json(t, "PUT", "/api/cards/DEMO-1", map[string]any{"workspaceId": "w"})
	command := func() string {
		t.Helper()
		code, p := f.json(t, "GET", "/api/cards/DEMO-1/preview", nil)
		if code != 200 {
			t.Fatalf("preview %d %v", code, p)
		}
		return p["command"].(string)
	}
	off, on := false, true
	for _, c := range []struct {
		name      string
		installed bool
		force     *bool
		want      bool
	}{
		{"installed", true, nil, true},
		{"installed but off", true, &off, false},
		{"not installed", false, nil, false},
		{"not installed but on", false, &on, true},
	} {
		if !c.installed {
			os.Remove(filepath.Join(f.cfgDir, "plugins", "installed_plugins.json"))
		}
		f.s.Config.SavvyFlow = c.force
		if got := strings.Contains(command(), "/savvy-flow:savvy-flow "); got != c.want {
			t.Fatalf("%s: prefix = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAuthWithoutJiraSite(t *testing.T) {
	f := newFixture(t, false)
	f.s.Config.Jira.BaseURL = ""
	f.s.Jira = KeychainJira(f.s.Config)
	code, out := f.json(t, "GET", "/api/auth", nil)
	if code != 200 || out["ok"] != false || out["reason"] != "no jira url" {
		t.Fatalf("auth %d %v", code, out)
	}
}
