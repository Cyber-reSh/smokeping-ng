package scheduler

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/store"
)

// crashing is a probe with a bug: it panics for one address and measures every other.
type crashing struct{ address string }

func (c crashing) Run(_ context.Context, address string, _ probe.Options) (probe.Result, error) {
	if address == c.address {
		var b []byte
		_ = b[3]
	}
	return ok3, nil
}

func TestACrashingCheckLeavesAGapAndTheOthersGoOn(t *testing.T) {
	e := newEnv(t, map[string]probe.Probe{"icmp": crashing{"192.0.2.9"}}, nil)
	bad, good := e.addHost(t, "Bad", "192.0.2.9", 60), e.addHost(t, "Good", "192.0.2.1", 60)
	e.run(t)
	for n := 1; n <= 2; n++ {
		e.idle(t, 3)
		e.clock.Advance(60 * time.Second)
		waitFor(t, "a round of the good check", func() bool { return len(e.rounds(t, good.ID)) == n })
	}
	if got := e.rounds(t, bad.ID); len(got) != 0 {
		t.Errorf("rounds of the crashing check = %+v, want a gap", got)
	}
	waitFor(t, "the reason at the check", func() bool {
		msg, ok := e.sched.LastError(bad.ID)
		return ok && strings.Contains(msg, "report")
	})
}

type crashingObserver struct{ maintained atomic.Int32 }

func (*crashingObserver) Observe(store.Round) { panic("alarm rule") }
func (o *crashingObserver) Maintain(context.Context, time.Time) {
	o.maintained.Add(1)
	panic("maintenance")
}

func TestACrashInTheAlarmsKeepsTheRoundsAndTheMaintenance(t *testing.T) {
	e := newEnv(t, map[string]probe.Probe{"icmp": &probe.Fake{Results: []probe.Result{ok3}}}, map[string]string{"retention.consolidate_interval_minutes": "1"})
	c := e.addHost(t, "H", "192.0.2.1", 60)
	obs := &crashingObserver{}
	e.sched.SetObserver(obs)
	e.run(t)
	for n := 1; n <= 2; n++ {
		e.idle(t, 2)
		e.clock.Advance(60 * time.Second)
		waitFor(t, "the round", func() bool { return len(e.rounds(t, c.ID)) == n })
		waitFor(t, "the maintenance", func() bool { return int(obs.maintained.Load()) == n })
	}
}

// breakRounds makes saving rounds fail until the returned function repairs it.
func (e *env) breakRounds(t *testing.T) func() {
	t.Helper()
	rename := func(from, to string) {
		if _, err := e.st.DB().Exec("ALTER TABLE " + from + " RENAME TO " + to); err != nil {
			t.Fatal(err)
		}
	}
	rename("rounds", "rounds_away")
	return func() { rename("rounds_away", "rounds") }
}

var quickWrites = map[string]string{"store.write_retries": "1", "store.write_retry_wait_ms": "10"}

func TestRoundsWaitUntilTheDatabaseTakesThem(t *testing.T) {
	e := newEnv(t, map[string]probe.Probe{"icmp": &probe.Fake{Results: []probe.Result{ok3}}}, quickWrites)
	c := e.addHost(t, "H", "192.0.2.1", 60)
	repair := e.breakRounds(t)
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "the problem in the health report", func() bool {
		return strings.Contains(strings.Join(e.sched.Health().Problems, " "), "cannot be saved")
	})
	time.Sleep(100 * time.Millisecond) // many more tries than store.write_retries
	repair()
	waitFor(t, "the round saved after the repair", func() bool { return len(e.rounds(t, c.ID)) == 1 })
	waitFor(t, "the health report without the problem", func() bool {
		return !strings.Contains(strings.Join(e.sched.Health().Problems, " "), "cannot be saved")
	})
}

func TestStoppingEndsWhileTheDatabaseFails(t *testing.T) {
	e := newEnv(t, map[string]probe.Probe{"icmp": &probe.Fake{Results: []probe.Result{ok3}}}, quickWrites)
	e.addHost(t, "H", "192.0.2.1", 60)
	e.breakRounds(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = e.sched.Run(ctx) }()
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "the failing write", func() bool {
		return strings.Contains(strings.Join(e.sched.Health().Problems, " "), "cannot be saved")
	})
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the scheduler does not stop while the database fails")
	}
}
