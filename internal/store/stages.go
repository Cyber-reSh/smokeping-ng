package store

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"time"
)

// StagePoint is the breakdown of the time at one moment: for every stage the mean of the rounds in it, in
// milliseconds.
type StagePoint struct {
	At     time.Time          `json:"at"`
	Values map[string]float64 `json:"values"`
}

// StageSeries is the breakdown of the time of one check over a range.
type StageSeries struct {
	CheckID int64 `json:"checkId"`
	// BucketSeconds is the width of a point when rounds were merged to fit the maximum; 0 for single rounds.
	BucketSeconds int `json:"bucketSeconds"`
	// Stages lists the stages that occur, in the order they happen.
	Stages []string `json:"stages"`
	// Median is the median of every stage over all rounds of the range.
	Median map[string]float64 `json:"median"`
	Rounds int                `json:"rounds"`
	Points []StagePoint       `json:"points"`
}

// stageOrder is the order the stages happen in; it mirrors probe.StageOrder, which the store does not import.
var stageOrder = []string{"lookup", "connect", "tls", "greeting", "setup", "login", "work", "transfer"}

// StageSeries returns the breakdown of the time of a check for from <= at < to, oldest first, in at most maxPoints
// points. A check that measures no stages has none.
func (s *Store) StageSeries(ctx context.Context, checkID int64, from, to time.Time, maxPoints int) (StageSeries, error) {
	out := StageSeries{CheckID: checkID, Stages: []string{}, Median: map[string]float64{}, Points: []StagePoint{}}
	rows, err := s.db.QueryContext(ctx, "SELECT at, stages FROM round_stages WHERE check_id = ? AND at >= ? AND at < ? ORDER BY at", checkID, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return out, err
	}
	defer rows.Close()
	type entry struct {
		at     int64
		values map[string]float64
	}
	var all []entry
	for rows.Next() {
		var at int64
		var text string
		if err := rows.Scan(&at, &text); err != nil {
			return out, err
		}
		var v map[string]float64
		if json.Unmarshal([]byte(text), &v) != nil || len(v) == 0 {
			continue
		}
		all = append(all, entry{at, v})
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Rounds = len(all)
	if len(all) == 0 {
		return out, nil
	}

	seen := map[string][]float64{}
	for _, e := range all {
		for stage, v := range e.values {
			seen[stage] = append(seen[stage], v)
		}
	}
	for _, stage := range stageOrder {
		list, ok := seen[stage]
		if !ok {
			continue
		}
		out.Stages = append(out.Stages, stage)
		sort.Float64s(list)
		out.Median[stage] = *medianOf(list)
	}

	if maxPoints < 1 {
		maxPoints = 1
	}
	width := int64(0) // milliseconds; 0 keeps every round as it is
	if len(all) > maxPoints {
		span := to.UnixMilli() - from.UnixMilli()
		width = int64(math.Ceil(float64(span) / float64(maxPoints)))
		if width < 1000 {
			width = 1000
		}
		out.BucketSeconds = int(width / 1000)
	}
	if width == 0 {
		for _, e := range all {
			out.Points = append(out.Points, StagePoint{At: time.UnixMilli(e.at).UTC(), Values: e.values})
		}
		return out, nil
	}
	type sums struct {
		sum map[string]float64
		n   map[string]int
	}
	buckets := map[int64]*sums{}
	var keys []int64
	for _, e := range all {
		k := e.at - e.at%width
		b := buckets[k]
		if b == nil {
			b = &sums{sum: map[string]float64{}, n: map[string]int{}}
			buckets[k] = b
			keys = append(keys, k)
		}
		for stage, v := range e.values {
			b.sum[stage] += v
			b.n[stage]++
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		b := buckets[k]
		values := make(map[string]float64, len(b.sum))
		for stage, sum := range b.sum {
			values[stage] = sum / float64(b.n[stage])
		}
		out.Points = append(out.Points, StagePoint{At: time.UnixMilli(k).UTC(), Values: values})
	}
	return out, nil
}

// purgeStages names the checks, so that the key (check_id, at) finds the old rows. Without them SQLite reads the whole
// table. Every row belongs to a check: deleting a check deletes its breakdowns.
const purgeStages = "DELETE FROM round_stages WHERE check_id IN (SELECT id FROM checks) AND at < ?"

// PurgeStages deletes the breakdowns older than before and returns how many were deleted.
func (s *Store) PurgeStages(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, purgeStages, before.UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
