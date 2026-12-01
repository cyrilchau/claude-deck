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

// loginEmail reads the Claude login stored in a config dir; ok is false when the dir holds no login.
func loginEmail(dir string) (email string, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, ".claude.json"))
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
		email, ok := loginEmail(dir)
		if !ok {
			continue
		}
		out = append(out, Account{ID: name, Label: name, ConfigDir: dir, Email: email})
		ids[name] = true
	}
	return out
}
