package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

// LocalProject marks cards that exist only in the deck (chats); they never reach Jira.
const LocalProject = "LOCAL"

const chatPrefix = "CHAT-"

// IsChatKey reports whether key names a local chat card.
func IsChatKey(key string) bool { return strings.HasPrefix(key, chatPrefix) }

// CreateChatCard allocates the next CHAT-<n> key (never reused) and inserts its local card.
func (s *Store) CreateChatCard(ctx context.Context, name func(n int) string, cs CardSettings) (*Card, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var key string
	var n int
	for {
		if err := tx.QueryRowContext(ctx, `INSERT INTO counters (name, value) VALUES ('chat', 1)
ON CONFLICT(name) DO UPDATE SET value = value + 1 RETURNING value`).Scan(&n); err != nil {
			return nil, err
		}
		key = chatPrefix + strconv.Itoa(n)
		var x int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM cards WHERE key = ?`, key).Scan(&x)
		if err == sql.ErrNoRows {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	t := now()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO cards (key, summary, status, status_category, issue_type, project, url, updated_at,
  account_id, workspace_id, base_branch, branch, repos, extra_info, isolate, permission_mode, model, effort, created_at, modified_at)
VALUES (?, ?, 'Chat', 'indeterminate', 'Chat', ?, '', ?, ?, ?, '', '', '[]', ?, 0, ?, ?, ?, ?, ?)`,
		key, name(n), LocalProject, t, cs.AccountID, cs.WorkspaceID, cs.ExtraInfo, cs.PermissionMode, cs.Model, cs.Effort, t, t); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetCard(ctx, key)
}

// RenameCard changes a local card's summary.
func (s *Store) RenameCard(ctx context.Context, key, summary string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE cards SET summary = ?, modified_at = ? WHERE key = ? AND project = ?`,
		summary, now(), key, LocalProject)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteLocalCard removes a local card with its sessions, aliases, prompts and knowledge rows.
func (s *Store) DeleteLocalCard(ctx context.Context, key string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var x int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM cards WHERE key = ? AND project = ?`, key, LocalProject).Scan(&x); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	for _, q := range []string{
		`DELETE FROM session_aliases WHERE session_id IN (SELECT id FROM sessions WHERE card_key = ?)`,
		`DELETE FROM sessions WHERE card_key = ?`,
		`DELETE FROM prompts WHERE card_key = ?`,
		`DELETE FROM knowledge WHERE card_key = ?`,
		`DELETE FROM cards WHERE key = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, key); err != nil {
			return err
		}
	}
	return tx.Commit()
}
