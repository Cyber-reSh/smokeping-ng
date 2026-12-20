package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// ErrTraceNotFound is returned for a trace number that does not exist. Compare with errors.Is.
var ErrTraceNotFound = apperr.New("trace_not_found", "The trace does not exist.", "Reload the page; the trace may have been deleted after its retention time.")

// Trace is the saved path to a host. Hops holds the JSON of the hop list.
type Trace struct {
	ID           int64
	TargetID     int64
	AlertEventID int64 // 0 for a trace that a person asked for
	At           time.Time
	Source       string // "alarm" or "manual"
	Address      string
	Status       string // "done" or "failed"
	Error        string
	Reached      bool
	Hops         []byte
	PathID       int64  // the path the trace measured over; 0 when saved means the path Server
	PathName     string // read only: the name of the path, empty when it was deleted
}

const traceColumns = "id, target_id, alert_event_id, at, source, address, status, error, reached, hops, path_id, " +
	"COALESCE((SELECT name FROM paths WHERE paths.id = traces.path_id), '')"

func scanTrace(row rowScanner) (Trace, error) {
	var t Trace
	var at int64
	var reached int
	var hops string
	if err := row.Scan(&t.ID, &t.TargetID, &t.AlertEventID, &at, &t.Source, &t.Address, &t.Status, &t.Error, &reached, &hops, &t.PathID, &t.PathName); err != nil {
		return Trace{}, err
	}
	t.At = time.UnixMilli(at).UTC()
	t.Reached = reached != 0
	t.Hops = []byte(hops)
	return t, nil
}

// SaveTrace stores a trace and returns its number.
func (s *Store) SaveTrace(ctx context.Context, t Trace) (int64, error) {
	if len(t.Hops) == 0 {
		t.Hops = []byte("[]")
	}
	if t.PathID == 0 {
		t.PathID = ServerPathID
	}
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO traces (target_id, alert_event_id, at, source, address, status, error, reached, hops, path_id) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM live_targets WHERE id = ?)",
		t.TargetID, t.AlertEventID, t.At.UnixMilli(), t.Source, t.Address, t.Status, t.Error, boolInt(t.Reached), string(t.Hops), t.PathID, t.TargetID)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// The host was deleted while its path was measured.
		return 0, notFound("item", t.TargetID)
	}
	return res.LastInsertId()
}

// GetTrace returns one trace or an error that matches ErrTraceNotFound.
func (s *Store) GetTrace(ctx context.Context, id int64) (Trace, error) {
	t, err := scanTrace(s.db.QueryRowContext(ctx, "SELECT "+traceColumns+" FROM traces WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Trace{}, apperr.New(ErrTraceNotFound.Code, fmt.Sprintf("The trace with the number %d does not exist.", id), ErrTraceNotFound.Hint)
	}
	return t, err
}

// ListTraces returns the newest traces of a host first, at most limit.
func (s *Store) ListTraces(ctx context.Context, targetID int64, limit int) ([]Trace, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+traceColumns+" FROM traces WHERE target_id = ? ORDER BY at DESC, id DESC LIMIT ?", targetID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Trace
	for rows.Next() {
		t, err := scanTrace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TraceForEvent returns the trace that an alarm started. ok is false when the alarm has none.
func (s *Store) TraceForEvent(ctx context.Context, eventID int64) (Trace, bool, error) {
	if eventID <= 0 {
		return Trace{}, false, nil
	}
	t, err := scanTrace(s.db.QueryRowContext(ctx, "SELECT "+traceColumns+" FROM traces WHERE alert_event_id = ? ORDER BY id DESC LIMIT 1", eventID))
	if errors.Is(err, sql.ErrNoRows) {
		return Trace{}, false, nil
	}
	return t, err == nil, err
}

// TraceIDsForEvents maps alarm numbers to the number of the trace they started; alarms without a trace are missing.
func (s *Store) TraceIDsForEvents(ctx context.Context, eventIDs []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(eventIDs) == 0 {
		return out, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(eventIDs)), ",")
	args := make([]any, len(eventIDs))
	for i, id := range eventIDs {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, "SELECT alert_event_id, MAX(id) FROM traces WHERE alert_event_id IN ("+marks+") GROUP BY alert_event_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var event, trace int64
		if err := rows.Scan(&event, &trace); err != nil {
			return nil, err
		}
		out[event] = trace
	}
	return out, rows.Err()
}

// PruneTraces deletes traces older than the cutoff and returns how many it deleted.
func (s *Store) PruneTraces(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM traces WHERE at < ?", before.UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
