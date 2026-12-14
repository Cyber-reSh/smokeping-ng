package store

import (
	"context"
	"database/sql"
	"time"
)

// MergePoints combines points into one point the way the condensing of rounds does: every rank is the mean over
// the points that have it, the loss weighs each point by the packets it stands for.
func MergePoints(at time.Time, points []Point) Point {
	var a aggregator
	for _, p := range points {
		a.addPoint(p)
	}
	return a.point(at)
}

// FirstMeasuredAt returns the time of the oldest measurement Smokeping-ng took itself for a check: the oldest
// stored round or the oldest condensed bucket that was not imported. The second result is false when there is none.
func (s *Store) FirstMeasuredAt(ctx context.Context, checkID int64) (time.Time, bool, error) {
	var first sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT MIN(at) FROM (
		SELECT MIN(at) AS at FROM rounds WHERE check_id = ?
		UNION ALL
		SELECT MIN(at) FROM rollups WHERE check_id = ? AND imported = 0)`, checkID, checkID).Scan(&first)
	if err != nil || !first.Valid {
		return time.Time{}, false, err
	}
	return time.UnixMilli(first.Int64).UTC(), true, nil
}

// ImportRollups stores condensed points of one level that come from another tool. At is the start of the bucket.
// A bucket that exists already stays as it is, so running an import twice changes nothing. The result is the
// number of buckets that were new.
func (s *Store) ImportRollups(ctx context.Context, checkID int64, bucketSeconds int, points []Point) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx,
		"INSERT OR IGNORE INTO rollups (check_id, bucket_seconds, at, sent, loss, median, ranks, imported) VALUES (?, ?, ?, ?, ?, ?, ?, 1)")
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	added := 0
	for _, p := range points {
		var median sql.NullFloat64
		if p.Median != nil {
			median = sql.NullFloat64{Float64: *p.Median, Valid: true}
		}
		res, err := stmt.ExecContext(ctx, checkID, bucketSeconds, p.At.UnixMilli(), p.Sent, p.Loss, median, encodeRTTs(p.Ranks))
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
	}
	return added, tx.Commit()
}
