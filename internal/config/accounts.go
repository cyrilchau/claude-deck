package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// accountName is the part after ".claude-" that a discovered account takes as its id and label.
var accountName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)

// DefaultAccountID names ~/.claude, offered only when no other account exists.
const DefaultAccountID = "default"

// Dir is the account's Claude config dir; an empty ConfigDir is ~/.claude, run without CLAUDE_CONFIG_DIR.
func (a Account) Dir(home string) string {
	if a.ConfigDir != "" {
		return a.ConfigDir
	}
	return filepath.Join(home, ".claude")
}

// loginFile is where Claude keeps the account's login: ~/.claude.json for ~/.claude, else inside the dir.
func (a Account) loginFile(home string) string {
	if a.ConfigDir == "" {
		return filepath.Join(home, ".claude.json")
	}
	return filepath.Join(a.ConfigDir, ".claude.json")
}

// accounts lists configured then discovered accounts, or ~/.claude alone when there are none; the caller holds mu.
func (c *Config) accounts() []Account {
	out := append(append([]Account{}, c.Accounts...), c.discovered()...)
	if len(out) == 0 && c.Home != "" {
		out = append(out, Account{ID: DefaultAccountID, Label: "Default"})
	}
	return out
}

// loginEmail reads the Claude login in a .claude.json file; ok is false when it holds no login.
func loginEmail(file string) (email string, ok bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	var c struct {
		OauthAccount *struct {
			EmailAddress string `json:"emailAddress"`
		} `json:"oauthAccount"`
	}
	if json.Unmarshal(b, &c) != nil || c.OauthAccount == nil {
		return "", false
	}
	return c.OauthAccount.EmailAddress, true
}

// discovered lists logged-in <Home>/.claude-<name> dirs that config.json does not name; the caller holds mu.
func (c *Config) discovered() []Account {
	if c.Home == "" {
		return nil
	}
	entries, err := os.ReadDir(c.Home)
	if err != nil {
		return nil
	}
	ids := map[string]bool{}
	dirs := map[string]bool{}
	for _, a := range c.Accounts {
		ids[a.ID] = true
		dirs[filepath.Clean(a.ConfigDir)] = true
	}
	var out []Account
	for _, e := range entries {
		name, ok := strings.CutPrefix(e.Name(), ".claude-")
		dir := filepath.Join(c.Home, e.Name())
		if !ok || !accountName.MatchString(name) || ids[name] || dirs[dir] {
			continue
		}
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			continue
		}
		email, ok := loginEmail(filepath.Join(dir, ".claude.json"))
		if !ok {
			continue
		}
		out = append(out, Account{ID: name, Label: name, ConfigDir: dir, Email: email})
		ids[name] = true
	}
	return out
}

// HasPlugin reports whether the account's Claude has installed plugin name from any marketplace.
func (a Account) HasPlugin(home, name string) bool {
	b, err := os.ReadFile(filepath.Join(a.Dir(home), "plugins", "installed_plugins.json"))
	if err != nil {
		return false
	}
	var reg struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if json.Unmarshal(b, &reg) != nil {
		return false
	}
	for k := range reg.Plugins {
		if strings.HasPrefix(k, name+"@") {
			return true
		}
	}
	return false
}

// UseSavvyFlow reports whether ticket prompts for a start with the savvy-flow skill.
func (c *Config) UseSavvyFlow(a Account) bool {
	if c.SavvyFlow != nil {
		return *c.SavvyFlow
	}
	return a.HasPlugin(c.Home, "savvy-flow")
}
