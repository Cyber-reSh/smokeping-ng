package store

import (
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

// Measures the housekeeping and the disk space of a large installation. Run it by hand:
//
//	SPNG_MEASURE=10000 go test ./internal/store -run Measure -v
//
// SPNG_MEASURE_SPREAD_MS sets how far the round trip times of one round lie apart (default 1 ms).
func TestMeasureHousekeeping(t *testing.T) {
	checks, _ := strconv.Atoi(os.Getenv("SPNG_MEASURE"))
	if checks <= 0 {
		t.Skip("set SPNG_MEASURE to a number of checks")
	}
	path := filepath.Join(t.TempDir(), "spng.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	var ids []int64
	for i := range checks {
		h, err := s.CreateTarget(ctx, Target{Kind: KindHost, Name: "h" + strconv.Itoa(i), Address: "192.0.2.1"})
		if err != nil {
			t.Fatal(err)
		}
		c, err := s.CreateCheck(ctx, Check{TargetID: h.ID, Kind: "icmp", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	spread, err := strconv.ParseFloat(os.Getenv("SPNG_MEASURE_SPREAD_MS"), 64)
	if err != nil || spread <= 0 {
		spread = 1
	}
	const perCheck = 120 // one hour at a step of 30 s
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for r := range perCheck {
		batch := make([]Round, 0, len(ids))
		for _, id := range ids {
			rtts := make([]float64, 20)
			for i := range rtts {
				rtts[i] = 10 + spread*rand.Float64()
			}
			slices.Sort(rtts)
			batch = append(batch, Round{CheckID: id, At: start.Add(time.Duration(r) * 30 * time.Second), Sent: 20, RTTs: rtts})
		}
		if err := s.AppendRounds(ctx, batch); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d checks, %d rounds: %.1f bytes per round", checks, checks*perCheck, float64(info.Size())/float64(checks*perCheck))
	before := info.Size()
	levels := []Level{{300, 90}, {3600, 730}}
	for _, name := range []string{"first run", "run with nothing new"} {
		began := time.Now()
		if err := s.Consolidate(ctx, start.Add(time.Hour), levels, 14, time.Hour); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %v", name, time.Since(began).Round(time.Millisecond))
	}
	if _, err := s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var buckets int
	if err := s.db.QueryRow("SELECT count(*) FROM rollups").Scan(&buckets); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d condensed buckets: %.1f bytes per bucket", buckets, float64(after.Size()-before)/float64(max(buckets, 1)))
}
