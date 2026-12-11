package server

import (
	"context"
	"net/http"
	"sort"
	"strings"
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
	Key            string              `json:"key"`
	Summary        string              `json:"summary"`
	Type           string              `json:"type"`
	Priority       string              `json:"priority"`
	Status         string              `json:"status"`
	StatusCategory string              `json:"statusCategory"`
	URL            string              `json:"url"`
	Updated        string              `json:"updated"`
	Session        *store.SessionBadge `json:"session"`
	Mine           bool                `json:"mine"`
	Subtasks       []store.Subtask     `json:"subtasks"`
	Sprint         *jira.Sprint        `json:"sprint"`
}

type boardColumn struct {
	Name     string       `json:"name"`
	Category string       `json:"category"`
	Issues   []boardIssue `json:"issues"`
}

const (
	colTodo       = "Todo"
	colDeveloping = "Developing"
	colTesting    = "Testing"
	colDone       = "Done"
)

// boardColumns are the fixed columns in display order.
var boardColumns = []boardColumn{
	{Name: colTodo, Category: "new"},
	{Name: colDeveloping, Category: "indeterminate"},
	{Name: colTesting, Category: "indeterminate"},
	{Name: colDone, Category: "done"},
}

// columnOf maps a Jira status to its board column; "" drops the issue.
func columnOf(status, category string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "todo", "to do":
		return colTodo
	case "developing":
		return colDeveloping
	case "ready for test", "testing":
		return colTesting
	case "reviewing", "done", "live":
		return colDone
	case "cancelled", "canceled":
		return ""
	}
	switch category {
	case "new":
		return colTodo
	case "done":
		return colDone
	default:
		return colDeveloping
	}
}

func mirrorOf(c *jira.Client, is jira.Issue) store.CardMirror {
	f := is.Fields
	return store.CardMirror{
		Key: is.Key, Summary: f.Summary, Status: f.Status.Name, StatusCategory: f.Status.StatusCategory.Key,
		IssueType: f.IssueType.Name, Project: f.Project.Key, URL: c.BrowseURL(is.Key), UpdatedAt: f.Updated,
	}
}

// pickSprint returns the active sprint, else the earliest future one; closed-only means none.
func pickSprint(sprints []jira.Sprint) *jira.Sprint {
	var best *jira.Sprint
	for i := range sprints {
		sp := sprints[i]
		switch {
		case sp.State == "active":
			return &sp
		case sp.State == "future" && (best == nil || sp.ID < best.ID):
			best = &sp
		}
	}
	return best
}

type boardEntry struct {
	issue jira.Issue
	mine  bool // matched the board JQL itself, not only through a sub-task
	subs  []jira.Issue
}

// boardEntries keeps standard issues, rolls the user's sub-tasks up to their parents (fetching
// parents missing from the result) and drops epics.
func boardEntries(ctx context.Context, c *jira.Client, jql, sprintField string) ([]boardEntry, error) {
	found, err := c.Search(ctx, jql, "parent", sprintField)
	if err != nil {
		return nil, err
	}
	var order []string
	own := map[string]jira.Issue{}
	subs := map[string][]jira.Issue{}
	note := func(k string) {
		if _, ok := own[k]; !ok && subs[k] == nil {
			order = append(order, k)
		}
	}
	for _, is := range found {
		switch {
		case !jira.ValidKey(is.Key) || store.IsLocalKey(is.Key):
		case is.IsSubtask():
			if p := is.Fields.Parent; p != nil && jira.ValidKey(p.Key) && !store.IsLocalKey(p.Key) {
				note(p.Key)
				subs[p.Key] = append(subs[p.Key], is)
			}
		case is.Standard():
			note(is.Key)
			own[is.Key] = is
		}
	}
	var missing []string
	for _, k := range order {
		if _, ok := own[k]; !ok {
			missing = append(missing, k)
		}
	}
	parents := map[string]jira.Issue{}
	if len(missing) > 0 {
		got, err := c.Search(ctx, "key in ("+strings.Join(missing, ",")+")", "parent", sprintField)
		if err != nil {
			return nil, err
		}
		for _, is := range got {
			if store.IsLocalKey(is.Key) {
				continue
			}
			parents[is.Key] = is
		}
	}
	out := make([]boardEntry, 0, len(order))
	for _, k := range order {
		if is, ok := own[k]; ok {
			out = append(out, boardEntry{issue: is, mine: true, subs: subs[k]})
		} else if is, ok := parents[k]; ok && is.Standard() {
			out = append(out, boardEntry{issue: is, subs: subs[k]})
		}
	}
	return out, nil
}

// entrySprint uses the issue's own sprint, else the best one among its sub-tasks.
func entrySprint(e boardEntry, field string) *jira.Sprint {
	if sp := pickSprint(e.issue.Sprints(field)); sp != nil {
		return sp
	}
	var all []jira.Sprint
	for _, st := range e.subs {
		all = append(all, st.Sprints(field)...)
	}
	return pickSprint(all)
}

// sortedSprints lists active sprints first, then future ones by id.
func sortedSprints(m map[int]jira.Sprint) []jira.Sprint {
	out := make([]jira.Sprint, 0, len(m))
	for _, sp := range m {
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool {
		ai, aj := out[i].State == "active", out[j].State == "active"
		if ai != aj {
			return ai
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := s.Jira(ctx)
	if err != nil {
		writeJiraError(w, err)
		return
	}
	sf := c.SprintField(ctx)
	entries, err := boardEntries(ctx, c, s.Config.Jira.JQL, sf)
	if err != nil {
		writeJiraError(w, err)
		return
	}
	latest, err := s.Store.LatestSessions(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	columns := make([]*boardColumn, len(boardColumns))
	byName := map[string]*boardColumn{}
	for i, bc := range boardColumns {
		columns[i] = &boardColumn{Name: bc.Name, Category: bc.Category, Issues: []boardIssue{}}
		byName[bc.Name] = columns[i]
	}
	sprints := map[int]jira.Sprint{}
	for _, e := range entries {
		is := e.issue
		m := mirrorOf(c, is)
		if err := s.Store.UpsertCardMirror(ctx, m); err != nil {
			s.Log.Error("upsert card", "key", is.Key, "err", err)
		}
		subs := []store.Subtask{}
		for _, st := range e.subs {
			f := st.Fields
			subs = append(subs, store.Subtask{Key: st.Key, Summary: f.Summary, Status: f.Status.Name, StatusCategory: f.Status.StatusCategory.Key})
		}
		if err := s.Store.SetCardSubtasks(ctx, is.Key, subs); err != nil {
			s.Log.Error("card subtasks", "key", is.Key, "err", err)
		}
		col := byName[columnOf(m.Status, m.StatusCategory)]
		if col == nil {
			continue
		}
		sprint := entrySprint(e, sf)
		if sprint != nil {
			sprints[sprint.ID] = *sprint
		}
		prio := ""
		if is.Fields.Priority != nil {
			prio = is.Fields.Priority.Name
		}
		col.Issues = append(col.Issues, boardIssue{
			Key: is.Key, Summary: m.Summary, Type: m.IssueType, Priority: prio, Status: m.Status, StatusCategory: m.StatusCategory,
			URL: m.URL, Updated: m.UpdatedAt, Session: latest[is.Key].Badge(), Mine: e.mine, Subtasks: subs, Sprint: sprint,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"columns":   columns,
		"sprints":   sortedSprints(sprints),
		"fetchedAt": time.Now().UTC().Format(time.RFC3339),
	})
}
