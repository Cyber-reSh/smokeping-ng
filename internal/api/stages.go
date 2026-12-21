package api

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/auth"
)

// checkStages answers where the time of a check went: for every stage the median over the range and a series for
// the graph. A check that measures no stages (a ping, a DNS check) or has none in the range answers with an empty
// list of stages.
func (s *server) checkStages(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	check, err := s.Store.GetCheck(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	vals := s.Settings.Current()
	now := s.Now().UTC()
	q := r.URL.Query()
	to, err := parseTimeParam("to", q.Get("to"), now, now)
	if err != nil {
		writeError(w, r, err)
		return
	}
	from, err := parseTimeParam("from", q.Get("from"), to.Add(-vals.Duration("graph.default_range_hours")), now)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !from.Before(to) {
		writeError(w, r, apperr.New("invalid_range", "The start of the range (from) must lie before its end (to).", "Swap the two values or choose a longer range."))
		return
	}
	limit := vals.Int("api.max_series_points")
	maxPoints := vals.Int("graph.default_points")
	if v := q.Get("max_points"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, r, apperr.New("invalid_max_points", fmt.Sprintf("The value %q for max_points is not a positive whole number.", v), "Pass a number such as 800."))
			return
		}
		maxPoints = n
	}
	if maxPoints > limit {
		maxPoints = limit
	}
	series, err := s.Store.StageSeries(r.Context(), check.ID, from, to, maxPoints)
	if err != nil {
		writeError(w, r, err)
		return
	}
	for _, p := range series.Points {
		for stage, v := range p.Values {
			p.Values[stage] = rounded(v, 3)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"checkId": check.ID, "from": from, "to": to, "bucketSeconds": series.BucketSeconds,
		"stages": series.Stages, "median": series.Median, "rounds": series.Rounds, "points": series.Points,
		// How long a breakdown is kept, so that a range beyond it is understood as missing data.
		"keepDays": vals.Int("retention.stage_days"),
	})
}
