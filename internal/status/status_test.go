package status

import (
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/store"
)

var now = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// rounds builds rounds 30 s apart, newest first, each with the given number of answers out of sent.
func rounds(sent int, answers ...int) []store.Round {
	out := make([]store.Round, 0, len(answers))
	for i, n := range answers {
		r := store.Round{At: now.Add(-time.Duration(i+1) * 30 * time.Second), Sent: sent}
		for k := 0; k < n; k++ {
			r.RTTs = append(r.RTTs, float64(10+k))
		}
		out = append(out, r)
	}
	return out
}

var defaults = Limits{Rounds: 3, DegradedLoss: 5, DownLoss: 100, SlowMedianMs: 0, StaleSteps: 3}

func TestAHostThatAnswersEveryPingIsOK(t *testing.T) {
	got := Of(rounds(20, 20, 20, 20), true, now, 30*time.Second, defaults)
	if got.State != OK {
		t.Fatalf("state = %q, want ok", got.State)
	}
	if got.Loss == nil || *got.Loss != 0 || got.MedianMs == nil {
		t.Errorf("loss %v median %v, want 0 and a median", got.Loss, got.MedianMs)
	}
}

func TestAHostThatLosesEveryPingIsDown(t *testing.T) {
	got := Of(rounds(20, 0, 0, 0), true, now, 30*time.Second, defaults)
	if got.State != Down || got.Loss == nil || *got.Loss != 100 || got.MedianMs != nil {
		t.Fatalf("got %+v, want down at 100 %% loss without a median", got)
	}
}

func TestSomeLossIsDegraded(t *testing.T) {
	got := Of(rounds(20, 18, 20, 20), true, now, 30*time.Second, defaults) // 2 of 60 lost: 3.3 %
	if got.State != OK {
		t.Errorf("3.3 %% loss = %q, want ok below the limit of 5 %%", got.State)
	}
	got = Of(rounds(20, 14, 20, 20), true, now, 30*time.Second, defaults) // 6 of 60: 10 %
	if got.State != Degraded {
		t.Errorf("10 %% loss = %q, want degraded", got.State)
	}
}

func TestTheLimitsComeFromTheSettings(t *testing.T) {
	l := Limits{Rounds: 1, DegradedLoss: 20, DownLoss: 50, SlowMedianMs: 0, StaleSteps: 3}
	if got := Of(rounds(10, 6, 0, 0), true, now, 30*time.Second, l); got.State != Degraded {
		t.Errorf("only the newest round counts: 40 %% loss = %q, want degraded", got.State)
	}
	if got := Of(rounds(10, 5), true, now, 30*time.Second, l); got.State != Down {
		t.Errorf("50 %% loss with a down limit of 50 = %q, want down", got.State)
	}
	slow := Limits{Rounds: 3, DegradedLoss: 5, DownLoss: 100, SlowMedianMs: 5, StaleSteps: 3}
	if got := Of(rounds(20, 20, 20, 20), true, now, 30*time.Second, slow); got.State != Degraded {
		t.Errorf("median above the slow limit = %q, want degraded", got.State)
	}
}

func TestOldOrMissingRoundsGiveNoData(t *testing.T) {
	if got := Of(nil, true, now, 30*time.Second, defaults); got.State != NoData {
		t.Errorf("no rounds = %q, want nodata", got.State)
	}
	old := rounds(20, 20)
	old[0].At = now.Add(-2 * time.Minute) // older than 3 steps of 30 s
	if got := Of(old, true, now, 30*time.Second, defaults); got.State != NoData || got.At == nil {
		t.Errorf("stale round = %+v, want nodata with the time of the last round", got)
	}
}

func TestASwitchedOffCheckIsOff(t *testing.T) {
	if got := Of(rounds(20, 0, 0, 0), false, now, 30*time.Second, defaults); got.State != Off {
		t.Errorf("state = %q, want off", got.State)
	}
}

func TestWorstPicksTheMostSevereState(t *testing.T) {
	if got := Worst(OK, Off, Degraded, NoData); got != Degraded {
		t.Errorf("worst = %q, want degraded", got)
	}
	if got := Worst(Off, NoData, Down); got != Down {
		t.Errorf("worst = %q, want down", got)
	}
	if got := Worst(); got != NoData {
		t.Errorf("worst of nothing = %q, want nodata", got)
	}
}
