package server

import "net/http"

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/shutdown", s.handleShutdown)
	})
}

// handleShutdown answers before cancelling, so the caller sees 202; tmux sessions are separate processes and keep running.
func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if s.Shutdown == nil {
		writeError(w, http.StatusNotImplemented, "shutdown not available")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	s.Log.Info("shutdown requested over HTTP")
	s.Shutdown()
}
