package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
}

type Workspace struct {
	ID             string `json:"id"`
	Path           string `json:"path"`
	BranchTemplate string `json:"branchTemplate"`
}

type Config struct {
	Port           int         `json:"port"`
	Jira           Jira        `json:"jira"`
	Accounts       []Account   `json:"accounts"`
	Workspaces     []Workspace `json:"workspaces"`
	CardsDir       string      `json:"cardsDir"`
	DefaultAccount string      `json:"defaultAccount"`
	Notify         bool        `json:"notify"`

	DataDir string `json:"-"`
}

func Defaults() Config {
	const ws = "/Users/ghn/Documents/GHN-projects/workspace/"
	const tmpl = "feature/<KEY>-<slug>"
	return Config{
		Port: 7777,
		Jira: Jira{
			BaseURL:         "https://giaohangnhanh.atlassian.net",
			KeychainService: "claude-deck-jira",
			JQL:             "assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC",
		},
		Accounts: []Account{
			{ID: "ghn", Label: "GHN", ConfigDir: "~/.claude-ghn"},
			{ID: "personal", Label: "Personal", ConfigDir: "~/.claude-personal"},
		},
		Workspaces: []Workspace{
			{ID: "aligno", Path: ws + "aligno-workspace", BranchTemplate: tmpl},
			{ID: "bee", Path: ws + "bee-workspace", BranchTemplate: tmpl},
			{ID: "candidate", Path: ws + "candidate-workspace", BranchTemplate: tmpl},
			{ID: "hrm", Path: ws + "hrm-workspace", BranchTemplate: tmpl},
		},
		CardsDir:       "/Users/ghn/Documents/GHN-projects/.cards",
		DefaultAccount: "ghn",
		Notify:         true,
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
		out, _ := json.MarshalIndent(cfg, "", "  ")
		if err := os.WriteFile(path, append(out, '\n'), 0o600); err != nil {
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
	return &cfg, nil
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
