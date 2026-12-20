package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Alert metrics.
const (
	MetricLoss   = "loss"   // share of lost packets of a round in percent
	MetricMedian = "median" // median round trip time of a round in milliseconds
)

// Alert event kinds.
const (
	EventRaised  = "raised"
	EventCleared = "cleared"
)

// AlertRule says when a check is in trouble: the metric stays above RaiseAbove for RaiseRounds rounds in a row.
// The alarm ends when the metric stays below ClearBelow for ClearRounds rounds in a row. TargetID 0 means every
// host; a folder covers the hosts below it. CheckKind limits the rule to one kind of check (icmp, tcp, http or dns);
// empty means every kind.
type AlertRule struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	TargetID    int64     `json:"targetId"`
	Metric      string    `json:"metric"`
	RaiseAbove  float64   `json:"raiseAbove"`
	RaiseRounds int       `json:"raiseRounds"`
	ClearBelow  float64   `json:"clearBelow"`
	ClearRounds int       `json:"clearRounds"`
	Enabled     bool      `json:"enabled"`
	CheckKind   string    `json:"checkKind"`
	CreatedAt   time.Time `json:"createdAt"`
}

// AlertState is an alarm that is active now.
type AlertState struct {
	RuleID  int64     `json:"ruleId"`
	CheckID int64     `json:"checkId"`
	Since   time.Time `json:"since"`
	Value   float64   `json:"value"`
	Message string    `json:"message"`
}

// AlertEvent is one entry of the history: an alarm that started or ended.
type AlertEvent struct {
	ID         int64     `json:"id"`
	At         time.Time `json:"at"`
	Kind       string    `json:"kind"`
	RuleID     int64     `json:"ruleId"`
	RuleName   string    `json:"ruleName"`
	TargetID   int64     `json:"targetId"`
	TargetName string    `json:"targetName"`
	Value      float64   `json:"value"`
	Message    string    `json:"message"`
	// CheckID is the row that measured the alarm. It and the fields below live in memory only: the notifications
	// and the trace of the alarm need them, the history does not keep them.
	CheckID int64 `json:"checkId,omitempty"`
	// PathName is the path of the row; PathGroup is the check of the row when it measures two or more paths, so
	// that the alarms of one check can be sent as one message; PathCount is the number of those paths.
	PathName  string `json:"-"`
	PathGroup int64  `json:"-"`
	PathCount int    `json:"-"`
}

const ruleColumns = "id, name, COALESCE(target_id, 0), metric, raise_above, raise_rounds, clear_below, clear_rounds, enabled, check_kind, created_at"

type rowScanner interface{ Scan(dest ...any) error }

func scanRule(row rowScanner) (AlertRule, error) {
	var r AlertRule
	var enabled int
	var created int64
	if err := row.Scan(&r.ID, &r.Name, &r.TargetID, &r.Metric, &r.RaiseAbove, &r.RaiseRounds, &r.ClearBelow, &r.ClearRounds, &enabled, &r.CheckKind, &created); err != nil {
		return AlertRule{}, err
	}
	r.Enabled = enabled != 0
	r.CreatedAt = time.UnixMilli(created).UTC()
	return r, nil
}

// CreateAlertRule saves a new rule. The caller has validated the values.
func (s *Store) CreateAlertRule(ctx context.Context, r AlertRule) (AlertRule, error) {
	name, err := cleanName(r.Name)
	if err != nil {
		return AlertRule{}, err
	}
	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO alert_rules (name, target_id, metric, raise_above, raise_rounds, clear_below, clear_rounds, enabled, check_kind, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		name, nullID(r.TargetID), r.Metric, r.RaiseAbove, r.RaiseRounds, r.ClearBelow, r.ClearRounds, boolInt(r.Enabled), r.CheckKind, now.UnixMilli())
	if err != nil {
		return AlertRule{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return AlertRule{}, err
	}
	return s.GetAlertRule(ctx, id)
}

// UpdateAlertRule replaces the values of a rule.
func (s *Store) UpdateAlertRule(ctx context.Context, r AlertRule) error {
	name, err := cleanName(r.Name)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE alert_rules SET name = ?, target_id = ?, metric = ?, raise_above = ?, raise_rounds = ?, clear_below = ?, clear_rounds = ?, enabled = ?, check_kind = ? WHERE id = ?",
		name, nullID(r.TargetID), r.Metric, r.RaiseAbove, r.RaiseRounds, r.ClearBelow, r.ClearRounds, boolInt(r.Enabled), r.CheckKind, r.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("alert rule", r.ID)
	}
	return nil
}

// DeleteAlertRule removes a rule and its active alarms.
func (s *Store) DeleteAlertRule(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM alert_rules WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("alert rule", id)
	}
	return nil
}

// GetAlertRule returns one rule.
func (s *Store) GetAlertRule(ctx context.Context, id int64) (AlertRule, error) {
	r, err := scanRule(s.db.QueryRowContext(ctx, "SELECT "+ruleColumns+" FROM alert_rules WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return AlertRule{}, notFound("alert rule", id)
	}
	return r, err
}

// ListAlertRules returns all rules, oldest first.
func (s *Store) ListAlertRules(ctx context.Context) ([]AlertRule, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+ruleColumns+" FROM alert_rules WHERE target_id IS NULL OR target_id IN (SELECT id FROM live_targets) ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AlertRule
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListAlertStates returns the alarms that are active now, oldest first.
func (s *Store) ListAlertStates(ctx context.Context) ([]AlertState, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT rule_id, check_id, since, value, message FROM alert_states ORDER BY since, rule_id, check_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AlertState
	for rows.Next() {
		var st AlertState
		var since int64
		if err := rows.Scan(&st.RuleID, &st.CheckID, &since, &st.Value, &st.Message); err != nil {
			return nil, err
		}
		st.Since = time.UnixMilli(since).UTC()
		out = append(out, st)
	}
	return out, rows.Err()
}

// RaiseAlert records that an alarm started: the active state and the history entry are saved together. It
// returns the number of the history entry.
func (s *Store) RaiseAlert(ctx context.Context, st AlertState, ev AlertEvent) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO alert_states (rule_id, check_id, since, value, message) VALUES (?, ?, ?, ?, ?)",
		st.RuleID, st.CheckID, st.Since.UnixMilli(), st.Value, st.Message); err != nil {
		return 0, err
	}
	id, err := insertEvent(ctx, tx, ev)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// ClearAlert records that an alarm ended: the active state is removed and the history entry is saved. It
// returns the number of the history entry.
func (s *Store) ClearAlert(ctx context.Context, ruleID, checkID int64, ev AlertEvent) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM alert_states WHERE rule_id = ? AND check_id = ?", ruleID, checkID); err != nil {
		return 0, err
	}
	id, err := insertEvent(ctx, tx, ev)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// insertEvent saves a history entry and returns its number.
func insertEvent(ctx context.Context, tx *sql.Tx, ev AlertEvent) (int64, error) {
	if ev.Kind != EventRaised && ev.Kind != EventCleared {
		return 0, fmt.Errorf("unknown alert event kind %q", ev.Kind)
	}
	res, err := tx.ExecContext(ctx,
		"INSERT INTO alert_events (at, kind, rule_id, rule_name, target_id, target_name, value, message) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		ev.At.UnixMilli(), ev.Kind, ev.RuleID, ev.RuleName, ev.TargetID, ev.TargetName, ev.Value, ev.Message)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListAlertEvents returns the newest history entries first, at most limit.
func (s *Store) ListAlertEvents(ctx context.Context, limit int) ([]AlertEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, at, kind, rule_id, rule_name, target_id, target_name, value, message FROM alert_events ORDER BY at DESC, id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AlertEvent
	for rows.Next() {
		var ev AlertEvent
		var at int64
		if err := rows.Scan(&ev.ID, &at, &ev.Kind, &ev.RuleID, &ev.RuleName, &ev.TargetID, &ev.TargetName, &ev.Value, &ev.Message); err != nil {
			return nil, err
		}
		ev.At = time.UnixMilli(at).UTC()
		out = append(out, ev)
	}
	return out, rows.Err()
}

// PruneAlertEvents deletes history entries older than the cutoff and returns how many it deleted.
func (s *Store) PruneAlertEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM alert_events WHERE at < ?", before.UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
