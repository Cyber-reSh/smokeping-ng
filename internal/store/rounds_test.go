package store

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var roundsStart = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func TestAppendRoundsSavesAllRoundsAndSortsTheValues(t *testing.T) {
	s := openTemp(t)
	a := mustCheck(t, s, mustTarget(t, s, 0, "host", "A", "192.0.2.1").ID)
	b := mustCheck(t, s, mustTarget(t, s, 0, "host", "B", "192.0.2.2").ID)
	err := s.AppendRounds(context.Background(), []Round{
		{CheckID: a.ID, At: roundsStart, Sent: 3, RTTs: []float64{30, 10, 20}},
		{CheckID: b.ID, At: roundsStart, Sent: 3, RTTs: []float64{5}},
		{CheckID: a.ID, At: roundsStart.Add(time.Minute), Sent: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Rounds(context.Background(), a.ID, roundsStart, roundsStart.Add(time.Hour))
	if err != nil || len(got) != 2 {
		t.Fatalf("rounds of A = %d, err %v, want 2", len(got), err)
	}
	if want := []float64{10, 20, 30}; len(got[0].RTTs) != 3 || got[0].RTTs[0] != want[0] || got[0].RTTs[2] != want[2] {
		t.Errorf("values = %v, want them sorted %v", got[0].RTTs, want)
	}
	if other, _ := s.Rounds(context.Background(), b.ID, roundsStart, roundsStart.Add(time.Hour)); len(other) != 1 {
		t.Errorf("rounds of B = %d, want 1", len(other))
	}
}

func TestLatestRoundsReturnsTheNewestFirst(t *testing.T) {
	s := openTemp(t)
	a := mustCheck(t, s, mustTarget(t, s, 0, "host", "A", "192.0.2.1").ID)
	b := mustCheck(t, s, mustTarget(t, s, 0, "host", "B", "192.0.2.2").ID)
	var all []Round
	for i := 0; i < 5; i++ {
		all = append(all, Round{CheckID: a.ID, At: roundsStart.Add(time.Duration(i) * time.Minute), Sent: 3, RTTs: []float64{float64(i)}})
	}
	all = append(all, Round{CheckID: b.ID, At: roundsStart.Add(time.Hour), Sent: 3})
	if err := s.AppendRounds(context.Background(), all); err != nil {
		t.Fatal(err)
	}
	got, err := s.LatestRounds(context.Background(), a.ID, 3)
	if err != nil || len(got) != 3 {
		t.Fatalf("latest = %d rounds, err %v, want 3", len(got), err)
	}
	if !got[0].At.Equal(roundsStart.Add(4*time.Minute)) || !got[2].At.Equal(roundsStart.Add(2*time.Minute)) || got[0].RTTs[0] != 4 {
		t.Errorf("latest = %v … %v, want the rounds of minutes 4 to 2", got[0].At, got[2].At)
	}
	if got[0].CheckID != a.ID {
		t.Errorf("check id = %d, want %d", got[0].CheckID, a.ID)
	}
}

func TestAppendRoundsSkipsInvalidRoundsButSavesTheRest(t *testing.T) {
	s := openTemp(t)
	c := mustCheck(t, s, mustTarget(t, s, 0, "host", "A", "192.0.2.1").ID)
	err := s.AppendRounds(context.Background(), []Round{
		{CheckID: c.ID, At: roundsStart, Sent: 2, RTTs: []float64{1, 2, 3}}, // more answers than packets
		{CheckID: c.ID, At: roundsStart.Add(time.Minute), Sent: 2, RTTs: []float64{1, 2}},
	})
	if err == nil || !strings.Contains(err.Error(), "3 answers for 2 packets") {
		t.Fatalf("err = %v, want a readable message about the impossible round", err)
	}
	if got, _ := s.Rounds(context.Background(), c.ID, roundsStart, roundsStart.Add(time.Hour)); len(got) != 1 {
		t.Errorf("rounds saved = %d, want only the valid one", len(got))
	}
}

func TestAppendRoundsReplacesTheSameCheckAndTime(t *testing.T) {
	s := openTemp(t)
	c := mustCheck(t, s, mustTarget(t, s, 0, "host", "A", "192.0.2.1").ID)
	for _, rtt := range []float64{10, 99} {
		if err := s.AppendRounds(context.Background(), []Round{{CheckID: c.ID, At: roundsStart, Sent: 1, RTTs: []float64{rtt}}}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.Rounds(context.Background(), c.ID, roundsStart, roundsStart.Add(time.Hour))
	if len(got) != 1 || got[0].RTTs[0] != 99 {
		t.Errorf("rounds = %+v, want the later round to replace the earlier one", got)
	}
}

func TestAppendRoundsWithoutRoundsIsAllowed(t *testing.T) {
	if err := openTemp(t).AppendRounds(context.Background(), nil); err != nil {
		t.Errorf("an empty batch is not an error: %v", err)
	}
}

// BenchmarkSaveRounds compares one transaction per round, written by eight checks at once, with batches.
func BenchmarkSaveRounds(b *testing.B) {
	setup := func(b *testing.B) (*Store, []int64) {
		s, err := Open(b.TempDir() + "/spng.db")
		if err != nil {
			b.Fatal(err)
		}
		b.Cleanup(func() { s.Close() })
		var ids []int64
		for i := 0; i < 64; i++ {
			tg, err := s.CreateTarget(context.Background(), Target{Kind: "host", Name: "h" + strconv.Itoa(i), Address: "192.0.2.1"})
			if err != nil {
				b.Fatal(err)
			}
			c, err := s.CreateCheck(context.Background(), Check{TargetID: tg.ID, Kind: "icmp", Enabled: true})
			if err != nil {
				b.Fatal(err)
			}
			ids = append(ids, c.ID)
		}
		return s, ids
	}
	rtts := make([]float64, 20)
	for i := range rtts {
		rtts[i] = float64(10 + i)
	}
	b.Run("one transaction per round, 8 writers", func(b *testing.B) {
		s, ids := setup(b)
		var wg sync.WaitGroup
		b.ResetTimer()
		for w := 0; w < 8; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := w; i < b.N; i += 8 {
					_ = s.AppendRound(context.Background(), Round{CheckID: ids[i%len(ids)], At: roundsStart.Add(time.Duration(i) * time.Second), Sent: 20, RTTs: rtts})
				}
			}(w)
		}
		wg.Wait()
	})
	b.Run("batches of 500 rounds", func(b *testing.B) {
		s, ids := setup(b)
		batch := make([]Round, 0, 500)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			batch = append(batch, Round{CheckID: ids[i%len(ids)], At: roundsStart.Add(time.Duration(i) * time.Second), Sent: 20, RTTs: rtts})
			if len(batch) == cap(batch) || i == b.N-1 {
				_ = s.AppendRounds(context.Background(), batch)
				batch = batch[:0]
			}
		}
	})
}
