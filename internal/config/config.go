package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Jira struct {
	BaseURL         string `json:"baseUrl"`
	KeychainService string `json:"keychainService"`
	JQL             string `json:"jql"`
}

type Account struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	ConfigDir string `json:"configDir"`
	Email     string `json:"-"` // read from the dir's login, never saved
}

type Workspace struct {
	ID             string `json:"id"`
	Path           string `json:"path"`
	BranchTemplate string `json:"branchTemplate"`
}

// DebugService maps a service picked for a debug session to its cluster and default workspace.
type DebugService struct {
	ID        string `json:"id"`
	Cluster   string `json:"cluster"`
	Workspace string `json:"workspace"`
}

// Debug configures debug sessions; no services means debug mode is off.
type Debug struct {
	EnvFile  string         `json:"envFile"`
	Skill    string         `json:"skill"`
	Services []DebugService `json:"services"`
}

type Config struct {
	Port           int         `json:"port"`
	Jira           Jira        `json:"jira"`
	Accounts       []Account   `json:"accounts"`
	Workspaces     []Workspace `json:"workspaces"`
	CardsDir       string      `json:"cardsDir"`
	DefaultAccount string      `json:"defaultAccount"`
	Notify         bool        `json:"notify"`
	// SavvyFlow forces the /savvy-flow prefix on (true) or off (false); unset follows whether the account has the plugin.
	SavvyFlow *bool `json:"savvyFlow,omitempty"`
	Debug     Debug `json:"debug"`

	DataDir string `json:"-"`
	// Home is scanned for logged-in .claude-<name> account dirs; empty disables discovery.
	Home string `json:"-"`

	// mu guards Workspaces, which the UI can change while handlers read them.
	mu sync.RWMutex
}

// Defaults seed a new config.json; accounts are discovered and workspaces are added from the sidebar.
func Defaults() Config {
	return Config{
		Port: 7777,
		Jira: Jira{
			BaseURL:         "",
			KeychainService: "claude-deck-jira",
			JQL:             "assignee = currentUser() AND (statusCategory != Done OR (status in (Done, Live) AND updated >= -14d)) ORDER BY updated DESC",
		},
		Accounts:   []Account{},
		Workspaces: []Workspace{},
		CardsDir:   "~/claude-deck/cards",
		Notify:     true,
		Debug:      Debug{EnvFile: "", Skill: "", Services: []DebugService{}},
	}
}

// DataDir honours CLAUDE_DECK_DATA_DIR so tests never touch the real data dir.
func DataDir() (string, error) {
	if d := os.Getenv("CLAUDE_DECK_DATA_DIR"); d != "" {
		return ExpandHome(d), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Application Support", "claude-deck"), nil
}

// Load reads <dataDir>/config.json, seeding it with Defaults when missing.
func Load(dataDir string) (*Config, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "config.json")
	cfg := Defaults()
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Unescaped, so the JQL's ">=" stays readable for hand edits.
		var out bytes.Buffer
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(&cfg); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	cfg.DataDir = dataDir
	cfg.CardsDir = ExpandHome(cfg.CardsDir)
	for i := range cfg.Accounts {
		cfg.Accounts[i].ConfigDir = ExpandHome(cfg.Accounts[i].ConfigDir)
	}
	for i := range cfg.Workspaces {
		cfg.Workspaces[i].Path = ExpandHome(cfg.Workspaces[i].Path)
	}
	cfg.Jira.BaseURL = strings.TrimRight(cfg.Jira.BaseURL, "/")
	if cfg.Debug.EnvFile == "" {
		cfg.Debug.EnvFile = filepath.Join(dataDir, "debug.env")
	}
	cfg.Debug.EnvFile = ExpandHome(cfg.Debug.EnvFile)
	return &cfg, nil
}

// FindDebugService looks up a configured debug service by id.
func (c *Config) FindDebugService(id string) (DebugService, bool) {
	for _, s := range c.Debug.Services {
		if s.ID == id && id != "" {
			return s, true
		}
	}
	return DebugService{}, false
}

// DebugClusters lists the distinct clusters of the configured debug services, in config order.
func (c *Config) DebugClusters() []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range c.Debug.Services {
		if s.Cluster != "" && !seen[s.Cluster] {
			seen[s.Cluster] = true
			out = append(out, s.Cluster)
		}
	}
	return out
}

func (c *Config) DBPath() string { return filepath.Join(c.DataDir, "deck.db") }

func ExpandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	return filepath.Join(home, strings.TrimPrefix(p, "~"))
}

// WorkspaceList returns a copy of the configured workspaces.
func (c *Config) WorkspaceList() []Workspace {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]Workspace{}, c.Workspaces...)
}

func (c *Config) FindWorkspace(id string) (Workspace, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, ws := range c.Workspaces {
		if ws.ID == id && id != "" {
			return ws, true
		}
	}
	return Workspace{}, false
}

// AccountList returns the configured accounts, then the discovered ones, each with its login email.
func (c *Config) AccountList() []Account {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := c.accounts()
	for i := range out {
		out[i].Email, _ = loginEmail(out[i].loginFile(c.Home))
	}
	return out
}

// FindAccount looks up id; an empty id means DefaultAccount, or the first account when that is empty too.
func (c *Config) FindAccount(id string) (Account, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if id == "" {
		id = c.DefaultAccount
	}
	for _, a := range c.accounts() {
		if id == "" || a.ID == id {
			return a, true
		}
	}
	return Account{}, false
}

// UpdateWorkspaces replaces the workspace list with fn's result and saves it; on any error nothing changes.
func (c *Config) UpdateWorkspaces(fn func([]Workspace) ([]Workspace, error)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next, err := fn(append([]Workspace{}, c.Workspaces...))
	if err != nil {
		return err
	}
	prev := c.Workspaces
	c.Workspaces = next
	if err := c.save(); err != nil {
		c.Workspaces = prev
		return err
	}
	return nil
}

// Save writes the live workspaces into <DataDir>/config.json atomically, keeping every other key as on disk.
func (c *Config) Save() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.save()
}

func (c *Config) save() error {
	if c.DataDir == "" {
		return errors.New("config has no data dir")
	}
	path := filepath.Join(c.DataDir, "config.json")
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		b, err = json.Marshal(c)
	}
	if err != nil {
		return err
	}
	keys, vals, err := objectFields(b)
	if err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	wss := c.Workspaces
	if wss == nil {
		wss = []Workspace{}
	}
	var raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(wss); err != nil {
		return err
	}
	if _, ok := vals["workspaces"]; !ok {
		keys = append(keys, "workspaces")
	}
	vals["workspaces"] = bytes.TrimSpace(raw.Bytes())
	var flat bytes.Buffer
	flat.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			flat.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		flat.Write(kb)
		flat.WriteByte(':')
		flat.Write(vals[k])
	}
	flat.WriteByte('}')
	var out bytes.Buffer
	if err := json.Indent(&out, flat.Bytes(), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	return writeAtomic(path, out.Bytes())
}

// objectFields splits a JSON object into its keys, in file order, and raw values.
func objectFields(b []byte) ([]string, map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, nil, errors.New("config is not a JSON object")
	}
	var keys []string
	vals := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		if _, dup := vals[k]; !dup {
			keys = append(keys, k)
		}
		vals[k] = v
	}
	return keys, vals, nil
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
