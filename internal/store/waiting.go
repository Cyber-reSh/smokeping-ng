package store

import (
	"context"
	"time"
)

// WaitingMessage is a notification that has not reached its channel yet.
type WaitingMessage struct {
	ID        int64
	ChannelID int64
	Kind      string
	Title     string
	Body      string
	CreatedAt time.Time
	Tries     int       // attempts that failed
	NextAt    time.Time // the earliest time of the next attempt
}

const waitingColumns = "id, channel_id, kind, title, body, created_at, tries, next_at"

func scanWaiting(row rowScanner) (WaitingMessage, error) {
	var m WaitingMessage
	var created, next int64
	if err := row.Scan(&m.ID, &m.ChannelID, &m.Kind, &m.Title, &m.Body, &created, &m.Tries, &next); err != nil {
		return WaitingMessage{}, err
	}
	m.CreatedAt, m.NextAt = time.UnixMilli(created).UTC(), time.UnixMilli(next).UTC()
	return m, nil
}

func (s *Store) queryWaiting(ctx context.Context, query string, args ...any) ([]WaitingMessage, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WaitingMessage
	for rows.Next() {
		m, err := scanWaiting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// AddWaiting keeps a message for a channel until it is delivered. Its first attempt is due at once.
func (s *Store) AddWaiting(ctx context.Context, channelID int64, kind, title, body string, at time.Time) (WaitingMessage, error) {
	ms := at.UTC().UnixMilli()
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO notification_waiting (channel_id, kind, title, body, created_at, next_at) VALUES (?, ?, ?, ?, ?, ?)",
		channelID, kind, title, body, ms, ms)
	if err != nil {
		return WaitingMessage{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return WaitingMessage{}, err
	}
	return WaitingMessage{ID: id, ChannelID: channelID, Kind: kind, Title: title, Body: body,
		CreatedAt: time.UnixMilli(ms).UTC(), NextAt: time.UnixMilli(ms).UTC()}, nil
}

// WaitingFor returns the waiting messages of a channel, oldest first.
func (s *Store) WaitingFor(ctx context.Context, channelID int64) ([]WaitingMessage, error) {
	return s.queryWaiting(ctx, "SELECT "+waitingColumns+" FROM notification_waiting WHERE channel_id = ? ORDER BY id", channelID)
}

// WaitingChannels returns the channels that have waiting messages.
func (s *Store) WaitingChannels(ctx context.Context) ([]int64, error) {
	counts, err := s.CountWaiting(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	return ids, nil
}

// CountWaiting returns how many messages wait per channel. Channels without one are left out.
func (s *Store) CountWaiting(ctx context.Context) (map[int64]int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT channel_id, COUNT(*) FROM notification_waiting GROUP BY channel_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// DeferWaiting counts a failed attempt and sets the time of the next one.
func (s *Store) DeferWaiting(ctx context.Context, id int64, next time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE notification_waiting SET tries = tries + 1, next_at = ? WHERE id = ?", next.UTC().UnixMilli(), id)
	return err
}

// DeleteWaiting removes a message that was delivered.
func (s *Store) DeleteWaiting(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM notification_waiting WHERE id = ?", id)
	return err
}

// DeleteWaitingOf removes every waiting message of a channel and returns how many there were.
func (s *Store) DeleteWaitingOf(ctx context.Context, channelID int64) (int, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM notification_waiting WHERE channel_id = ?", channelID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ExpireWaiting removes the messages that were created before the given time and returns them.
func (s *Store) ExpireWaiting(ctx context.Context, before time.Time) ([]WaitingMessage, error) {
	return s.queryWaiting(ctx, "DELETE FROM notification_waiting WHERE created_at < ? RETURNING "+waitingColumns, before.UTC().UnixMilli())
}
