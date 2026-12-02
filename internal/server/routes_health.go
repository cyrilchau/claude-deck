package server

import (
	"net/http"
	"path/filepath"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/health", s.handleHealth)
	})
}

type tmuxHostView struct {
	Running   bool `json:"running"`
	Documents bool `json:"documents"` // the server's panes can read ~/Documents
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"ok": true, "version": s.Version}
	if s.Tmux.HostApp != "" {
		var v tmuxHostView
		if v.Running = s.Tmux.ServerPID(r.Context()) != 0; v.Running {
			v.Documents = s.Tmux.Probe(r.Context(), filepath.Join(s.Config.Home, "Documents")) == nil
		}
		out["tmuxHost"] = v
	}
	writeJSON(w, http.StatusOK, out)
}
