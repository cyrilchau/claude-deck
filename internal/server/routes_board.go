package server

import (
	"net/http"
	"sort"
	"time"

	"claude-deck/internal/jira"
	"claude-deck/internal/store"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/board", s.handleBoard)
	})
}

type boardIssue struct {
	Key      string              `json:"key"`
	Summary  string              `json:"summary"`
	Type     string              `json:"type"`
	Priority string              `json:"priority"`
	URL      string              `json:"url"`
	Updated  string              `json:"updated"`
	Session  *store.SessionBadge `json:"session"`
}

type boardColumn struct {
	Name     string       `json:"name"`
	Category string       `json:"category"`
	Issues   []boardIssue `json:"issues"`
}

func categoryRank(key string) int {
	switch key {
	case "new":
		return 0
	case "indeterminate":
		return 1
	default:
		return 2
	}
}

func mirrorOf(c *jira.Client, is jira.Issue) store.CardMirror {
	f := is.Fields
	return store.CardMirror{
		Key: is.Key, Summary: f.Summary, Status: f.Status.Name, StatusCategory: f.Status.StatusCategory.Key,
		IssueType: f.IssueType.Name, Project: f.Project.Key, URL: c.BrowseURL(is.Key), UpdatedAt: f.Updated,
	}
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	issues, err := c.Search(r.Context(), s.Config.Jira.JQL)
	if err != nil {
		writeJiraError(w, err)
		return
	}
	latest, err := s.Store.LatestSessions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	columns := []*boardColumn{}
	byName := map[string]*boardColumn{}
	onBoard := map[string]bool{}
	for _, is := range issues {
		if !jira.ValidKey(is.Key) {
			continue
		}
		onBoard[is.Key] = true
		m := mirrorOf(c, is)
		if err := s.Store.UpsertCardMirror(r.Context(), m); err != nil {
			s.Log.Error("upsert card", "key", is.Key, "err", err)
		}
		col := byName[m.Status]
		if col == nil {
			col = &boardColumn{Name: m.Status, Category: m.StatusCategory, Issues: []boardIssue{}}
			byName[m.Status] = col
			columns = append(columns, col)
		}
		prio := ""
		if is.Fields.Priority != nil {
			prio = is.Fields.Priority.Name
		}
		col.Issues = append(col.Issues, boardIssue{
			Key: is.Key, Summary: m.Summary, Type: m.IssueType, Priority: prio, URL: m.URL, Updated: m.UpdatedAt,
			Session: latest[is.Key].Badge(),
		})
	}
	s.autoCleanup(r.Context(), c, onBoard)
	sort.SliceStable(columns, func(i, j int) bool {
		return categoryRank(columns[i].Category) < categoryRank(columns[j].Category)
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"columns":   columns,
		"fetchedAt": time.Now().UTC().Format(time.RFC3339),
	})
}
