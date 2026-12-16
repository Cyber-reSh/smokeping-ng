package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
)

// Check is one measurement attached to a host. StepSeconds 0 means: use the setting check.step_seconds.
type Check struct {
	ID          int64          `json:"id"`
	TargetID    int64          `json:"targetId"`
	Kind        string         `json:"kind"` // one of config.CheckKinds
	StepSeconds int            `json:"stepSeconds"`
	Enabled     bool           `json:"enabled"`
	Settings    map[string]any `json:"settings,omitempty"`
	// ParentID is the check a path row belongs to; 0 for a check itself. A path row takes kind, settings and step
	// from its parent and measures over PathID.
	ParentID int64 `json:"parentId,omitempty"`
	PathID   int64 `json:"pathId"`
	// Selection holds the paths and groups a check measures over; nil follows the host, then its folders, and
	// without any choice the path Server.
	Selection *PathSelection `json:"selection,omitempty"`
	// SourceID is the folder check an inherited row copies; 0 for an own check. OptOut is the switch of the host
	// that turned an inherited row off.
	SourceID int64 `json:"sourceId,omitempty"`
	OptOut   bool  `json:"optOut,omitempty"`
}

const checkColumns = "id, target_id, kind, step_seconds, enabled, settings, COALESCE(parent_id, 0), path_id, selection, COALESCE(source_id, 0), opt_out"

// scanCheck reads one row of checkColumns.
func scanCheck(row rowScanner) (Check, error) {
	var c Check
	var raw, sel string
	var err error
	if err := row.Scan(&c.ID, &c.TargetID, &c.Kind, &c.StepSeconds, &c.Enabled, &raw, &c.ParentID, &c.PathID, &sel, &c.SourceID, &c.OptOut); err != nil {
		return Check{}, err
	}
	if err := json.Unmarshal([]byte(raw), &c.Settings); err != nil {
		return Check{}, fmt.Errorf("check %d has unreadable settings: %w", c.ID, err)
	}
	if len(c.Settings) == 0 {
		c.Settings = nil
	}
	if c.Selection, err = parseSelection(sel); err != nil {
		return Check{}, fmt.Errorf("check %d has an unreadable path selection: %w", c.ID, err)
	}
	return c, nil
}

// parseSelection reads a stored selection; empty text is nil.
func parseSelection(text string) (*PathSelection, error) {
	if text == "" {
		return nil, nil
	}
	var s PathSelection
	if err := json.Unmarshal([]byte(text), &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// CreateCheck adds a check to a host, or to a folder, where it is a template for every host below.
func (s *Store) CreateCheck(ctx context.Context, c Check) (Check, error) {
	if c.Kind == "" || !config.ValidCheckKind(c.Kind) {
		message := fmt.Sprintf("The check kind %q is not available.", c.Kind)
		if c.Kind == "" {
			message = "A check needs a kind."
		}
		return Check{}, apperr.New("invalid_kind", message, fmt.Sprintf("Use one of: %s.", strings.Join(config.CheckKinds, ", ")))
	}
	if c.StepSeconds < 0 {
		return Check{}, apperr.New("invalid_step", fmt.Sprintf("The step %d seconds is negative.", c.StepSeconds), "Use 0 for the default or a positive number of seconds.")
	}
	kind, err := s.kindOf(ctx, s.db, c.TargetID)
	if err != nil {
		return Check{}, err
	}
	if kind != KindHost && kind != KindFolder {
		return Check{}, apperr.New("invalid_kind", fmt.Sprintf("The kind %q is unknown.", kind), "Use a host or a folder.")
	}
	if c.Selection != nil {
		if err := s.validSelection(ctx, *c.Selection); err != nil {
			return Check{}, err
		}
	}
	settings, err := json.Marshal(c.Settings)
	if err != nil || c.Settings == nil {
		settings = []byte("{}")
	}
	sel, err := selectionText(c.Selection)
	if err != nil {
		return Check{}, err
	}
	c.ParentID, c.PathID, c.SourceID, c.OptOut = 0, ServerPathID, 0, false
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO checks (target_id, kind, step_seconds, enabled, settings, path_id, selection) VALUES (?, ?, ?, ?, ?, ?, ?)",
		c.TargetID, c.Kind, c.StepSeconds, c.Enabled, string(settings), ServerPathID, sel)
	if err != nil {
		return Check{}, err
	}
	c.ID, _ = res.LastInsertId()
	return c, s.SyncChecks(ctx)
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
	rows, err := s.db.QueryContext(ctx, "SELECT "+checkColumns+" FROM checks "+where+" ORDER BY id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Check
	for rows.Next() {
		c, err := scanCheck(rows)
		if err != nil {
			return nil, err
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
	c, err := scanCheck(s.db.QueryRowContext(ctx, "SELECT "+checkColumns+" FROM checks WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Check{}, apperr.New("check_not_found", fmt.Sprintf("There is no check with the number %d.", id), "Reload the page; the check may have been deleted.")
	}
	return c, err
}

// UpdateCheck changes the fields named in u and returns the check as it is afterwards.
func (s *Store) UpdateCheck(ctx context.Context, id int64, u CheckUpdate) (Check, error) {
	c, err := s.GetCheck(ctx, id)
	if err != nil {
		return Check{}, err
	}
	if c.SourceID != 0 {
		return s.switchInherited(ctx, c, u)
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
	return c, s.SyncChecks(ctx)
}

// DeleteCheck removes a check together with its rounds, its condensed values and its alarm states.
func (s *Store) DeleteCheck(ctx context.Context, id int64) error {
	if c, err := s.GetCheck(ctx, id); err == nil && c.SourceID != 0 {
		active, err := s.InheritedActive(ctx, c)
		if err != nil {
			return err
		}
		if active {
			return s.inheritedError(ctx, c, "Delete it at the folder %s, or switch it off here.")
		}
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM checks WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.New("check_not_found", fmt.Sprintf("There is no check with the number %d.", id), "Reload the page; the check may have been deleted.")
	}
	return s.SyncChecks(ctx)
}

// CountChecks returns the number of checks people added, on hosts and folders. The rows for paths and the rows a
// folder hands to its hosts are copies and do not count.
func (s *Store) CountChecks(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM checks WHERE parent_id IS NULL AND COALESCE(source_id, 0) = 0").Scan(&n)
	return n, err
}

// CountChecksAt returns the number of checks people added on the hosts with this address, upper and lower case
// alike. Copies for paths and folders do not count.
func (s *Store) CountChecksAt(ctx context.Context, address string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM checks c JOIN targets t ON t.id = c.target_id
		 WHERE t.kind = 'host' AND lower(t.address) = lower(?) AND c.parent_id IS NULL AND COALESCE(c.source_id, 0) = 0`,
		strings.TrimSpace(address)).Scan(&n)
	return n, err
}
