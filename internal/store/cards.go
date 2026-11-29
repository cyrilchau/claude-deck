package store

import (
	"context"
	"database/sql"
	"errors"
)

var ErrNotFound = errors.New("not found")

// CardMirror is the Jira-owned part of a card, refreshed on every board load.
type CardMirror struct {
	Key, Summary, Status, StatusCategory, IssueType, Project, URL, UpdatedAt string
}

type Card struct {
	Key            string `json:"key"`
	Summary        string `json:"summary"`
	Status         string `json:"status"`
	StatusCategory string `json:"statusCategory"`
	IssueType      string `json:"issueType"`
	Project        string `json:"project"`
	URL            string `json:"url"`
	UpdatedAt      string `json:"updatedAt"`
	AccountID      string `json:"accountId"`
	WorkspaceID    string `json:"workspaceId"`
	BaseBranch     string `json:"baseBranch"`
	Branch         string `json:"branch"`
	Repos          string `json:"repos"`
	ExtraInfo      string `json:"extraInfo"`
	CardDir        string `json:"cardDir"`
	CreatedAt      string `json:"createdAt"`
	ModifiedAt     string `json:"modifiedAt"`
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

func (s *Store) GetCard(ctx context.Context, key string) (*Card, error) {
	var c Card
	var ns [17]sql.NullString
	err := s.DB.QueryRowContext(ctx, `
SELECT key, summary, status, status_category, issue_type, project, url, updated_at,
       account_id, workspace_id, base_branch, branch, repos, extra_info, card_dir, created_at, modified_at
FROM cards WHERE key = ?`, key).Scan(
		&ns[0], &ns[1], &ns[2], &ns[3], &ns[4], &ns[5], &ns[6], &ns[7],
		&ns[8], &ns[9], &ns[10], &ns[11], &ns[12], &ns[13], &ns[14], &ns[15], &ns[16])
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
	return &c, nil
}
