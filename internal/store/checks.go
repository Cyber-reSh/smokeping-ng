package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
	return s.queryChecks(ctx, "")
}

// ListChecksForTarget returns the checks of one host ordered by ID.
func (s *Store) ListChecksForTarget(ctx context.Context, targetID int64) ([]Check, error) {
	return s.queryChecks(ctx, "WHERE target_id = ?", targetID)
}

func (s *Store) queryChecks(ctx context.Context, where string, args ...any) ([]Check, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, target_id, kind, step_seconds, enabled, settings FROM checks "+where+" ORDER BY id", args...)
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

// CheckUpdate lists what UpdateCheck changes; a nil field stays as it is. A Settings value replaces all own
// settings of the check, an empty map clears them.
type CheckUpdate struct {
	StepSeconds *int
	Enabled     *bool
	Settings    *map[string]any
}

// GetCheck returns one check.
func (s *Store) GetCheck(ctx context.Context, id int64) (Check, error) {
	var c Check
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT id, target_id, kind, step_seconds, enabled, settings FROM checks WHERE id = ?", id).
		Scan(&c.ID, &c.TargetID, &c.Kind, &c.StepSeconds, &c.Enabled, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Check{}, apperr.New("check_not_found", fmt.Sprintf("There is no check with the number %d.", id), "Reload the page; the check may have been deleted.")
	}
	if err != nil {
		return Check{}, err
	}
	if err := json.Unmarshal([]byte(raw), &c.Settings); err != nil {
		return Check{}, fmt.Errorf("check %d has unreadable settings: %w", c.ID, err)
	}
	if len(c.Settings) == 0 {
		c.Settings = nil
	}
	return c, nil
}

// UpdateCheck changes the fields named in u and returns the check as it is afterwards.
func (s *Store) UpdateCheck(ctx context.Context, id int64, u CheckUpdate) (Check, error) {
	c, err := s.GetCheck(ctx, id)
	if err != nil {
		return Check{}, err
	}
	if u.StepSeconds != nil {
		if *u.StepSeconds < 0 {
			return Check{}, apperr.New("invalid_step", fmt.Sprintf("The step %d seconds is negative.", *u.StepSeconds), "Use 0 for the default or a positive number of seconds.")
		}
		c.StepSeconds = *u.StepSeconds
	}
	if u.Enabled != nil {
		c.Enabled = *u.Enabled
	}
	if u.Settings != nil {
		c.Settings = *u.Settings
		if len(c.Settings) == 0 {
			c.Settings = nil
		}
	}
	settings, err := json.Marshal(c.Settings)
	if err != nil || c.Settings == nil {
		settings = []byte("{}")
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE checks SET step_seconds = ?, enabled = ?, settings = ? WHERE id = ?",
		c.StepSeconds, c.Enabled, string(settings), id); err != nil {
		return Check{}, err
	}
	return c, nil
}
