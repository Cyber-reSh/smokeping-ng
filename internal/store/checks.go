package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// Check is one measurement attached to a host. StepSeconds 0 means: use the setting check.step_seconds.
type Check struct {
	ID          int64          `json:"id"`
	TargetID    int64          `json:"targetId"`
	Kind        string         `json:"kind"` // "icmp" in stage 1
	StepSeconds int            `json:"stepSeconds"`
	Enabled     bool           `json:"enabled"`
	Settings    map[string]any `json:"settings,omitempty"`
}

// CreateCheck adds a check to a host.
func (s *Store) CreateCheck(ctx context.Context, c Check) (Check, error) {
	if c.Kind == "" {
		return Check{}, apperr.New("invalid_kind", "A check needs a kind.", "Use icmp.")
	}
	if c.StepSeconds < 0 {
		return Check{}, apperr.New("invalid_step", fmt.Sprintf("The step %d seconds is negative.", c.StepSeconds), "Use 0 for the default or a positive number of seconds.")
	}
	kind, err := s.kindOf(ctx, s.db, c.TargetID)
	if err != nil {
		return Check{}, err
	}
	if kind != KindHost {
		return Check{}, apperr.New("target_not_host", "Checks can only be attached to hosts.", "Choose a host, not a folder.")
	}
	settings, err := json.Marshal(c.Settings)
	if err != nil || c.Settings == nil {
		settings = []byte("{}")
	}
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO checks (target_id, kind, step_seconds, enabled, settings) VALUES (?, ?, ?, ?, ?)",
		c.TargetID, c.Kind, c.StepSeconds, c.Enabled, string(settings))
	if err != nil {
		return Check{}, err
	}
	c.ID, _ = res.LastInsertId()
	return c, nil
}

// ListChecks returns all checks ordered by ID.
func (s *Store) ListChecks(ctx context.Context) ([]Check, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, target_id, kind, step_seconds, enabled, settings FROM checks ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Check
	for rows.Next() {
		var c Check
		var raw string
		if err := rows.Scan(&c.ID, &c.TargetID, &c.Kind, &c.StepSeconds, &c.Enabled, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &c.Settings); err != nil {
			return nil, fmt.Errorf("check %d has unreadable settings: %w", c.ID, err)
		}
		if len(c.Settings) == 0 {
			c.Settings = nil
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
