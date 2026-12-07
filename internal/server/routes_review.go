package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"claude-deck/internal/config"
	"claude-deck/internal/isolation"
	"claude-deck/internal/review"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
	"claude-deck/internal/workspace"
)

const maxReviewMessage = 20 << 10

// sendMu keeps two review pastes from interleaving in one tmux buffer.
var sendMu sync.Mutex

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/cards/{key}/review", s.handleReview)
		mux.HandleFunc("POST /api/cards/{key}/review/send", s.handleReviewSend)
	})
}

// cardDirOf is the card's existing card dir, or "" when it has none.
func (s *Server) cardDirOf(card *store.Card) string {
	dir := card.CardDir
	if dir == "" && s.Config.CardsDir != "" {
		dir = isolation.CardDir(s.Config.CardsDir, card.Key)
	}
	if dir == "" || filepath.Base(dir) != card.Key {
		return ""
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return ""
	}
	return dir
}

// cardRepoDir is the repo's worktree in cardDir when there is one, else its real path; ok is false for a rel not in ws.
func cardRepoDir(ctx context.Context, ws config.Workspace, cardDir, rel string) (string, bool, error) {
	repos, err := workspace.Repos(ctx, ws.Path)
	if err != nil {
		return "", false, err
	}
	for _, r := range repos {
		if r.Rel != rel {
			continue
		}
		if cardDir != "" {
			wt := isolation.WorktreePath(cardDir, rel)
			if fi, err := os.Lstat(wt); err == nil && fi.IsDir() {
				if _, err := os.Lstat(filepath.Join(wt, ".git")); err == nil {
					return wt, true, nil
				}
			}
		}
		return r.RealPath, true, nil
	}
	return "", false, nil
}

func (s *Server) loadCard(w http.ResponseWriter, r *http.Request) (*store.Card, bool) {
	key, ok := cardKey(w, r)
	if !ok {
		return nil, false
	}
	card, err := s.Store.GetCard(r.Context(), key)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "card not found")
		return nil, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return nil, false
	}
	return card, true
}

func (s *Server) handleReview(w http.ResponseWriter, r *http.Request) {
	card, ok := s.loadCard(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	cs := card.Settings()
	resp := map[string]any{"key": card.Key, "summary": card.Summary, "repos": []review.Repo{}, "alive": false}
	if st, err := s.Tmux.State(ctx, tmux.SessionName(card.Key)); err == nil {
		resp["alive"] = st == tmux.Alive
	}
	scope := r.URL.Query().Get("scope")
	if scope == "" {
		scope = "branch"
	}
	if scope != "branch" && scope != "session" {
		writeError(w, http.StatusBadRequest, "scope must be branch or session")
		return
	}
	resp["scope"] = scope
	var since time.Time
	if scope == "session" {
		sess, err := s.Store.LatestSession(ctx, card.Key)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusInternalServerError, "store: "+err.Error())
			return
		}
		if sess != nil {
			since, _ = time.Parse(time.RFC3339, sess.StartedAt)
		}
		if since.IsZero() {
			resp["note"] = "No session yet"
			writeJSON(w, http.StatusOK, resp)
			return
		}
	}
	if store.IsChatKey(card.Key) {
		repos, err := s.chatReview(ctx, card, since)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(repos) == 0 {
			resp["note"] = "This chat has not edited files in a git repo"
		}
		resp["repos"] = repos
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if len(cs.Repos) == 0 {
		resp["note"] = "Pick repos in Compose to review changes"
		writeJSON(w, http.StatusOK, resp)
		return
	}
	ws, ok := s.workspace(cs.WorkspaceID)
	if !ok {
		writeError(w, http.StatusBadRequest, "save a workspace for the card first")
		return
	}
	branch := cs.Branch
	if branch == "" {
		branch = workspace.Branch(ws.BranchTemplate, card.Key, card.Summary)
	}
	base := cs.BaseBranch
	if base == "" {
		base = "master"
	}
	cardDir := s.cardDirOf(card)
	repos := make([]review.Repo, len(cs.Repos))
	var wg sync.WaitGroup
	for i, rel := range cs.Repos {
		dir, found, err := cardRepoDir(ctx, ws, cardDir, rel)
		switch {
		case err != nil:
			repos[i] = review.Repo{Rel: rel, Branch: branch, Commits: []review.Commit{}, Files: []review.File{}, Notes: []string{err.Error()}}
		case !found:
			repos[i] = review.Repo{Rel: rel, Branch: branch, Commits: []review.Commit{}, Files: []review.File{},
				Notes: []string{"Repo " + rel + " is not in workspace " + ws.ID}}
		default:
			wg.Add(1)
			go func() {
				defer wg.Done()
				repos[i] = review.Inspect(ctx, rel, dir, branch, base, since)
			}()
		}
	}
	wg.Wait()
	resp["repos"] = repos
	resp["cardDir"] = cardDir
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleReviewSend(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*maxReviewMessage)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	msg := strings.TrimSpace(body.Message)
	if msg == "" {
		writeError(w, http.StatusBadRequest, "message is empty")
		return
	}
	if len(msg) > maxReviewMessage {
		writeError(w, http.StatusRequestEntityTooLarge, "message larger than 20 KB")
		return
	}
	ctx := r.Context()
	name := tmux.SessionName(key)
	sendMu.Lock()
	defer sendMu.Unlock()
	st, err := s.Tmux.State(ctx, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if st != tmux.Alive {
		writeError(w, http.StatusConflict, "Start or resume the session to send comments")
		return
	}
	if err := s.Tmux.Paste(ctx, name, "deck-review", msg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sessionID := ""
	if sess, err := s.Store.LatestSession(ctx, key); err == nil && sess != nil {
		sessionID = sess.ID
	}
	if err := s.Store.InsertPrompt(ctx, key, sessionID, msg, "review"); err != nil {
		s.Log.Error("insert review prompt", "key", key, "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
