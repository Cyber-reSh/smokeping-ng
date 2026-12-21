package store

import (
	"context"
	"sync"
	"testing"
	"time"
)

// The rounds of a check that was deleted while they waited must not take the other rounds of the step with them.
func TestAppendRoundsLeavesOutDeletedChecks(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	c := mustCheck(t, s, mustTarget(t, s, 0, "host", "A", "192.0.2.1").ID)
	err := s.AppendRounds(ctx, []Round{
		{CheckID: c.ID + 1000, At: roundsStart, Sent: 1, RTTs: []float64{1}, Stages: map[string]float64{"connect": 1}},
		{CheckID: c.ID, At: roundsStart, Sent: 1, RTTs: []float64{2}, Stages: map[string]float64{"connect": 2}},
	})
	if err != nil {
		t.Fatalf("err = %v, want the round of the deleted check left out", err)
	}
	got, _ := s.Rounds(ctx, c.ID, roundsStart, roundsStart.Add(time.Hour))
	if len(got) != 1 || got[0].RTTs[0] != 2 {
		t.Errorf("rounds = %+v, want the round of the living check", got)
	}
}

// A transaction that reads first and writes then fails at once when another connection wrote in between, whatever
// busy_timeout says, unless it takes the write lock at its start.
func TestChangesSucceedWhileRoundsAreSaved(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	var hosts []int64
	var rounds []Round
	for _, name := range []string{"A", "B", "C", "D"} {
		h := mustTarget(t, s, 0, "host", name, "192.0.2.1")
		hosts = append(hosts, h.ID)
		rounds = append(rounds, Round{CheckID: mustCheck(t, s, h.ID).ID, Sent: 1, RTTs: []float64{1}})
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			for j := range rounds {
				rounds[j].At = roundsStart.Add(time.Duration(i) * time.Second)
			}
			if err := s.AppendRounds(ctx, rounds); err != nil {
				t.Errorf("saving rounds: %v", err)
				return
			}
		}
	}()
	failed := 0
	var first error
	for i := range 400 {
		if err := s.PlaceTarget(ctx, hosts[i%4], 0, (i*3)%4); err != nil {
			failed++
			if first == nil {
				first = err
			}
		}
	}
	close(stop)
	wg.Wait()
	if failed > 0 {
		t.Errorf("%d of 400 changes failed, the first with: %v", failed, first)
	}
}
