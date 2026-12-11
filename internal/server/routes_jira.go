package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"claude-deck/internal/jira"
	"claude-deck/internal/store"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/jira/projects", s.handleProjects)
		mux.HandleFunc("GET /api/jira/projects/{key}/issuetypes", s.handleIssueTypes)
		mux.HandleFunc("POST /api/jira/issues", s.handleCreateIssue)
		mux.HandleFunc("GET /api/cards/{key}/transitions", s.handleTransitions)
		mux.HandleFunc("POST /api/cards/{key}/transitions", s.handleTransition)
		mux.HandleFunc("POST /api/cards/{key}/status", s.handleMoveCard)
	})
}

// writeJiraWriteError adds Jira's validation details so the UI can show them next to the form.
func writeJiraWriteError(w http.ResponseWriter, err error) {
	var ve *jira.ValidationError
	if errors.As(err, &ve) {
		fields := ve.Fields
		if fields == nil {
			fields = map[string]string{}
		}
		messages := ve.Messages
		if messages == nil {
			messages = []string{}
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": strings.TrimPrefix(ve.Error(), "jira: "), "errorMessages": messages, "errors": fields,
		})
		return
	}
	writeJiraError(w, err)
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	ps, err := c.Projects(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": ps})
}

func (s *Server) handleIssueTypes(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !jira.ValidProjectKey(key) {
		writeError(w, http.StatusBadRequest, "invalid project")
		return
	}
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	ts, err := c.IssueTypes(r.Context(), key)
	if err != nil {
		writeJiraError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"issueTypes": ts})
}

// refreshMirror re-reads one issue into the card mirror and tells clients about it.
func (s *Server) refreshMirror(ctx context.Context, c *jira.Client, key string) {
	is, err := c.Issue(ctx, key)
	if err != nil {
		s.Log.Warn("refresh card", "key", key, "err", err)
		return
	}
	if err := s.Store.UpsertCardMirror(ctx, mirrorOf(c, *is)); err != nil {
		s.Log.Error("upsert card", "key", key, "err", err)
	}
	s.publish("card", map[string]string{"key": key})
}

func (s *Server) handleCreateIssue(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Project     string `json:"project"`
		IssueTypeID string `json:"issueTypeId"`
		Summary     string `json:"summary"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	body.Summary = strings.TrimSpace(body.Summary)
	switch {
	case !jira.ValidProjectKey(body.Project):
		writeError(w, http.StatusBadRequest, "invalid project")
		return
	case !jira.ValidID(body.IssueTypeID):
		writeError(w, http.StatusBadRequest, "invalid issue type")
		return
	case body.Summary == "" || strings.ContainsAny(body.Summary, "\r\n") || len(body.Summary) > 255:
		writeError(w, http.StatusBadRequest, "summary is required, one line, at most 255 characters")
		return
	}
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	me, err := c.Myself(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	key, err := c.CreateIssue(r.Context(), jira.NewIssue{
		Project: body.Project, IssueTypeID: body.IssueTypeID, Summary: body.Summary,
		Description: body.Description, AssigneeID: me.AccountID,
	})
	if err != nil {
		writeJiraWriteError(w, err)
		return
	}
	s.Log.Info("created issue", "key", key)
	s.refreshMirror(r.Context(), c, key)
	writeJSON(w, http.StatusCreated, map[string]string{"key": key, "url": c.BrowseURL(key)})
}

// jiraCardKey is cardKey for routes that call Jira; local chat cards are refused.
func jiraCardKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key, ok := cardKey(w, r)
	if ok && store.IsLocalKey(key) {
		writeError(w, http.StatusBadRequest, key+" is a local chat, not a Jira issue")
		return "", false
	}
	return key, ok
}

func (s *Server) handleTransitions(w http.ResponseWriter, r *http.Request) {
	key, ok := jiraCardKey(w, r)
	if !ok {
		return
	}
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	ts, err := c.Transitions(r.Context(), key)
	if err != nil {
		writeJiraError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"transitions": ts})
}

func (s *Server) handleTransition(w http.ResponseWriter, r *http.Request) {
	key, ok := jiraCardKey(w, r)
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if !jira.ValidID(body.ID) {
		writeError(w, http.StatusBadRequest, "invalid transition")
		return
	}
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	if err := c.Transition(r.Context(), key, body.ID); err != nil {
		writeJiraWriteError(w, err)
		return
	}
	s.Log.Info("transitioned issue", "key", key, "transition", body.ID)
	s.refreshMirror(r.Context(), c, key)
	writeJSON(w, http.StatusOK, map[string]string{"key": key})
}

// moveTargets are the statuses a click moves a ticket to without a confirm dialog.
var moveTargets = []string{"Developing", "Ready for Test"}

type noTransitionError struct{ key, target string }

func (e noTransitionError) Error() string {
	return fmt.Sprintf("%s has no transition to %s", e.key, e.target)
}

// moveCard transitions key to the status named target (case-insensitive) and refreshes its mirror.
func (s *Server) moveCard(ctx context.Context, key, target string) error {
	c, err := s.Jira(ctx)
	if err != nil {
		return err
	}
	ts, err := c.Transitions(ctx, key)
	if err != nil {
		return err
	}
	for _, t := range ts {
		if !strings.EqualFold(t.To.Name, target) {
			continue
		}
		if err := c.Transition(ctx, key, t.ID); err != nil {
			return err
		}
		s.Log.Info("moved issue", "key", key, "to", t.To.Name)
		s.refreshMirror(ctx, c, key)
		return nil
	}
	return noTransitionError{key, target}
}

func (s *Server) handleMoveCard(w http.ResponseWriter, r *http.Request) {
	key, ok := jiraCardKey(w, r)
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	target := ""
	for _, t := range moveTargets {
		if strings.EqualFold(strings.TrimSpace(body.Status), t) {
			target = t
		}
	}
	if target == "" {
		writeError(w, http.StatusBadRequest, "status must be one of "+strings.Join(moveTargets, ", "))
		return
	}
	err := s.moveCard(r.Context(), key, target)
	var nt noTransitionError
	switch {
	case errors.As(err, &nt):
		writeError(w, http.StatusConflict, nt.Error())
	case err != nil:
		writeJiraWriteError(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]string{"key": key, "status": target})
	}
}
