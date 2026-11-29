package server

import (
	"context"
	"errors"
	"net/http"

	"claude-deck/internal/composer"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/sessions", s.handleSessions)
		mux.HandleFunc("POST /api/sessions/{id}/resume", s.handleResume)
		mux.HandleFunc("POST /api/sessions/{id}/stop", s.handleStop)
	})
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListSessions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": list})
}

func (s *Server) sessionByPath(w http.ResponseWriter, r *http.Request) (*store.Session, bool) {
	sess, err := s.Store.GetSession(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "session not found")
		return nil, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return nil, false
	}
	return sess, true
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.sessionByPath(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	acct, ok := s.account(sess.AccountID)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown account "+sess.AccountID)
		return
	}
	ws, ok := s.workspace(sess.WorkspaceID)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown workspace "+sess.WorkspaceID)
		return
	}
	cwd := sess.Cwd
	if cwd == "" {
		cwd = ws.Path
	}
	argv := composer.ResumeArgs(sess.ID, cwd, ws.Path)
	launchMu.Lock()
	defer launchMu.Unlock()
	name, status, err := s.launch(ctx, sess.CardKey, sess.ID+"-resume", acct, cwd, argv)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	if err := s.Store.MarkResumed(ctx, sess.ID, name); err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	if err := s.Store.InsertPrompt(ctx, sess.CardKey, sess.ID, "", composer.DisplayCommand(acct.ConfigDir, argv)); err != nil {
		s.Log.Error("insert prompt", "key", sess.CardKey, "err", err)
	}
	s.respondSession(w, r, sess.ID)
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.sessionByPath(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	launchMu.Lock()
	defer launchMu.Unlock()
	// A done session no longer owns the card's tmux session, which may belong to a newer one.
	if sess.Status != "done" && sess.TmuxName != "" {
		if err := s.Tmux.Kill(ctx, sess.TmuxName); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := s.Store.SetSessionStatus(ctx, sess.ID, "done", sess.Detail); err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	s.respondSession(w, r, sess.ID)
}

// Reconcile marks open sessions done when their tmux session is gone or its pane has exited.
func (s *Server) Reconcile(ctx context.Context) error {
	open, err := s.Store.OpenSessions(ctx)
	if err != nil {
		return err
	}
	for _, sess := range open {
		st := tmux.Missing
		if sess.TmuxName != "" {
			if st, err = s.Tmux.State(ctx, sess.TmuxName); err != nil {
				return err
			}
		}
		if st == tmux.Alive {
			continue
		}
		if err := s.Store.SetSessionStatus(ctx, sess.ID, "done", sess.Detail); err != nil {
			return err
		}
		s.Log.Info("reconciled session", "id", sess.ID, "card", sess.CardKey, "tmux", st)
	}
	return nil
}
