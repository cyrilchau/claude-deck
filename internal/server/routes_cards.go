package server

import (
	"net/http"

	"claude-deck/internal/jira"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/cards/{key}", s.handleCard)
	})
}

func (s *Server) handleCard(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !jira.ValidKey(key) {
		writeError(w, http.StatusBadRequest, "invalid key")
		return
	}
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	is, err := c.Issue(r.Context(), key)
	if err != nil {
		writeJiraError(w, err)
		return
	}
	m := mirrorOf(c, *is)
	if err := s.Store.UpsertCardMirror(r.Context(), m); err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	card, err := s.Store.GetCard(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	sessions, err := s.Store.CardSessions(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	latest, err := s.Store.LatestSession(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	knowledge, err := s.Store.ListKnowledge(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issue": map[string]any{
			"key": is.Key, "summary": m.Summary, "status": m.Status, "statusCategory": m.StatusCategory, "type": m.IssueType,
			"url": m.URL, "description": jira.ADFToText(is.Fields.Description), "subtasks": card.Subtasks,
		},
		"card":      card,
		"settings":  card.Settings(),
		"session":   latest.Badge(),
		"sessions":  sessions,
		"knowledge": knowledge,
	})
}
