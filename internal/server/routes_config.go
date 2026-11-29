package server

import (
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
	wss := make([]workspaceView, 0, len(s.Config.Workspaces))
	for _, ws := range s.Config.Workspaces {
		v := workspaceView{ID: ws.ID, Path: ws.Path, BranchTemplate: ws.BranchTemplate, Repos: []workspace.Repo{}}
		if repos, err := workspace.Repos(r.Context(), ws.Path); err != nil {
			v.Error = err.Error()
		} else {
			v.Repos = repos
		}
		wss = append(wss, v)
	}
	accounts := s.Config.Accounts
	if accounts == nil {
		accounts = []config.Account{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts":       accounts,
		"workspaces":     wss,
		"defaultAccount": s.Config.DefaultAccount,
	})
}

func (s *Server) account(id string) (config.Account, bool) {
	if id == "" {
		id = s.Config.DefaultAccount
	}
	for _, a := range s.Config.Accounts {
		if a.ID == id {
			return a, true
		}
	}
	return config.Account{}, false
}

func (s *Server) workspace(id string) (config.Workspace, bool) {
	for _, ws := range s.Config.Workspaces {
		if ws.ID == id && id != "" {
			return ws, true
		}
	}
	return config.Workspace{}, false
}
