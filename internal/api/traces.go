package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/auth"
	"github.com/brightcolor/smokeping-ng/internal/trace"
)

// Tracing is the part of the trace service the API uses.
type Tracing interface {
	Run(ctx context.Context, targetID int64) (trace.Record, error)
	Get(ctx context.Context, id int64) (trace.Record, error)
	List(ctx context.Context, targetID int64, limit int) ([]trace.Record, error)
}

// traceOff answers for a server that has no trace service. The code is the one of a switched-off trace.
func traceOff() error { return trace.ErrDisabled }

// traceTarget measures the path to a host now and returns the finished trace. The answer comes when the trace is over.
func (s *server) traceTarget(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if s.Trace == nil {
		writeError(w, r, traceOff())
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	rec, err := s.Trace.Run(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"trace": rec})
}

// listTraces returns the saved traces of a host, the newest first. Without limit it returns as many as the
// alarm history page shows (setting alerts.history_page_size).
func (s *server) listTraces(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if s.Trace == nil {
		writeError(w, r, traceOff())
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if _, err := s.Store.GetTarget(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	max := s.Settings.Current().Int("alerts.history_page_size")
	limit := max
	if q := r.URL.Query().Get("limit"); q != "" {
		var n int
		if _, err := fmt.Sscanf(q, "%d", &n); err != nil || n < 1 || n > max {
			writeError(w, r, apperr.New("invalid_limit", fmt.Sprintf("The value %q for limit is not allowed.", q),
				fmt.Sprintf("Use a whole number from 1 to %d. The highest number is the setting alerts.history_page_size.", max)))
			return
		}
		limit = n
	}
	list, err := s.Trace.List(r.Context(), id, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"traces": list})
}

// getTrace returns one saved trace with all its hops.
func (s *server) getTrace(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if s.Trace == nil {
		writeError(w, r, traceOff())
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	rec, err := s.Trace.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trace": rec})
}
