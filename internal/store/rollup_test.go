package store

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

// base is aligned to 300 seconds, so 5-minute buckets start exactly at base.
var base = time.Unix(1_700_000_100, 0).UTC()

var level300 = []Level{{BucketSeconds: 300, RetentionDays: 90}}

func addRound(t *testing.T, s *Store, checkID int64, at time.Time, sent int, rtts ...float64) {
	t.Helper()
	if err := s.AppendRound(context.Background(), Round{CheckID: checkID, At: at, Sent: sent, RTTs: rtts}); err != nil {
		t.Fatal(err)
	}
}

func newCheck(t *testing.T, s *Store) int64 {
	t.Helper()
	return mustCheck(t, s, mustTarget(t, s, 0, "host", "H", "192.0.2.1").ID).ID
}

func almost(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestParseLevels(t *testing.T) {
	got, err := ParseLevels([]string{"3600:730", "300:90"})
	if err != nil || len(got) != 2 || got[0].BucketSeconds != 300 || got[1].RetentionDays != 730 {
		t.Fatalf("ParseLevels = %+v, %v (want ascending by bucket)", got, err)
	}
	for _, bad := range [][]string{{"300"}, {"300:90", "300:30"}, {"x:1"}, {"0:5"}, {}} {
		if _, err := ParseLevels(bad); err == nil {
			t.Errorf("%v must be rejected", bad)
		}
	}
}

func TestConsolidateAveragesEachRank(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	addRound(t, s, id, base, 3, 1, 2, 3)
	addRound(t, s, id, base.Add(30*time.Second), 3, 3, 4, 5)
	if err := s.Consolidate(ctx, base.Add(10*time.Minute), level300, 14, time.Hour); err != nil {
		t.Fatal(err)
	}
	pts, err := s.Rollup(ctx, id, 300, base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil || len(pts) != 1 {
		t.Fatalf("Rollup: %v, %d points", err, len(pts))
	}
	want := []float64{2, 3, 4}
	for i, w := range want {
		if !almost(pts[0].Ranks[i], w) {
			t.Fatalf("ranks = %v, want %v", pts[0].Ranks, want)
		}
	}
	if pts[0].Median == nil || !almost(*pts[0].Median, 3) {
		t.Errorf("median = %v, want 3", pts[0].Median)
	}
	if !pts[0].At.Equal(base) || pts[0].Sent != 6 {
		t.Errorf("At = %v Sent = %d", pts[0].At, pts[0].Sent)
	}
}

func TestConsolidateKeepsLossAsShareOfPackets(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	addRound(t, s, id, base, 20, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20) // no loss
	addRound(t, s, id, base.Add(30*time.Second), 20, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10)                     // 50 % loss
	if err := s.Consolidate(ctx, base.Add(10*time.Minute), level300, 14, time.Hour); err != nil {
		t.Fatal(err)
	}
	pts, _ := s.Rollup(ctx, id, 300, base, base.Add(time.Hour))
	if len(pts) != 1 || !almost(pts[0].Loss, 0.25) {
		t.Fatalf("loss = %+v, want 0.25", pts)
	}
}

func TestAllLostRoundGivesNilMedianAndValidJSON(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	addRound(t, s, id, base, 20) // everything lost
	series, err := s.Series(ctx, id, base.Add(-time.Hour), base.Add(time.Hour), 100)
	if err != nil || len(series.Points) != 1 {
		t.Fatalf("Series: %v, %+v", err, series)
	}
	p := series.Points[0]
	if p.Median != nil || p.Loss != 1 || len(p.Ranks) != 0 {
		t.Errorf("all-lost point wrong: %+v", p)
	}
	raw, err := json.Marshal(series)
	if err != nil {
		t.Fatalf("a series with an all-lost round must be JSON encodable: %v", err)
	}
	if strings.Contains(string(raw), "NaN") || !strings.Contains(string(raw), `"median":null`) {
		t.Errorf("JSON = %s", raw)
	}

	// Consolidating an all-lost bucket keeps the nil median as well.
	if err := s.Consolidate(ctx, base.Add(10*time.Minute), level300, 14, time.Hour); err != nil {
		t.Fatal(err)
	}
	pts, _ := s.Rollup(ctx, id, 300, base, base.Add(time.Hour))
	if len(pts) != 1 || pts[0].Median != nil || pts[0].Loss != 1 {
		t.Errorf("rolled-up all-lost bucket wrong: %+v", pts)
	}
}

func TestConsolidateSkipsOpenBucketAndIsIdempotent(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	addRound(t, s, id, base, 1, 10)
	addRound(t, s, id, base.Add(300*time.Second), 1, 20) // second bucket, still open at now = base+400s

	now := base.Add(400 * time.Second)
	for i := 0; i < 2; i++ { // second run must change nothing
		if err := s.Consolidate(ctx, now, level300, 14, time.Hour); err != nil {
			t.Fatal(err)
		}
		pts, _ := s.Rollup(ctx, id, 300, base, base.Add(time.Hour))
		if len(pts) != 1 || !pts[0].At.Equal(base) {
			t.Fatalf("run %d: only the closed bucket may be rolled up, got %+v", i+1, pts)
		}
	}
	if err := s.Consolidate(ctx, base.Add(700*time.Second), level300, 14, time.Hour); err != nil {
		t.Fatal(err)
	}
	pts, _ := s.Rollup(ctx, id, 300, base, base.Add(time.Hour))
	if len(pts) != 2 {
		t.Fatalf("after the second bucket closed there must be 2 points, got %d", len(pts))
	}
}

func TestRawDeletionHonorsRetentionSetting(t *testing.T) {
	for _, tc := range []struct {
		rawDays  int
		wantLeft int
	}{{2, 1}, {30, 2}} {
		s := openTemp(t)
		ctx := context.Background()
		id := newCheck(t, s)
		now := base.Add(10 * 24 * time.Hour)
		addRound(t, s, id, base, 1, 10)                // 10 days old
		addRound(t, s, id, now.Add(-time.Hour), 1, 11) // 1 hour old
		if err := s.Consolidate(ctx, now, level300, tc.rawDays, time.Hour); err != nil {
			t.Fatal(err)
		}
		rs, _ := s.Rounds(ctx, id, base.Add(-time.Hour), now.Add(time.Hour))
		if len(rs) != tc.wantLeft {
			t.Errorf("rawDays=%d: %d raw rounds left, want %d", tc.rawDays, len(rs), tc.wantLeft)
		}
	}
}

func TestRollupRetentionDeletesOldBuckets(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	addRound(t, s, id, base, 1, 10)
	if err := s.Consolidate(ctx, base.Add(time.Hour), []Level{{300, 1}}, 365, time.Hour); err != nil {
		t.Fatal(err)
	}
	if pts, _ := s.Rollup(ctx, id, 300, base, base.Add(time.Hour)); len(pts) != 1 {
		t.Fatalf("bucket must exist right after rolling up")
	}
	if err := s.Consolidate(ctx, base.Add(3*24*time.Hour), []Level{{300, 1}}, 365, time.Hour); err != nil {
		t.Fatal(err)
	}
	if pts, _ := s.Rollup(ctx, id, 300, base, base.Add(time.Hour)); len(pts) != 0 {
		t.Errorf("a bucket older than the retention must be deleted, got %d", len(pts))
	}
}

func seedSteadyRounds(t *testing.T, s *Store, id int64, from time.Time, days int) {
	t.Helper()
	// One round every 5 minutes: 288 per day, enough to compare the levels.
	for i := 0; i < days*288; i++ {
		addRound(t, s, id, from.Add(time.Duration(i)*300*time.Second), 3, 10, 11, 12)
	}
}

func TestSeriesPicksFinestSourceThatFitsMaxPoints(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	seedSteadyRounds(t, s, id, base, 30)
	end := base.Add(30 * 24 * time.Hour)
	levels := []Level{{300, 90}, {3600, 730}}
	if err := s.Consolidate(ctx, end.Add(time.Hour), levels, 365, time.Hour); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		maxPoints  int
		wantBucket int
	}{
		{20000, 0},   // raw rounds: 8640 points fit
		{9000, 0},    // still raw
		{8000, 3600}, // raw has 8640 points and does not fit; the 5-minute level has as many; 720 hourly points fit
		{1000, 3600},
	}
	for _, tc := range cases {
		got, err := s.Series(ctx, id, base, end, tc.maxPoints)
		if err != nil {
			t.Fatal(err)
		}
		if got.BucketSeconds != tc.wantBucket {
			t.Errorf("maxPoints=%d: bucket = %d, want %d", tc.maxPoints, got.BucketSeconds, tc.wantBucket)
		}
		if len(got.Points) > tc.maxPoints {
			t.Errorf("maxPoints=%d: got %d points", tc.maxPoints, len(got.Points))
		}
	}
}

func TestSeriesMergesWhenNothingFits(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	seedSteadyRounds(t, s, id, base, 2)
	got, err := s.Series(ctx, id, base, base.Add(2*24*time.Hour), 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Points) == 0 || len(got.Points) > 50 {
		t.Fatalf("expected at most 50 merged points, got %d", len(got.Points))
	}
	for _, p := range got.Points {
		if p.Median == nil || !almost(*p.Median, 11) {
			t.Fatalf("merged median must stay 11, got %v", p.Median)
		}
	}
}

func TestSeriesForUnknownCheckIsEmptyNotError(t *testing.T) {
	s := openTemp(t)
	got, err := s.Series(context.Background(), 12345, base, base.Add(time.Hour), 100)
	if err != nil || len(got.Points) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if b, _ := json.Marshal(got); !strings.Contains(string(b), `"points":[]`) {
		t.Errorf("an empty series must encode points as [], got %s", b)
	}
}

func TestSeriesReportsTheSizeOfMergedRollupPoints(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := newCheck(t, s)
	seedSteadyRounds(t, s, id, base, 30)
	end := base.Add(30 * 24 * time.Hour)
	if err := s.Consolidate(ctx, end.Add(time.Hour), []Level{{300, 90}, {3600, 730}}, 365, time.Hour); err != nil {
		t.Fatal(err)
	}
	got, err := s.Series(ctx, id, base, end, 100) // 720 hourly points merged by 8
	if err != nil {
		t.Fatal(err)
	}
	if got.BucketSeconds != 3600*8 || len(got.Points) > 100 {
		t.Errorf("bucket = %d with %d points, want 28800 with at most 100", got.BucketSeconds, len(got.Points))
	}
	if gap := got.Points[1].At.Sub(got.Points[0].At); gap != 8*time.Hour {
		t.Errorf("distance between points = %v, want the reported size of 8 hours", gap)
	}
}
