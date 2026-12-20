package store

import (
	"context"
	"testing"
	"time"
)

func importedPoint(at time.Time, sent int, loss, median float64) Point {
	return Point{At: at, Sent: sent, Loss: loss, Median: &median, Ranks: []float64{median - 1, median + 1}}
}

func TestImportRollupsKeepsWhatExistsAndMarksTheRest(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	old := base.Add(-48 * time.Hour)
	points := []Point{importedPoint(old, 10, 0.1, 20), importedPoint(old.Add(300*time.Second), 10, 0, 22)}
	if n, err := s.ImportRollups(ctx, id, 300, points); err != nil || n != 2 {
		t.Fatalf("first import: %d, %v", n, err)
	}
	changed := importedPoint(old, 10, 0.9, 99)
	if n, err := s.ImportRollups(ctx, id, 300, []Point{changed, importedPoint(old.Add(600*time.Second), 10, 0, 24)}); err != nil || n != 1 {
		t.Fatalf("second import: %d, %v, want one new bucket", n, err)
	}
	got, err := s.Rollup(ctx, id, 300, old, old.Add(time.Hour))
	if err != nil || len(got) != 3 {
		t.Fatalf("rollup: %d points, %v", len(got), err)
	}
	if got[0].Loss != 0.1 || *got[0].Median != 20 {
		t.Errorf("an existing bucket is overwritten: %+v", got[0])
	}
	if len(got[0].Ranks) != 2 || !almost(got[0].Ranks[0], 19) {
		t.Errorf("ranks = %v", got[0].Ranks)
	}
}

func TestFirstMeasuredAtIgnoresImportedBuckets(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	if _, ok, err := s.FirstMeasuredAt(ctx, id); err != nil || ok {
		t.Fatalf("a new check has no own measurement: %v %v", ok, err)
	}
	if _, err := s.ImportRollups(ctx, id, 300, []Point{importedPoint(base.Add(-time.Hour), 10, 0, 20)}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.FirstMeasuredAt(ctx, id); ok {
		t.Error("an imported bucket is no own measurement")
	}
	addRound(t, s, id, base.Add(10*time.Minute), 3, 10, 11, 12)
	got, ok, err := s.FirstMeasuredAt(ctx, id)
	if err != nil || !ok || !got.Equal(base.Add(10*time.Minute)) {
		t.Errorf("first own = %v %v %v", got, ok, err)
	}
}

func TestConsolidationBuildsOnAfterImportedBuckets(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	// The import reaches far past the first own round, as a file of a coarser archive may do.
	if _, err := s.ImportRollups(ctx, id, 300, []Point{importedPoint(base.Add(2*time.Hour), 10, 0, 20)}); err != nil {
		t.Fatal(err)
	}
	addRound(t, s, id, base, 3, 10, 11, 12)
	addRound(t, s, id, base.Add(300*time.Second), 3, 10, 11, 12)
	if err := s.Consolidate(ctx, base.Add(3*time.Hour), level300, 14, time.Hour); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Rollup(ctx, id, 300, base, base.Add(time.Hour))
	if len(got) != 2 {
		t.Errorf("own rounds are condensed even though imported buckets lie later: %d buckets, want 2", len(got))
	}
}
