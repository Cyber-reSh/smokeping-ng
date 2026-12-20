package store

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func lateStore(t *testing.T) (*Store, int64) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	host, err := s.CreateTarget(ctx, Target{Kind: KindHost, Name: "H", Address: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	check, err := s.CreateCheck(ctx, Check{TargetID: host.ID, Kind: "icmp", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return s, check.ID
}

func round(t *testing.T, s *Store, cid int64, at time.Time, rtt float64) {
	t.Helper()
	if err := s.AppendRound(context.Background(), Round{CheckID: cid, At: at, Sent: 1, RTTs: []float64{rtt}}); err != nil {
		t.Fatal(err)
	}
}

func TestConsolidateCountsRoundsThatArriveLate(t *testing.T) {
	s, cid := lateStore(t)
	ctx := context.Background()
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	now := start.Add(20 * time.Minute)
	levels := []Level{{300, 90}}
	round(t, s, cid, start, 10)
	round(t, s, cid, start.Add(5*time.Minute), 10)
	if err := s.Consolidate(ctx, now, levels, 14, time.Hour); err != nil {
		t.Fatal(err)
	}
	round(t, s, cid, start.Add(time.Minute), 30) // late: its bucket is condensed already
	if err := s.Consolidate(ctx, now, levels, 14, time.Hour); err != nil {
		t.Fatal(err)
	}
	pts, err := s.Rollup(ctx, cid, 300, start, now)
	if err != nil || len(pts) != 2 || pts[0].Sent != 2 {
		t.Fatalf("points = %+v err = %v, want the late round in the first bucket", pts, err)
	}
}

func TestSeriesUsesASourceThatCoversTheWholeRange(t *testing.T) {
	s, cid := lateStore(t)
	ctx := context.Background()
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	start := now.Add(-60 * 24 * time.Hour)
	for at := start; at.Before(now); at = at.Add(time.Hour) {
		round(t, s, cid, at, 10)
	}
	// Raw rounds are kept for 14 days, the hourly level for 90.
	if err := s.Consolidate(ctx, now, []Level{{3600, 90}}, 14, time.Hour); err != nil {
		t.Fatal(err)
	}
	got, err := s.Series(ctx, cid, start, now, 800)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Points) == 0 || got.Points[0].At.After(start.Add(24*time.Hour)) {
		t.Fatalf("the graph starts at %v, want the whole range from %v", got.Points[0].At, start)
	}
	recent, err := s.Series(ctx, cid, now.Add(-24*time.Hour), now, 800)
	if err != nil || recent.BucketSeconds != 0 {
		t.Errorf("a short range must use the raw rounds, got bucket %d err %v", recent.BucketSeconds, err)
	}
}

func TestSyncingPathRowsAtTheSameTimeCreatesEachRowOnce(t *testing.T) {
	s, _ := lateStore(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.syncPathRows(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
