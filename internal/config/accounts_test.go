package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func login(email string) string {
	return `{"projects":{},"oauthAccount":{"emailAddress":"` + email + `"}}`
}

func writeConfigDir(t *testing.T, dir, claudeJSON string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(claudeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverAccounts(t *testing.T) {
	home := t.TempDir()
	writeConfigDir(t, filepath.Join(home, ".claude-a"), login("a@x.test"))
	writeConfigDir(t, filepath.Join(home, ".claude-b"), `{"projects":{}}`) // never logged in
	writeConfigDir(t, filepath.Join(home, ".claude-main"), login("g@x.test"))
	writeConfigDir(t, filepath.Join(home, ".claude-taken"), login("t@x.test"))
	writeConfigDir(t, filepath.Join(home, ".claude-a b"), login("s@x.test"))
	writeConfigDir(t, filepath.Join(home, ".claude"), login("hub@x.test"))
	if err := os.WriteFile(filepath.Join(home, ".claude-c"), []byte(login("c@x.test")), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "elsewhere")
	writeConfigDir(t, other, login("o@x.test"))
	c := &Config{Home: home, DefaultAccount: "main", Accounts: []Account{
		{ID: "main", Label: "Main", ConfigDir: filepath.Join(home, ".claude-main")},
		{ID: "taken", Label: "Taken", ConfigDir: other},
	}}

	var got []string
	for _, a := range c.AccountList() {
		got = append(got, a.ID+"|"+a.Label+"|"+a.Email)
	}
	want := []string{"main|Main|g@x.test", "taken|Taken|o@x.test", "a|a|a@x.test"}
	if !slices.Equal(got, want) {
		t.Fatalf("accounts = %v, want %v", got, want)
	}
	if a, ok := c.FindAccount("a"); !ok || a.ConfigDir != filepath.Join(home, ".claude-a") {
		t.Fatalf("FindAccount(a) = %+v %v", a, ok)
	}
	if a, ok := c.FindAccount(""); !ok || a.ID != "main" {
		t.Fatalf("FindAccount('') = %+v %v", a, ok)
	}
	if _, ok := c.FindAccount("b"); ok {
		t.Fatal("a dir without a login was found")
	}

	c.Home = ""
	if n := len(c.AccountList()); n != 2 {
		t.Fatalf("empty Home listed %d accounts", n)
	}
	if _, ok := c.FindAccount("a"); ok {
		t.Fatal("empty Home still discovers")
	}
}

func TestAccountEmailIsNeverSaved(t *testing.T) {
	b, err := json.Marshal(Account{ID: "a", Email: "a@x.test"})
	if err != nil || strings.Contains(string(b), "x.test") {
		t.Fatalf("marshal = %s %v", b, err)
	}
}

func TestDefaultAccountOnlyWithoutOthers(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(login("me@x.test")), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Config{Home: home}
	got := c.AccountList()
	if len(got) != 1 || got[0].ID != DefaultAccountID || got[0].Email != "me@x.test" || got[0].ConfigDir != "" ||
		got[0].Dir(home) != filepath.Join(home, ".claude") {
		t.Fatalf("accounts = %+v", got)
	}
	if a, ok := c.FindAccount(""); !ok || a.ID != DefaultAccountID {
		t.Fatalf("FindAccount('') = %+v %v", a, ok)
	}

	writeConfigDir(t, filepath.Join(home, ".claude-work"), login("w@x.test"))
	if got := c.AccountList(); len(got) != 1 || got[0].ID != "work" {
		t.Fatalf("with a profile = %+v", got)
	}
	if a, ok := c.FindAccount(""); !ok || a.ID != "work" {
		t.Fatalf("FindAccount('') with a profile = %+v %v", a, ok)
	}
	if _, ok := c.FindAccount(DefaultAccountID); ok {
		t.Fatal("default offered next to a profile")
	}
}

func TestDefaultsArePortable(t *testing.T) {
	d := Defaults()
	b, err := json.Marshal(&d)
	if err != nil || strings.Contains(string(b), "/Users/") {
		t.Fatalf("defaults = %s %v", b, err)
	}
	if len(d.Accounts) != 0 || len(d.Workspaces) != 0 || d.DefaultAccount != "" || d.CardsDir != "~/claude-deck/cards" || d.Jira.BaseURL != "" {
		t.Fatalf("defaults = %+v %+v %q %q", d.Accounts, d.Workspaces, d.DefaultAccount, d.CardsDir)
	}
}

func TestLoadSeedsReadableConfig(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil || strings.Contains(string(b), "\\u00") || !strings.Contains(string(b), ">= -14d") {
		t.Fatalf("seeded config = %s %v", b, err)
	}
}
