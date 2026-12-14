package store

import (
	"context"
	"database/sql"
	"time"
)

// Channel is a notification channel. URLSealed is the encrypted service address; the store never looks inside it.
type Channel struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Scheme    string     `json:"scheme"`
	URLSealed string     `json:"-"`
	Enabled   bool       `json:"enabled"`
	SendEnded bool       `json:"sendEnded"`
	CreatedAt time.Time  `json:"createdAt"`
	LastAt    *time.Time `json:"lastAt"`
	LastOK    *bool      `json:"lastOk"`
	LastError string     `json:"lastError"`
}

const channelColumns = "id, name, scheme, url_sealed, enabled, send_ended, created_at, last_at, last_ok, last_error"

func scanChannel(row rowScanner) (Channel, error) {
	var c Channel
	var enabled, sendEnded int
	var created int64
	var lastAt, lastOK sql.NullInt64
	if err := row.Scan(&c.ID, &c.Name, &c.Scheme, &c.URLSealed, &enabled, &sendEnded, &created, &lastAt, &lastOK, &c.LastError); err != nil {
		return Channel{}, err
	}
	c.Enabled, c.SendEnded = enabled != 0, sendEnded != 0
	c.CreatedAt = time.UnixMilli(created).UTC()
	if lastAt.Valid {
		t := time.UnixMilli(lastAt.Int64).UTC()
		c.LastAt = &t
	}
	if lastOK.Valid {
		ok := lastOK.Int64 != 0
		c.LastOK = &ok
	}
	return c, nil
}

// CreateChannel saves a new channel.
func (s *Store) CreateChannel(ctx context.Context, c Channel) (Channel, error) {
	name, err := cleanName(c.Name)
	if err != nil {
		return Channel{}, err
	}
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO notification_channels (name, scheme, url_sealed, enabled, send_ended, created_at) VALUES (?, ?, ?, ?, ?, ?)",
		name, c.Scheme, c.URLSealed, boolInt(c.Enabled), boolInt(c.SendEnded), time.Now().UTC().UnixMilli())
	if err != nil {
		return Channel{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Channel{}, err
	}
	return s.GetChannel(ctx, id)
}

// UpdateChannel replaces the values of a channel. The result of the latest delivery stays.
func (s *Store) UpdateChannel(ctx context.Context, c Channel) error {
	name, err := cleanName(c.Name)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE notification_channels SET name = ?, scheme = ?, url_sealed = ?, enabled = ?, send_ended = ? WHERE id = ?",
		name, c.Scheme, c.URLSealed, boolInt(c.Enabled), boolInt(c.SendEnded), c.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("notification channel", c.ID)
	}
	return nil
}

// DeleteChannel removes a channel.
func (s *Store) DeleteChannel(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM notification_channels WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("notification channel", id)
	}
	return nil
}

// GetChannel returns one channel.
func (s *Store) GetChannel(ctx context.Context, id int64) (Channel, error) {
	c, err := scanChannel(s.db.QueryRowContext(ctx, "SELECT "+channelColumns+" FROM notification_channels WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return Channel{}, notFound("notification channel", id)
	}
	return c, err
}

// ListChannels returns all channels, oldest first.
func (s *Store) ListChannels(ctx context.Context) ([]Channel, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+channelColumns+" FROM notification_channels ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// RecordDelivery stores the result of the latest delivery attempt. A channel that was deleted meanwhile is ignored.
func (s *Store) RecordDelivery(ctx context.Context, id int64, at time.Time, ok bool, problem string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE notification_channels SET last_at = ?, last_ok = ?, last_error = ? WHERE id = ?",
		at.UTC().UnixMilli(), boolInt(ok), problem, id)
	return err
}
