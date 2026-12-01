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
	writeConfigDir(t, filepath.Join(home, ".claude-ghn"), login("g@x.test"))
	writeConfigDir(t, filepath.Join(home, ".claude-taken"), login("t@x.test"))
	writeConfigDir(t, filepath.Join(home, ".claude-a b"), login("s@x.test"))
	writeConfigDir(t, filepath.Join(home, ".claude"), login("hub@x.test"))
	if err := os.WriteFile(filepath.Join(home, ".claude-c"), []byte(login("c@x.test")), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "elsewhere")
	writeConfigDir(t, other, login("o@x.test"))
	c := &Config{Home: home, DefaultAccount: "ghn", Accounts: []Account{
		{ID: "ghn", Label: "GHN", ConfigDir: filepath.Join(home, ".claude-ghn")},
		{ID: "taken", Label: "Taken", ConfigDir: other},
	}}

	var got []string
	for _, a := range c.AccountList() {
		got = append(got, a.ID+"|"+a.Label+"|"+a.Email)
	}
	want := []string{"ghn|GHN|g@x.test", "taken|Taken|o@x.test", "a|a|a@x.test"}
	if !slices.Equal(got, want) {
		t.Fatalf("accounts = %v, want %v", got, want)
	}
	if a, ok := c.FindAccount("a"); !ok || a.ConfigDir != filepath.Join(home, ".claude-a") {
		t.Fatalf("FindAccount(a) = %+v %v", a, ok)
	}
	if a, ok := c.FindAccount(""); !ok || a.ID != "ghn" {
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
