package server

import (
	"context"
	"errors"
	"net/http"

	"claude-deck/internal/jira"
	"claude-deck/internal/keychain"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/auth", s.handleAuth)
	})
}

func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": jiraReason(err)})
		return
	}
	u, err := c.Myself(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": jiraReason(err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "email": u.EmailAddress, "displayName": u.DisplayName, "accountId": u.AccountID,
	})
}

// jiraReason maps credential and Jira errors to a short, token-free reason.
func jiraReason(err error) string {
	switch {
	case errors.Is(err, errNoJiraURL):
		return "no jira url"
	case errors.Is(err, keychain.ErrNotFound):
		return "no token"
	case errors.Is(err, jira.ErrUnauthorized):
		return "token rejected"
	case errors.Is(err, context.DeadlineExceeded):
		return "jira timeout"
	default:
		return err.Error()
	}
}

// writeJiraError answers a failed Jira-backed request with a status matching the cause.
func writeJiraError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if errors.Is(err, keychain.ErrNotFound) || errors.Is(err, jira.ErrUnauthorized) {
		status = http.StatusUnauthorized
	}
	var apiErr *jira.APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		status = http.StatusNotFound
	}
	writeError(w, status, jiraReason(err))
}
