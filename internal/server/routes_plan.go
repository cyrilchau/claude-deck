package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/cards/{key}/plan", s.handlePlan)
		mux.HandleFunc("POST /api/cards/{key}/plan/feedback", s.handlePlanFeedback)
	})
}

// PlanEscapeSettle is the pause between closing the plan approval dialog and pasting the feedback.
var PlanEscapeSettle = 300 * time.Millisecond

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	sess, err := s.Store.LatestSession(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	if sess == nil || !sess.HasPlan {
		writeError(w, http.StatusNotFound, "no plan for "+key)
		return
	}
	plan, at, err := s.Store.SessionPlan(r.Context(), sess.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionId": sess.ID, "plan": plan, "at": at, "pending": sess.PlanPending && sess.Status == "waiting",
		"summary": sess.Summary, "kind": sess.Kind,
	})
}

// handlePlanFeedback closes the approval dialog with Escape (Claude keeps planning) and sends the comments as the next prompt.
func (s *Server) handlePlanFeedback(w http.ResponseWriter, r *http.Request) {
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
	sendMu.Lock()
	defer sendMu.Unlock()
	sess, err := s.Store.LatestSession(ctx, key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	// Escape while Claude works would interrupt it, so only send while the approval dialog is up.
	if sess == nil || !sess.PlanPending || sess.Status != "waiting" {
		writeError(w, http.StatusConflict, "No plan is waiting for approval")
		return
	}
	name := tmux.SessionName(key)
	st, err := s.Tmux.State(ctx, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if st != tmux.Alive {
		writeError(w, http.StatusConflict, "The session is not running")
		return
	}
	if err := s.Tmux.SendKey(ctx, name, "Escape"); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	select {
	case <-time.After(PlanEscapeSettle):
	case <-ctx.Done():
		return
	}
	if err := s.Tmux.Paste(ctx, name, "deck-plan", msg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.Store.ClearPlanPending(ctx, sess.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		s.Log.Error("clear plan", "key", key, "err", err)
	}
	if err := s.Store.InsertPrompt(ctx, key, sess.ID, msg, "plan"); err != nil {
		s.Log.Error("insert plan prompt", "key", key, "err", err)
	}
	if updated, err := s.Store.GetSession(ctx, sess.ID); err == nil {
		s.publish("session", updated)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
