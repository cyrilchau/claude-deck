package server

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"claude-deck/internal/composer"
	"claude-deck/internal/hooks"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/sessions", s.handleSessions)
		mux.HandleFunc("GET /api/sessions/{id}/tail", s.handleTail)
		mux.HandleFunc("POST /api/sessions/{id}/resume", s.handleResume)
		mux.HandleFunc("POST /api/sessions/{id}/stop", s.handleStop)
		mux.HandleFunc("POST /api/sessions/{id}/end", s.handleEnd)
		mux.HandleFunc("DELETE /api/cards/{key}/sessions", s.handleDeleteSessions)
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

// handleTail returns the last messages of the session's conversation; started is false when it never had one.
func (s *Server) handleTail(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.sessionByPath(w, r)
	if !ok {
		return
	}
	acct, ok := s.account(sess.AccountID)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown account "+sess.AccountID)
		return
	}
	path, err := s.sessionTranscript(r.Context(), sess, acct)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	response := struct {
		Started  bool          `json:"started"`
		Messages []tailMessage `json:"messages"`
	}{Messages: []tailMessage{}}
	if path != "" {
		if response.Messages, err = readTail(path, tailMessages); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		response.Started = true
	}
	writeJSON(w, http.StatusOK, response)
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
	// Only a transcript we can see is missing blocks the resume; an unreadable dir lets claude decide.
	if path, err := s.sessionTranscript(ctx, sess, acct); err != nil {
		s.Log.Warn("find transcript", "id", sess.ID, "err", err)
	} else if path == "" {
		writeError(w, http.StatusConflict, errNoConversation)
		return
	}
	cwd := sess.Cwd
	if cwd == "" {
		cwd = ws.Path
	}
	// The card's current mode wins, so switching mode and resuming takes effect.
	mode := ""
	if card, err := s.Store.GetCard(ctx, sess.CardKey); err == nil {
		mode = card.PermissionMode
	} else if !errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	argv := composer.ResumeArgs(sess.ID, ws.Path, mode)
	if store.IsChatKey(sess.CardKey) && sess.Summary != "" && !unnamedChat(sess.CardKey, sess.WorkspaceID, sess.Summary) {
		argv = append(argv, "-n", sess.Summary)
	}
	launchMu.Lock()
	defer launchMu.Unlock()
	if status, err := s.ensureCwd(ctx, sess, cwd); err != nil {
		writeError(w, status, err.Error())
		return
	}
	name, status, err := s.launch(ctx, sess.CardKey, sess.ID+"-resume", acct, cwd, argv, false)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	if err := s.Store.MarkResumed(ctx, sess.ID, name, mode); err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	if err := s.Store.InsertPrompt(ctx, sess.CardKey, sess.ID, "", composer.DisplayCommand(acct.ConfigDir, argv)); err != nil {
		s.Log.Error("insert prompt", "key", sess.CardKey, "err", err)
	}
	s.watchStart(sess.ID, name)
	s.respondSession(w, r, sess.ID)
}

// ensureCwd rebuilds a cleaned-up card dir from the card's saved settings before a resume; the caller holds launchMu.
func (s *Server) ensureCwd(ctx context.Context, sess *store.Session, cwd string) (int, error) {
	if _, err := os.Stat(cwd); !errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	gone := "working directory " + cwd + " no longer exists"
	if s.Config.CardsDir == "" || !under(cwd, s.Config.CardsDir) {
		return http.StatusConflict, errors.New(gone)
	}
	c, err := s.compose(ctx, sess.CardKey, sess.ID)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	if c.iso == nil || c.cardDir != cwd || c.ws.ID != sess.WorkspaceID {
		return http.StatusConflict, errors.New(gone + " and the card's saved settings no longer isolate it there; start a new session with Execute")
	}
	if status, err := s.prepareCard(ctx, sess.CardKey, *c.iso); err != nil {
		if status == http.StatusInternalServerError {
			return status, err
		}
		return http.StatusConflict, errors.New(gone + " and could not be rebuilt: " + err.Error())
	}
	if _, err := os.Stat(cwd); err != nil {
		return http.StatusConflict, errors.New(gone + " and could not be rebuilt")
	}
	return 0, nil
}

// under reports whether p lies inside root (both cleaned, neither needs to exist).
func under(p, root string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// startGrace is how long after a launch a dead pane counts as an immediate exit.
const startGrace = time.Second

// watchStart marks the session done when its pane dies within startGrace (bad cwd, broken claude install).
func (s *Server) watchStart(id, name string) {
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), startGrace+10*time.Second)
		defer cancel()
		deadline := time.Now().Add(startGrace)
		for {
			st, err := s.Tmux.State(ctx, name)
			if err != nil {
				return
			}
			if st != tmux.Alive {
				break
			}
			if time.Now().After(deadline) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		launchMu.Lock()
		defer launchMu.Unlock()
		sess, err := s.Store.GetSession(ctx, id)
		if err != nil || sess.Status == "done" || sess.TmuxName != name {
			return
		}
		if st, err := s.Tmux.State(ctx, name); err != nil || st == tmux.Alive {
			return
		}
		s.closeSession(ctx, sess, "exited immediately")
	}()
}

// closeSession marks the session done and publishes it.
func (s *Server) closeSession(ctx context.Context, sess *store.Session, detail string) {
	if err := s.Store.SetSessionStatus(ctx, sess.ID, "done", detail); err != nil {
		s.Log.Error("close session", "id", sess.ID, "err", err)
		return
	}
	if updated, err := s.Store.GetSession(ctx, sess.ID); err == nil {
		s.publish("session", updated)
	}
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

// endWait is how long End session gives claude to exit after /exit before killing tmux.
var endWait = 5 * time.Second

// handleEnd types /exit so claude closes cleanly; only at an idle prompt, since a dialog would take the text.
func (s *Server) handleEnd(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()
	launchMu.Lock()
	defer launchMu.Unlock()
	sendMu.Lock()
	defer sendMu.Unlock()
	sess, ok := s.sessionByPath(w, r)
	if !ok {
		return
	}
	if sess.Status != "waiting" || sess.Detail != hooks.TurnDetail || sess.TmuxName == "" {
		writeError(w, http.StatusConflict, "Claude is busy or asking something; use Stop")
		return
	}
	st, err := s.Tmux.State(ctx, sess.TmuxName)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if st != tmux.Alive {
		writeError(w, http.StatusConflict, "The session is not running")
		return
	}
	if err := s.Tmux.Paste(ctx, sess.TmuxName, "deck-end", "/exit"); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for deadline := time.Now().Add(endWait); ; {
		if st, err := s.Tmux.State(ctx, sess.TmuxName); err != nil || st != tmux.Alive {
			break
		}
		if time.Now().After(deadline) {
			if err := s.Tmux.Kill(ctx, sess.TmuxName); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			break
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return
		}
	}
	s.closeSession(ctx, sess, "")
	s.respondSession(w, r, id)
}

// handleDeleteSessions drops a ticket card's sessions from the deck, stopping a live one; transcripts stay.
func (s *Server) handleDeleteSessions(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	if store.IsChatKey(key) {
		writeError(w, http.StatusBadRequest, "delete the chat instead")
		return
	}
	ctx := r.Context()
	launchMu.Lock()
	defer launchMu.Unlock()
	name := tmux.SessionName(key)
	st, err := s.Tmux.State(ctx, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if st != tmux.Missing {
		if err := s.Tmux.Kill(ctx, name); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := s.Store.DeleteCardSessions(ctx, key); err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	s.publish("card", map[string]string{"key": key})
	w.WriteHeader(http.StatusNoContent)
}

// Reconcile marks open sessions done when their tmux session is gone or its pane has exited.
func (s *Server) Reconcile(ctx context.Context) error {
	launchMu.Lock()
	defer launchMu.Unlock()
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
		if updated, err := s.Store.GetSession(ctx, sess.ID); err == nil {
			s.publish("session", updated)
		}
		s.Log.Info("reconciled session", "id", sess.ID, "card", sess.CardKey, "tmux", st)
	}
	return nil
}
