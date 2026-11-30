package store

import "context"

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
