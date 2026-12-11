package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"

	"claude-deck/internal/config"
	"claude-deck/internal/hooks"
	"claude-deck/internal/workspace"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/config", s.handleConfig)
	})
}

type workspaceView struct {
	ID             string           `json:"id"`
	Path           string           `json:"path"`
	BranchTemplate string           `json:"branchTemplate"`
	Repos          []workspace.Repo `json:"repos"`
	Error          string           `json:"error,omitempty"`
}

type accountView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Email string `json:"email,omitempty"`
	// Hooks is false until the dir's settings.json carries the deck's hooks, without which its sessions never leave "starting".
	Hooks bool `json:"hooks"`
}

func viewAccount(a config.Account, home string) accountView {
	b, _ := os.ReadFile(filepath.Join(a.Dir(home), "settings.json"))
	return accountView{ID: a.ID, Label: a.Label, Email: a.Email, Hooks: hooks.Installed(b)}
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	list := s.Config.WorkspaceList()
	wss := make([]workspaceView, 0, len(list))
	for _, ws := range list {
		wss = append(wss, viewWorkspace(r.Context(), ws))
	}
	accts := s.Config.AccountList()
	views := make([]accountView, 0, len(accts))
	for _, a := range accts {
		views = append(views, viewAccount(a, s.Config.Home))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts":       views,
		"workspaces":     wss,
		"defaultAccount": s.Config.DefaultAccount,
		"debug":          s.debugView(),
	})
}

func viewWorkspace(ctx context.Context, ws config.Workspace) workspaceView {
	v := workspaceView{ID: ws.ID, Path: ws.Path, BranchTemplate: ws.BranchTemplate, Repos: []workspace.Repo{}}
	if repos, err := workspace.Repos(ctx, ws.Path); err != nil {
		v.Error = err.Error()
	} else {
		v.Repos = repos
	}
	return v
}

func (s *Server) account(id string) (config.Account, bool) { return s.Config.FindAccount(id) }

func (s *Server) workspace(id string) (config.Workspace, bool) { return s.Config.FindWorkspace(id) }
