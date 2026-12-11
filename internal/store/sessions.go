package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type CardSettings struct {
	AccountID   string   `json:"accountId"`
	WorkspaceID string   `json:"workspaceId"`
	BaseBranch  string   `json:"baseBranch"`
	Branch      string   `json:"branch"`
	Repos       []string `json:"repos"`
	ExtraInfo   string   `json:"extraInfo"`
	Isolate     bool     `json:"isolate"`
	// PermissionMode is claude's --permission-mode; empty leaves the account default.
	PermissionMode string `json:"permissionMode"`
	// Model is claude's --model alias; empty leaves the account default. Only a chat sets it, at creation.
	Model string `json:"model"`
	// Effort is claude's --effort level; empty leaves the account default. Only a chat sets it, at creation.
	Effort string `json:"effort"`
}

// Settings decodes the card's local settings.
func (c *Card) Settings() CardSettings {
	cs := CardSettings{AccountID: c.AccountID, WorkspaceID: c.WorkspaceID, BaseBranch: c.BaseBranch, Branch: c.Branch, ExtraInfo: c.ExtraInfo, Isolate: c.Isolate, PermissionMode: c.PermissionMode, Model: c.Model, Effort: c.Effort}
	if c.Repos != "" {
		json.Unmarshal([]byte(c.Repos), &cs.Repos)
	}
	if cs.Repos == nil {
		cs.Repos = []string{}
	}
	return cs
}

// SaveCardSettings stores local settings, creating the card row when Jira has not been mirrored yet.
func (s *Store) SaveCardSettings(ctx context.Context, key string, cs CardSettings) error {
	if cs.Repos == nil {
		cs.Repos = []string{}
	}
	repos, err := json.Marshal(cs.Repos)
	if err != nil {
		return err
	}
	t := now()
	_, err = s.DB.ExecContext(ctx, `
INSERT INTO cards (key, account_id, workspace_id, base_branch, branch, repos, extra_info, isolate, permission_mode, created_at, modified_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
  account_id = excluded.account_id, workspace_id = excluded.workspace_id, base_branch = excluded.base_branch,
  branch = excluded.branch, repos = excluded.repos, extra_info = excluded.extra_info, isolate = excluded.isolate,
  permission_mode = excluded.permission_mode, modified_at = excluded.modified_at`,
		key, cs.AccountID, cs.WorkspaceID, cs.BaseBranch, cs.Branch, string(repos), cs.ExtraInfo, cs.Isolate, cs.PermissionMode, t, t)
	return err
}

type Knowledge struct {
	ID        int64  `json:"id"`
	CardKey   string `json:"cardKey"`
	Kind      string `json:"kind"` // file | link
	Label     string `json:"label"`
	PathOrURL string `json:"pathOrUrl"`
	CreatedAt string `json:"createdAt"`
}

const knowledgeCols = `id, card_key, kind, COALESCE(label, ''), COALESCE(path_or_url, ''), COALESCE(created_at, '')`

func scanKnowledge(sc interface{ Scan(...any) error }) (Knowledge, error) {
	var k Knowledge
	err := sc.Scan(&k.ID, &k.CardKey, &k.Kind, &k.Label, &k.PathOrURL, &k.CreatedAt)
	return k, err
}

func (s *Store) ListKnowledge(ctx context.Context, key string) ([]Knowledge, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+knowledgeCols+` FROM knowledge WHERE card_key = ? ORDER BY id`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Knowledge{}
	for rows.Next() {
		k, err := scanKnowledge(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) GetKnowledge(ctx context.Context, id int64) (*Knowledge, error) {
	k, err := scanKnowledge(s.DB.QueryRowContext(ctx, `SELECT `+knowledgeCols+` FROM knowledge WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// PutKnowledgeFile records a copied file once per path.
func (s *Store) PutKnowledgeFile(ctx context.Context, key, label, path string) (*Knowledge, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM knowledge WHERE card_key = ? AND kind = 'file' AND path_or_url = ?`, key, path).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, err := s.DB.ExecContext(ctx, `INSERT INTO knowledge (card_key, kind, label, path_or_url, created_at) VALUES (?, 'file', ?, ?, ?)`,
			key, label, path, now())
		if err != nil {
			return nil, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	}
	return s.GetKnowledge(ctx, id)
}

func (s *Store) DeleteKnowledge(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM knowledge WHERE id = ?`, id)
	return err
}

type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// ReplaceLinks swaps all link entries of a card for links.
func (s *Store) ReplaceLinks(ctx context.Context, key string, links []Link) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM knowledge WHERE card_key = ? AND kind = 'link'`, key); err != nil {
		return err
	}
	t := now()
	for _, l := range links {
		if _, err := tx.ExecContext(ctx, `INSERT INTO knowledge (card_key, kind, label, path_or_url, created_at) VALUES (?, 'link', ?, ?, ?)`,
			key, l.Label, l.URL, t); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type Session struct {
	ID          string `json:"id"`
	CardKey     string `json:"cardKey"`
	Summary     string `json:"summary"` // from cards, read-only
	Kind        string `json:"kind"`    // chat | debug | ticket, from the card
	TmuxName    string `json:"tmuxName"`
	AccountID   string `json:"accountId"`
	WorkspaceID string `json:"workspaceId"`
	Cwd         string `json:"cwd"`
	Status      string `json:"status"` // starting | running | waiting | done
	Detail      string `json:"detail"`
	StartedAt   string `json:"startedAt"`
	LastEventAt string `json:"lastEventAt"`
	EndedAt     string `json:"endedAt"`
	ResumedFrom string `json:"resumedFrom"`
	// PermissionMode is the mode the session was last (re)started with; empty = account default.
	PermissionMode string `json:"permissionMode"`
	// PlanPending is true while Claude waits for approval of the plan it last submitted.
	PlanPending bool `json:"planPending"`
	HasPlan     bool `json:"hasPlan"`
	// DebugService and DebugEnv come from a debug card.
	DebugService string `json:"debugService,omitempty"`
	DebugEnv     string `json:"debugEnv,omitempty"`
}

// SessionBadge is the per-card summary shown on the board.
type SessionBadge struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	Detail         string `json:"detail"`
	StartedAt      string `json:"startedAt"`
	AccountID      string `json:"accountId"`
	WorkspaceID    string `json:"workspaceId"`
	PermissionMode string `json:"permissionMode"`
	PlanPending    bool   `json:"planPending"`
	HasPlan        bool   `json:"hasPlan"`
}

func (s *Session) Badge() *SessionBadge {
	if s == nil {
		return nil
	}
	return &SessionBadge{ID: s.ID, Status: s.Status, Detail: s.Detail, StartedAt: s.StartedAt, AccountID: s.AccountID, WorkspaceID: s.WorkspaceID,
		PermissionMode: s.PermissionMode, PlanPending: s.PlanPending, HasPlan: s.HasPlan}
}

const sessionSelect = `
SELECT s.id, COALESCE(s.card_key, ''), COALESCE(c.summary, ''), COALESCE(s.tmux_name, ''), COALESCE(s.account_id, ''),
       COALESCE(s.workspace_id, ''), COALESCE(s.cwd, ''), COALESCE(s.status, ''), COALESCE(s.status_detail, ''),
       COALESCE(s.started_at, ''), COALESCE(s.last_event_at, ''), COALESCE(s.ended_at, ''), COALESCE(s.resumed_from, ''), COALESCE(s.permission_mode, ''),
       CASE WHEN c.project = 'LOCAL' AND c.key LIKE 'DEBUG-%' THEN 'debug' WHEN c.project = 'LOCAL' THEN 'chat' ELSE 'ticket' END,
       s.plan_pending != 0, s.plan != '', COALESCE(c.debug_service, ''), COALESCE(c.debug_env, '')

FROM sessions s LEFT JOIN cards c ON c.key = s.card_key`

// activity orders a card's sessions so a resumed older session counts as its latest.
const activity = `COALESCE(s.last_event_at, s.started_at) DESC, s.rowid DESC`

func scanSession(sc interface{ Scan(...any) error }) (Session, error) {
	var x Session
	err := sc.Scan(&x.ID, &x.CardKey, &x.Summary, &x.TmuxName, &x.AccountID, &x.WorkspaceID, &x.Cwd,
		&x.Status, &x.Detail, &x.StartedAt, &x.LastEventAt, &x.EndedAt, &x.ResumedFrom, &x.PermissionMode, &x.Kind,
		&x.PlanPending, &x.HasPlan, &x.DebugService, &x.DebugEnv)
	return x, err
}

func (s *Store) querySessions(ctx context.Context, q string, args ...any) ([]Session, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) InsertSession(ctx context.Context, x Session) error {
	if x.StartedAt == "" {
		x.StartedAt = now()
	}
	_, err := s.DB.ExecContext(ctx, `
INSERT INTO sessions (id, card_key, tmux_name, account_id, workspace_id, cwd, status, status_detail, started_at, last_event_at, resumed_from, permission_mode)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?)`,
		x.ID, x.CardKey, x.TmuxName, x.AccountID, x.WorkspaceID, x.Cwd, x.Status, x.Detail, x.StartedAt, x.StartedAt, x.ResumedFrom, x.PermissionMode)
	return err
}

func (s *Store) GetSession(ctx context.Context, id string) (*Session, error) {
	x, err := scanSession(s.DB.QueryRowContext(ctx, sessionSelect+` WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &x, nil
}

// SetSessionStatus records a status change; done also stamps ended_at.
func (s *Store) SetSessionStatus(ctx context.Context, id, status, detail string) error {
	t := now()
	_, err := s.DB.ExecContext(ctx, `
UPDATE sessions SET status = ?, status_detail = ?, last_event_at = ?,
  ended_at = CASE WHEN ? = 'done' THEN COALESCE(ended_at, ?) ELSE NULL END,
  plan_pending = CASE WHEN ? = 'done' THEN 0 ELSE plan_pending END
WHERE id = ?`, status, detail, t, status, t, status, id)
	return err
}

// MarkResumed restarts a session row for `claude --resume`.
func (s *Store) MarkResumed(ctx context.Context, id, tmuxName, permissionMode string) error {
	_, err := s.DB.ExecContext(ctx, `
UPDATE sessions SET status = 'starting', status_detail = '', tmux_name = ?, last_event_at = ?, ended_at = NULL, resumed_from = id,
  permission_mode = ?, plan_pending = 0
WHERE id = ?`, tmuxName, now(), permissionMode, id)
	return err
}

// CloseCardSessions marks every open session of a card done.
func (s *Store) CloseCardSessions(ctx context.Context, key string) error {
	t := now()
	_, err := s.DB.ExecContext(ctx, `
UPDATE sessions SET status = 'done', last_event_at = ?, ended_at = COALESCE(ended_at, ?), plan_pending = 0
WHERE card_key = ? AND status != 'done'`, t, t, key)
	return err
}

func (s *Store) ListSessions(ctx context.Context) ([]Session, error) {
	return s.querySessions(ctx, sessionSelect+` ORDER BY s.started_at DESC, s.rowid DESC`)
}

func (s *Store) CardSessions(ctx context.Context, key string) ([]Session, error) {
	return s.querySessions(ctx, sessionSelect+` WHERE s.card_key = ? ORDER BY s.started_at DESC, s.rowid DESC`, key)
}

func (s *Store) OpenSessions(ctx context.Context) ([]Session, error) {
	return s.querySessions(ctx, sessionSelect+` WHERE s.status != 'done'`)
}

// LatestSessions returns each card's most recently active session, keyed by card.
func (s *Store) LatestSessions(ctx context.Context) (map[string]*Session, error) {
	list, err := s.querySessions(ctx, sessionSelect+` WHERE s.rowid = (
  SELECT s2.rowid FROM sessions s2 WHERE s2.card_key = s.card_key
  ORDER BY COALESCE(s2.last_event_at, s2.started_at) DESC, s2.rowid DESC LIMIT 1)`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*Session, len(list))
	for i := range list {
		out[list[i].CardKey] = &list[i]
	}
	return out, nil
}

func (s *Store) LatestSession(ctx context.Context, key string) (*Session, error) {
	list, err := s.querySessions(ctx, sessionSelect+` WHERE s.card_key = ? ORDER BY `+activity+` LIMIT 1`, key)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (s *Store) InsertPrompt(ctx context.Context, key, sessionID, prompt, command string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO prompts (card_key, session_id, prompt, command, created_at) VALUES (?, ?, ?, ?, ?)`,
		key, sessionID, prompt, command, now())
	return err
}

// SetSessionPlan stores the plan Claude submitted for approval and marks it pending.
func (s *Store) SetSessionPlan(ctx context.Context, id, plan string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET plan = ?, plan_at = ?, plan_pending = 1 WHERE id = ?`, plan, now(), id)
	return err
}

// DeleteCardSessions removes a card's sessions with their aliases, hook events and prompts; the card stays.
func (s *Store) DeleteCardSessions(ctx context.Context, key string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM hook_events WHERE session_id IN (
  SELECT id FROM sessions WHERE card_key = ?1
  UNION SELECT alias_id FROM session_aliases WHERE session_id IN (SELECT id FROM sessions WHERE card_key = ?1))`,
		`DELETE FROM session_aliases WHERE session_id IN (SELECT id FROM sessions WHERE card_key = ?1)`,
		`DELETE FROM sessions WHERE card_key = ?1`,
		`DELETE FROM prompts WHERE card_key = ?1`,
	} {
		if _, err := tx.ExecContext(ctx, q, key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetSessionMode records the permission mode Claude reports in its hooks.
func (s *Store) SetSessionMode(ctx context.Context, id, mode string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET permission_mode = ? WHERE id = ?`, mode, id)
	return err
}

// ClearPlanPending records that the plan approval was answered.
func (s *Store) ClearPlanPending(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET plan_pending = 0 WHERE id = ?`, id)
	return err
}

// SessionPlan returns the session's last submitted plan and when it arrived.
func (s *Store) SessionPlan(ctx context.Context, id string) (plan, at string, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT plan, plan_at FROM sessions WHERE id = ?`, id).Scan(&plan, &at)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return plan, at, err
}
