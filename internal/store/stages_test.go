package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestStagesAreStoredWithTheRoundAndRead(t *testing.T) {
	s := openTemp(t)
	c := mustCheck(t, s, mustTarget(t, s, 0, "host", "A", "192.0.2.1").ID)
	ctx := context.Background()
	err := s.AppendRounds(ctx, []Round{
		{CheckID: c.ID, At: roundsStart, Sent: 1, RTTs: []float64{30}, Stages: map[string]float64{"lookup": 10, "connect": 20}},
		{CheckID: c.ID, At: roundsStart.Add(time.Minute), Sent: 1, RTTs: []float64{50}, Stages: map[string]float64{"lookup": 30, "connect": 20, "tls": 5.126}},
		{CheckID: c.ID, At: roundsStart.Add(2 * time.Minute), Sent: 1, RTTs: []float64{5}}, // a check without stages
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.StageSeries(ctx, c.ID, roundsStart, roundsStart.Add(time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	if got.Rounds != 2 || len(got.Points) != 2 {
		t.Fatalf("series = %+v, want the two rounds that have stages", got)
	}
	if want := []string{"lookup", "connect", "tls"}; len(got.Stages) != 3 || got.Stages[0] != want[0] || got.Stages[1] != want[1] || got.Stages[2] != want[2] {
		t.Errorf("stages = %v, want %v in the order they happen", got.Stages, want)
	}
	if got.Median["lookup"] != 20 || got.Median["tls"] != 5.13 {
		t.Errorf("median = %v, want lookup 20 and tls 5.13", got.Median)
	}
}

func TestStageSeriesMergesRoundsIntoBuckets(t *testing.T) {
	s := openTemp(t)
	c := mustCheck(t, s, mustTarget(t, s, 0, "host", "A", "192.0.2.1").ID)
	ctx := context.Background()
	var rounds []Round
	for i := 0; i < 60; i++ {
		rounds = append(rounds, Round{CheckID: c.ID, At: roundsStart.Add(time.Duration(i) * time.Minute), Sent: 1, RTTs: []float64{10}, Stages: map[string]float64{"connect": float64(i)}})
	}
	if err := s.AppendRounds(ctx, rounds); err != nil {
		t.Fatal(err)
	}
	got, err := s.StageSeries(ctx, c.ID, roundsStart, roundsStart.Add(time.Hour), 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Points) > 7 || len(got.Points) < 5 || got.BucketSeconds == 0 {
		t.Errorf("points = %d, bucket = %ds, want about 6 merged points", len(got.Points), got.BucketSeconds)
	}
	if got.Rounds != 60 {
		t.Errorf("rounds = %d, want the 60 that were merged", got.Rounds)
	}
}

func TestPurgeStagesDeletesOnlyOldBreakdowns(t *testing.T) {
	s := openTemp(t)
	c := mustCheck(t, s, mustTarget(t, s, 0, "host", "A", "192.0.2.1").ID)
	ctx := context.Background()
	if err := s.AppendRounds(ctx, []Round{
		{CheckID: c.ID, At: roundsStart, Sent: 1, RTTs: []float64{1}, Stages: map[string]float64{"connect": 1}},
		{CheckID: c.ID, At: roundsStart.Add(48 * time.Hour), Sent: 1, RTTs: []float64{1}, Stages: map[string]float64{"connect": 1}},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := s.PurgeStages(ctx, roundsStart.Add(24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("purged %d, err %v, want 1", n, err)
	}
	got, _ := s.StageSeries(ctx, c.ID, roundsStart, roundsStart.Add(72*time.Hour), 10)
	if got.Rounds != 1 {
		t.Errorf("rounds = %d, want the newer breakdown to stay", got.Rounds)
	}
	// The rounds themselves stay.
	rounds, _ := s.Rounds(ctx, c.ID, roundsStart, roundsStart.Add(72*time.Hour))
	if len(rounds) != 2 {
		t.Errorf("rounds = %d, the purge must not touch them", len(rounds))
	}
}

// The purge runs every few minutes over millions of rows, so it has to find the old ones through the key.
func TestPurgeStagesReadsOnlyWhatItDeletes(t *testing.T) {
	s := openTemp(t)
	rows, err := s.db.Query("EXPLAIN QUERY PLAN "+purgeStages, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, "round_stages") && (!strings.HasPrefix(detail, "SEARCH") || !strings.Contains(detail, "at<?")) {
			t.Errorf("plan = %q, want a search by check and time", detail)
		}
	}
}
