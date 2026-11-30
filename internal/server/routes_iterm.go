package server

import (
	"net/http"
	"regexp"

	"claude-deck/internal/jira"
	"claude-deck/internal/launchd"
	"claude-deck/internal/tmux"
)

// itermRunner is swapped by tests to capture the osascript invocation.
var itermRunner launchd.ScriptRunner = launchd.ExecScriptRunner

var socketName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/cards/{key}/open-iterm", s.handleOpenITerm)
	})
}

func (s *Server) handleOpenITerm(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !jira.ValidKey(key) {
		writeError(w, http.StatusBadRequest, "invalid key")
		return
	}
	ctx := r.Context()
	name := tmux.SessionName(key)
	st, err := s.Tmux.State(ctx, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if st == tmux.Missing {
		writeError(w, http.StatusNotFound, "no tmux session "+name)
		return
	}
	// iTerm splits the command on spaces, so the socket name must be a single plain word.
	tmuxCmd := s.Tmux.Path()
	if sock := s.Tmux.Socket; sock != "" {
		if !socketName.MatchString(sock) {
			writeError(w, http.StatusInternalServerError, "unsupported tmux socket name")
			return
		}
		tmuxCmd += " -L " + sock
	}
	// Web viewers pin the window size; let the iTerm client drive it until a web terminal is focused again.
	if err := s.Tmux.FollowLatest(ctx, name); err != nil {
		s.Log.Warn("window-size latest", "key", key, "err", err)
	}
	if err := launchd.OpenITerm(ctx, itermRunner, tmuxCmd, name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
