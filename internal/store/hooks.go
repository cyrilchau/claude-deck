package store

import (
	"context"
	"database/sql"
	"errors"
)

const hookEventsKept = 500

// InsertHookEvent stores a raw hook payload and drops all but the newest rows.
func (s *Store) InsertHookEvent(ctx context.Context, sessionID, event, payload string) error {
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO hook_events (session_id, event, payload, received_at) VALUES (?, ?, ?, ?)`,
		sessionID, event, payload, now()); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM hook_events WHERE id <= (SELECT id FROM hook_events ORDER BY id DESC LIMIT 1 OFFSET ?)`, hookEventsKept)
	return err
}

func (s *Store) CountHookEvents(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM hook_events`).Scan(&n)
	return n, err
}

// LatestOpenSession returns the card's most recently active session that is not done, or nil.
func (s *Store) LatestOpenSession(ctx context.Context, key string) (*Session, error) {
	list, err := s.querySessions(ctx, sessionSelect+` WHERE s.card_key = ? AND s.status != 'done' ORDER BY `+activity+` LIMIT 1`, key)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// TouchSession stamps last_event_at without changing the status.
func (s *Store) TouchSession(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET last_event_at = ? WHERE id = ?`, now(), id)
	return err
}

// AddSessionAlias makes hook events for alias apply to session (claude --resume and /clear issue new ids).
func (s *Store) AddSessionAlias(ctx context.Context, alias, session string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO session_aliases (alias_id, session_id) VALUES (?, ?)
ON CONFLICT(alias_id) DO UPDATE SET session_id = excluded.session_id`, alias, session)
	return err
}

// SessionAliases lists the alias ids recorded for a session.
func (s *Store) SessionAliases(ctx context.Context, session string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT alias_id FROM session_aliases WHERE session_id = ?`, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SessionByAlias returns the session an alias id points to, or ErrNotFound.
func (s *Store) SessionByAlias(ctx context.Context, alias string) (*Session, error) {
	var id string
	err := s.DB.QueryRowContext(ctx, `SELECT session_id FROM session_aliases WHERE alias_id = ?`, alias).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetSession(ctx, id)
}
