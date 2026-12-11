package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrNotFound = errors.New("not found")

// CardMirror is the Jira-owned part of a card, refreshed on every board load.
type CardMirror struct {
	Key, Summary, Status, StatusCategory, IssueType, Project, URL, UpdatedAt string
}

// Subtask is one of the user's own sub-tasks rolled up onto its parent card.
type Subtask struct {
	Key            string `json:"key"`
	Summary        string `json:"summary"`
	Status         string `json:"status"`
	StatusCategory string `json:"statusCategory"`
}

type Card struct {
	Key            string    `json:"key"`
	Summary        string    `json:"summary"`
	Status         string    `json:"status"`
	StatusCategory string    `json:"statusCategory"`
	IssueType      string    `json:"issueType"`
	Project        string    `json:"project"`
	URL            string    `json:"url"`
	UpdatedAt      string    `json:"updatedAt"`
	AccountID      string    `json:"accountId"`
	WorkspaceID    string    `json:"workspaceId"`
	BaseBranch     string    `json:"baseBranch"`
	Branch         string    `json:"branch"`
	Repos          string    `json:"repos"`
	ExtraInfo      string    `json:"extraInfo"`
	CardDir        string    `json:"cardDir"`
	Isolate        bool      `json:"isolate"`
	PermissionMode string    `json:"permissionMode"`
	Model          string    `json:"model"`
	Effort         string    `json:"effort"`
	Subtasks       []Subtask `json:"subtasks"`
	DebugService   string    `json:"debugService,omitempty"`
	DebugEnv       string    `json:"debugEnv,omitempty"`
	CreatedAt      string    `json:"createdAt"`
	ModifiedAt     string    `json:"modifiedAt"`
}

// UpsertCardMirror inserts or refreshes the Jira fields, leaving local card settings untouched.
func (s *Store) UpsertCardMirror(ctx context.Context, m CardMirror) error {
	t := now()
	_, err := s.DB.ExecContext(ctx, `
INSERT INTO cards (key, summary, status, status_category, issue_type, project, url, updated_at, created_at, modified_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
  summary = excluded.summary, status = excluded.status, status_category = excluded.status_category,
  issue_type = excluded.issue_type, project = excluded.project, url = excluded.url,
  updated_at = excluded.updated_at, modified_at = excluded.modified_at`,
		m.Key, m.Summary, m.Status, m.StatusCategory, m.IssueType, m.Project, m.URL, m.UpdatedAt, t, t)
	return err
}

// SetCardSubtasks replaces the card's rolled-up sub-task list.
func (s *Store) SetCardSubtasks(ctx context.Context, key string, subs []Subtask) error {
	if subs == nil {
		subs = []Subtask{}
	}
	b, err := json.Marshal(subs)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE cards SET subtasks = ? WHERE key = ?`, string(b), key)
	return err
}

func (s *Store) GetCard(ctx context.Context, key string) (*Card, error) {
	var c Card
	var ns [17]sql.NullString
	var subs string
	err := s.DB.QueryRowContext(ctx, `
SELECT key, summary, status, status_category, issue_type, project, url, updated_at,
       account_id, workspace_id, base_branch, branch, repos, extra_info, card_dir, created_at, modified_at, isolate, subtasks, permission_mode, model, effort,
       debug_service, debug_env
FROM cards WHERE key = ?`, key).Scan(
		&ns[0], &ns[1], &ns[2], &ns[3], &ns[4], &ns[5], &ns[6], &ns[7],
		&ns[8], &ns[9], &ns[10], &ns[11], &ns[12], &ns[13], &ns[14], &ns[15], &ns[16], &c.Isolate, &subs, &c.PermissionMode, &c.Model, &c.Effort,
		&c.DebugService, &c.DebugEnv)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	dst := []*string{&c.Key, &c.Summary, &c.Status, &c.StatusCategory, &c.IssueType, &c.Project, &c.URL, &c.UpdatedAt,
		&c.AccountID, &c.WorkspaceID, &c.BaseBranch, &c.Branch, &c.Repos, &c.ExtraInfo, &c.CardDir, &c.CreatedAt, &c.ModifiedAt}
	for i, p := range dst {
		*p = ns[i].String
	}
	if json.Unmarshal([]byte(subs), &c.Subtasks) != nil || c.Subtasks == nil {
		c.Subtasks = []Subtask{}
	}
	return &c, nil
}

// SetCardDir records (or, with "", clears) the card's isolation dir.
func (s *Store) SetCardDir(ctx context.Context, key, dir string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE cards SET card_dir = NULLIF(?, ''), modified_at = ? WHERE key = ?`, dir, now(), key)
	return err
}

// CardDirs maps every card that has an isolation dir to that dir.
func (s *Store) CardDirs(ctx context.Context) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT key, card_dir FROM cards WHERE COALESCE(card_dir, '') != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, d string
		if err := rows.Scan(&k, &d); err != nil {
			return nil, err
		}
		out[k] = d
	}
	return out, rows.Err()
}
