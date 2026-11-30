package server

import (
	"context"
	"net/http"

	"claude-deck/internal/config"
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

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	list := s.Config.WorkspaceList()
	wss := make([]workspaceView, 0, len(list))
	for _, ws := range list {
		wss = append(wss, viewWorkspace(r.Context(), ws))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts":       s.Config.AccountList(),
		"workspaces":     wss,
		"defaultAccount": s.Config.DefaultAccount,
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
