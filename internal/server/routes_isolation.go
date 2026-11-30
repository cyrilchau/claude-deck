package server

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"claude-deck/internal/isolation"
	"claude-deck/internal/jira"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

// autoCleanEvery limits the Done-status lookup for a card that left the board.
const autoCleanEvery = 10 * time.Minute

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/cards/{key}/worktrees", s.handleWorktrees)
		mux.HandleFunc("POST /api/cards/{key}/cleanup", s.handleCleanup)
	})
}

// prepareCard builds the card's worktrees before a launch; the caller holds launchMu.
func (s *Server) prepareCard(ctx context.Context, key string, sp isolation.Spec) (int, error) {
	st, err := s.Tmux.State(ctx, tmux.SessionName(key))
	if err != nil {
		return http.StatusInternalServerError, err
	}
	if st == tmux.Alive {
		return http.StatusConflict, errors.New("a session is already running for " + key)
	}
	// A dropped request must not kill git halfway through a worktree add.
	dir, err := isolation.Prepare(context.WithoutCancel(ctx), sp)
	if dir != "" {
		if serr := s.Store.SetCardDir(ctx, key, dir); serr != nil {
			return http.StatusInternalServerError, serr
		}
	}
	if err != nil {
		return http.StatusUnprocessableEntity, errors.New("worktrees: " + err.Error())
	}
	return 0, nil
}

func (s *Server) handleWorktrees(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	card, err := s.Store.GetCard(r.Context(), key)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "card not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	list := []isolation.Worktree{}
	if card.CardDir != "" {
		if list, err = isolation.List(r.Context(), card.CardDir); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"cardDir": card.CardDir, "worktrees": list})
}

func (s *Server) handleCleanup(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	rep, status, err := s.cleanupCard(r.Context(), key)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// cleanupCard removes the card's clean, pushed worktrees, refusing while its session is alive.
func (s *Server) cleanupCard(ctx context.Context, key string) (isolation.Report, int, error) {
	rep := isolation.Report{Results: []isolation.Result{}}
	launchMu.Lock()
	defer launchMu.Unlock()
	card, err := s.Store.GetCard(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		return rep, http.StatusNotFound, errors.New("card not found")
	}
	if err != nil {
		return rep, http.StatusInternalServerError, err
	}
	if card.CardDir == "" {
		rep.CardDirRemoved = true
		return rep, 0, nil
	}
	if !filepath.IsAbs(card.CardDir) || filepath.Base(card.CardDir) != key {
		return rep, http.StatusInternalServerError, errors.New("unexpected card dir " + card.CardDir)
	}
	st, err := s.Tmux.State(ctx, tmux.SessionName(key))
	if err != nil {
		return rep, http.StatusInternalServerError, err
	}
	if st == tmux.Alive {
		return rep, http.StatusConflict, errors.New("stop the session for " + key + " before cleaning up")
	}
	if rep, err = isolation.Cleanup(context.WithoutCancel(ctx), card.CardDir); err != nil {
		return rep, http.StatusInternalServerError, err
	}
	if rep.CardDirRemoved {
		if err := s.Store.SetCardDir(ctx, key, ""); err != nil {
			return rep, http.StatusInternalServerError, err
		}
	}
	return rep, 0, nil
}

// autoCleanup checks, in the background, whether cards with worktrees that left the board are Done, and cleans those up.
func (s *Server) autoCleanup(ctx context.Context, c *jira.Client, onBoard map[string]bool) {
	dirs, err := s.Store.CardDirs(ctx)
	if err != nil {
		s.Log.Error("auto-cleanup: card dirs", "err", err)
		return
	}
	var due []string
	s.autoMu.Lock()
	if s.autoChecked == nil {
		s.autoChecked = map[string]time.Time{}
	}
	for key := range dirs {
		if onBoard[key] || !jira.ValidKey(key) {
			continue
		}
		if t, ok := s.autoChecked[key]; ok && time.Since(t) < autoCleanEvery {
			continue
		}
		s.autoChecked[key] = time.Now()
		due = append(due, key)
	}
	s.autoMu.Unlock()
	if len(due) == 0 {
		return
	}
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		for _, key := range due {
			is, err := c.Issue(ctx, key)
			if err != nil {
				s.Log.Warn("auto-cleanup: issue", "key", key, "err", err)
				continue
			}
			if err := s.Store.UpsertCardMirror(ctx, mirrorOf(c, *is)); err != nil {
				s.Log.Error("auto-cleanup: upsert card", "key", key, "err", err)
			}
			if is.Fields.Status.StatusCategory.Key != "done" {
				continue
			}
			rep, _, err := s.cleanupCard(ctx, key)
			if err != nil {
				s.Log.Warn("auto-cleanup", "key", key, "err", err)
				continue
			}
			for _, res := range rep.Results {
				s.Log.Info("auto-cleanup worktree", "key", key, "rel", res.Rel, "removed", res.Removed, "reason", res.Reason)
			}
			s.Log.Info("auto-cleanup", "key", key, "cardDirRemoved", rep.CardDirRemoved, "kept", rep.Kept)
		}
	}()
}
