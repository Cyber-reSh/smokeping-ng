package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// Level is one condensed level: rounds are merged into buckets of BucketSeconds and kept for RetentionDays.
type Level struct {
	BucketSeconds int
	RetentionDays int
}

// ParseLevels reads the setting retention.rollups (items like "300:90") and returns the levels
// sorted by bucket size, finest first.
func ParseLevels(list []string) ([]Level, error) {
	if len(list) == 0 {
		return nil, apperr.New("invalid_levels", "No condensed levels are configured.", "Set retention.rollups to a list such as 300:90,3600:730.")
	}
	seen := map[int]bool{}
	levels := make([]Level, 0, len(list))
	for _, item := range list {
		secs, days, ok := strings.Cut(strings.TrimSpace(item), ":")
		s, err1 := strconv.Atoi(secs)
		d, err2 := strconv.Atoi(days)
		if !ok || err1 != nil || err2 != nil || s < 1 || d < 1 {
			return nil, apperr.New("invalid_levels", fmt.Sprintf("%q is not a pair of bucket-seconds:days.", item), "Use positive numbers like 300:90.")
		}
		if seen[s] {
			return nil, apperr.New("invalid_levels", fmt.Sprintf("The bucket size %d seconds appears twice.", s), "List every bucket size once.")
		}
		seen[s] = true
		levels = append(levels, Level{BucketSeconds: s, RetentionDays: d})
	}
	sort.Slice(levels, func(i, j int) bool { return levels[i].BucketSeconds < levels[j].BucketSeconds })
	return levels, nil
}

// Point is one value of a series: one round or one condensed bucket.
// Ranks are the answered round-trip times in milliseconds, sorted ascending. In a condensed bucket every rank
// is the mean of that rank over the rounds of the bucket. Median is nil when nothing was answered.
type Point struct {
	At     time.Time `json:"at"`
	Sent   int       `json:"sent"`
	Loss   float64   `json:"loss"`
	Median *float64  `json:"median"`
	Ranks  []float64 `json:"ranks"`
}

// Series is the data of one check over a time range, ready for the graph.
// BucketSeconds is 0 for individual rounds. When points of a rollup level are merged to fit the maximum, it is the
// size of the merged points. Merged individual rounds keep 0; their distance is the distance between the points.
type Series struct {
	CheckID       int64   `json:"checkId"`
	BucketSeconds int     `json:"bucketSeconds"`
	Points        []Point `json:"points"`
}

// medianOf returns the median of sorted values, or nil for none.
func medianOf(sorted []float64) *float64 {
	n := len(sorted)
	if n == 0 {
		return nil
	}
	m := sorted[n/2]
	if n%2 == 0 {
		m = (sorted[n/2-1] + sorted[n/2]) / 2
	}
	return &m
}

// aggregator merges rounds or points into one point the way RRDtool averages: each rank is the mean over
// the rounds that have that rank, loss is the share of lost packets, the median is the mean of the medians.
type aggregator struct {
	sent      int
	lost      float64
	medianSum float64
	medianN   int
	rankSum   []float64
	rankN     []int
}

func (a *aggregator) addRanks(ranks []float64) {
	for i, v := range ranks {
		if i >= len(a.rankSum) {
			a.rankSum = append(a.rankSum, 0)
			a.rankN = append(a.rankN, 0)
		}
		a.rankSum[i] += v
		a.rankN[i]++
	}
}

func (a *aggregator) addRound(r Round) {
	a.sent += r.Sent
	a.lost += float64(r.Sent - len(r.RTTs))
	if m := medianOf(r.RTTs); m != nil {
		a.medianSum += *m
		a.medianN++
	}
	a.addRanks(r.RTTs)
}

func (a *aggregator) addPoint(p Point) {
	a.sent += p.Sent
	a.lost += p.Loss * float64(p.Sent)
	if p.Median != nil {
		a.medianSum += *p.Median
		a.medianN++
	}
	a.addRanks(p.Ranks)
}

func (a *aggregator) point(at time.Time) Point {
	p := Point{At: at, Sent: a.sent, Ranks: make([]float64, len(a.rankSum))}
	if a.sent > 0 {
		p.Loss = a.lost / float64(a.sent)
	}
	if a.medianN > 0 {
		m := a.medianSum / float64(a.medianN)
		p.Median = &m
	}
	for i := range a.rankSum {
		p.Ranks[i] = a.rankSum[i] / float64(a.rankN[i])
	}
	return p
}

func roundPoint(r Round) Point {
	var a aggregator
	a.addRound(r)
	p := a.point(r.At)
	p.Median = medianOf(r.RTTs) // a single round keeps its exact median
	return p
}

// Consolidate condenses closed buckets of every check into the given levels, deletes condensed buckets that
// outlived their level's retention and deletes raw rounds older than rawDays. A bucket that is still open at
// now is left alone. Buckets of the last lateness before the newest one are condensed again, so rounds that
// arrived after their bucket was closed are counted. Running it again changes nothing.
func (s *Store) Consolidate(ctx context.Context, now time.Time, levels []Level, rawDays int, lateness time.Duration) error {
	rawCutoff := now.Add(-time.Duration(rawDays) * 24 * time.Hour).UnixMilli()
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM checks")
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, lv := range levels {
		cutoff := now.Add(-time.Duration(lv.RetentionDays) * 24 * time.Hour).UnixMilli()
		for _, id := range ids {
			if err := s.consolidateLevel(ctx, id, lv, now, rawCutoff, lateness); err != nil {
				return err
			}
			// One statement per check: it uses the primary key and holds the write lock only briefly.
			if _, err := s.db.ExecContext(ctx, "DELETE FROM rollups WHERE check_id = ? AND bucket_seconds = ? AND at < ?", id, lv.BucketSeconds, cutoff); err != nil {
				return err
			}
		}
	}
	for _, id := range ids {
		if _, err := s.db.ExecContext(ctx, "DELETE FROM rounds WHERE check_id = ? AND at < ?", id, rawCutoff); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) consolidateLevel(ctx context.Context, checkID int64, lv Level, now time.Time, rawCutoff int64, lateness time.Duration) error {
	bucketMs := int64(lv.BucketSeconds) * 1000

	var last sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT MAX(at) FROM rollups WHERE check_id = ? AND bucket_seconds = ? AND imported = 0", checkID, lv.BucketSeconds).Scan(&last); err != nil {
		return err
	}
	var from int64
	if last.Valid {
		from = last.Int64 + bucketMs
		// Condense the latest buckets again for late rounds, but only buckets whose raw rounds are all still there.
		again := from - lateness.Milliseconds()
		again -= again % bucketMs
		complete := rawCutoff + (bucketMs-rawCutoff%bucketMs)%bucketMs
		if again < complete {
			again = complete
		}
		if again < from {
			from = again
		}
	} else {
		var first sql.NullInt64
		if err := s.db.QueryRowContext(ctx, "SELECT MIN(at) FROM rounds WHERE check_id = ?", checkID).Scan(&first); err != nil {
			return err
		}
		if !first.Valid {
			return nil
		}
		from = first.Int64 - first.Int64%bucketMs
	}
	// Buckets older than the retention would be deleted right away; do not build them.
	if keep := now.Add(-time.Duration(lv.RetentionDays) * 24 * time.Hour).UnixMilli(); from < keep {
		from = keep + (bucketMs-keep%bucketMs)%bucketMs
	}
	upTo := now.UnixMilli() - now.UnixMilli()%bucketMs // start of the bucket that is still open
	if from >= upTo {
		return nil
	}

	rounds, err := s.Rounds(ctx, checkID, time.UnixMilli(from), time.UnixMilli(upTo))
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := 0; i < len(rounds); {
		start := rounds[i].At.UnixMilli() - rounds[i].At.UnixMilli()%bucketMs
		var agg aggregator
		for ; i < len(rounds) && rounds[i].At.UnixMilli() < start+bucketMs; i++ {
			agg.addRound(rounds[i])
		}
		p := agg.point(time.UnixMilli(start))
		if _, err := tx.ExecContext(ctx,
			"INSERT OR REPLACE INTO rollups (check_id, bucket_seconds, at, sent, loss, median, ranks) VALUES (?, ?, ?, ?, ?, ?, ?)",
			checkID, lv.BucketSeconds, start, p.Sent, p.Loss, p.Median, encodeRTTs(p.Ranks)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Rollup returns the condensed points of one level with from <= At < to, oldest first.
func (s *Store) Rollup(ctx context.Context, checkID int64, bucketSeconds int, from, to time.Time) ([]Point, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT at, sent, loss, median, ranks FROM rollups WHERE check_id = ? AND bucket_seconds = ? AND at >= ? AND at < ? ORDER BY at",
		checkID, bucketSeconds, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		var ms int64
		var median sql.NullFloat64
		var blob []byte
		if err := rows.Scan(&ms, &p.Sent, &p.Loss, &median, &blob); err != nil {
			return nil, err
		}
		p.At = time.UnixMilli(ms).UTC()
		if median.Valid {
			m := median.Float64
			p.Median = &m
		}
		p.Ranks = decodeRTTs(blob)
		out = append(out, p)
	}
	return out, rows.Err()
}

// Series returns the data of a check for the graph. Of the sources (individual rounds, then the condensed levels
// from fine to coarse) that reach back as far as any of them, it picks the finest with at most maxPoints points
// in the range. When even the coarsest has more, neighbouring points are merged until they fit.
func (s *Store) Series(ctx context.Context, checkID int64, from, to time.Time, maxPoints int) (Series, error) {
	if maxPoints < 1 {
		return Series{}, apperr.New("invalid_max_points", "The number of points must be at least 1.", "Pass max_points with a positive number.")
	}
	type source struct {
		bucket, count int
		first         int64 // the oldest point in the range
	}
	var sources []source

	var rawCount int
	var rawFirst sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*), MIN(at) FROM rounds WHERE check_id = ? AND at >= ? AND at < ?",
		checkID, from.UnixMilli(), to.UnixMilli()).Scan(&rawCount, &rawFirst); err != nil {
		return Series{}, err
	}
	if rawCount > 0 {
		sources = append(sources, source{0, rawCount, rawFirst.Int64})
	}
	rows, err := s.db.QueryContext(ctx,
		"SELECT bucket_seconds, COUNT(*), MIN(at) FROM rollups WHERE check_id = ? AND at >= ? AND at < ? GROUP BY bucket_seconds ORDER BY bucket_seconds",
		checkID, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return Series{}, err
	}
	for rows.Next() {
		var src source
		if err := rows.Scan(&src.bucket, &src.count, &src.first); err != nil {
			rows.Close()
			return Series{}, err
		}
		sources = append(sources, src)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Series{}, err
	}

	out := Series{CheckID: checkID, Points: []Point{}}
	if len(sources) == 0 {
		return out, nil
	}
	// Raw rounds and fine levels are kept for a shorter time and would show only a part of a long range.
	// A source covers the range when it starts within one bucket of the source that reaches back furthest.
	oldest := sources[0]
	for _, src := range sources[1:] {
		if src.first < oldest.first {
			oldest = src
		}
	}
	var covering []source
	for _, src := range sources {
		if src.first-oldest.first <= int64(max(src.bucket, oldest.bucket))*1000 {
			covering = append(covering, src)
		}
	}
	chosen := covering[len(covering)-1]
	for _, src := range covering {
		if src.count <= maxPoints {
			chosen = src
			break
		}
	}
	out.BucketSeconds = chosen.bucket

	var points []Point
	if chosen.bucket == 0 {
		rounds, err := s.Rounds(ctx, checkID, from, to)
		if err != nil {
			return Series{}, err
		}
		for _, r := range rounds {
			points = append(points, roundPoint(r))
		}
	} else if points, err = s.Rollup(ctx, checkID, chosen.bucket, from, to); err != nil {
		return Series{}, err
	}

	if len(points) > maxPoints {
		factor := (len(points) + maxPoints - 1) / maxPoints
		if chosen.bucket > 0 {
			out.BucketSeconds = chosen.bucket * factor // each merged point now covers this many seconds
		}
		merged := make([]Point, 0, maxPoints)
		for i := 0; i < len(points); i += factor {
			var agg aggregator
			end := i + factor
			if end > len(points) {
				end = len(points)
			}
			for _, p := range points[i:end] {
				agg.addPoint(p)
			}
			merged = append(merged, agg.point(points[i].At))
		}
		points = merged
	}
	out.Points = points
	return out, nil
}
