package scheduler

import (
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/probe"
)

func TestAssessLateStartUsesTheSetting(t *testing.T) {
	stats := map[int64]checkStat{
		1: {step: 30 * time.Second, delay: 12 * time.Second, duration: time.Second, seen: true},
		2: {step: 30 * time.Second, delay: time.Second, duration: time.Second, seen: true},
	}
	now := start

	h := assess(stats, 100, settings(t, nil), now)
	if h.Late != 1 || h.MaxDelay != 12*time.Second {
		t.Fatalf("default 5 s: late=%d maxDelay=%v, want 1 and 12s", h.Late, h.MaxDelay)
	}
	if len(h.Problems) != 1 || !strings.Contains(h.Problems[0], "check.max_parallel") || !strings.Contains(h.Problems[0], "late") {
		t.Errorf("the problem text must name the cause and the next step: %v", h.Problems)
	}

	h = assess(stats, 100, settings(t, map[string]string{"health.late_start_seconds": "20"}), now)
	if h.Late != 0 || len(h.Problems) != 0 {
		t.Errorf("with a 20 s limit nothing is late, got late=%d problems=%v", h.Late, h.Problems)
	}
	h = assess(stats, 100, settings(t, map[string]string{"health.late_start_seconds": "1"}), now)
	if h.Late != 1 {
		t.Errorf("only the check with 12 s delay is later than 1 s, got late=%d, want 1", h.Late)
	}
}

func TestAssessSkippedRoundsExpireAfterTheWindow(t *testing.T) {
	now := start.Add(time.Hour)
	stats := map[int64]checkStat{
		1: {step: 30 * time.Second, seen: true, lastSkip: now.Add(-10 * time.Minute)},
		2: {step: 30 * time.Second, seen: true, lastSkip: now.Add(-40 * time.Minute)},
		3: {step: 30 * time.Second, seen: true},
	}
	for _, c := range []struct {
		window string
		want   int
	}{{"15", 1}, {"60", 2}, {"5", 0}} {
		h := assess(stats, 100, settings(t, map[string]string{"health.window_minutes": c.window}), now)
		if h.Skipping != c.want {
			t.Errorf("window %s min: %d checks skipping, want %d", c.window, h.Skipping, c.want)
		}
		if (c.want > 0) != (len(h.Problems) > 0) {
			t.Errorf("window %s min: problems %v do not match %d skipping checks", c.window, h.Problems, c.want)
		}
	}
}

func TestAssessUtilizationWarnsAtTheConfiguredShare(t *testing.T) {
	// Ten checks, each busy 15 s of its 30 s step, and 10 slots: every slot is busy half of the time.
	stats := map[int64]checkStat{}
	for i := int64(1); i <= 10; i++ {
		stats[i] = checkStat{step: 30 * time.Second, duration: 15 * time.Second, seen: true}
	}
	h := assess(stats, 10, settings(t, nil), start)
	if h.Utilization < 0.49 || h.Utilization > 0.51 {
		t.Fatalf("utilization = %v, want 0.5", h.Utilization)
	}
	if len(h.Problems) != 0 {
		t.Errorf("50 %% is below the default 80 %%: %v", h.Problems)
	}
	h = assess(stats, 10, settings(t, map[string]string{"health.utilization_warning_percent": "40"}), start)
	if len(h.Problems) != 1 || !strings.Contains(h.Problems[0], "50 %") {
		t.Errorf("a 40 %% limit must warn and name 50 %%: %v", h.Problems)
	}
	h = assess(stats, 5, settings(t, nil), start)
	if len(h.Problems) != 1 || !strings.Contains(h.Problems[0], "100 %") {
		t.Errorf("with 5 slots the load is 100 %%: %v", h.Problems)
	}
}

func TestAssessIgnoresChecksThatNeverRan(t *testing.T) {
	h := assess(map[int64]checkStat{1: {step: 30 * time.Second}}, 100, settings(t, nil), start)
	if h.Checks != 0 || len(h.Problems) != 0 {
		t.Errorf("a check without a round must not count: %+v", h)
	}
}

func TestSchedulerRecordsLateStartAndSkippedRounds(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, nil)
	c := e.addHost(t, "H", "192.0.2.1", 30)
	e.run(t)
	e.idle(t, 2)

	off := offsetFor(c.ID, 30*time.Second)
	e.clock.Advance(off) // exactly on the slot: not late
	waitFor(t, "first round", func() bool { return len(e.rounds(t, c.ID)) == 1 })
	e.idle(t, 2)
	if h := e.sched.Health(); h.Checks != 1 || h.Late != 0 || h.Skipping != 0 || len(h.Problems) != 0 {
		t.Fatalf("a round on time must be healthy: %+v", h)
	}

	e.clock.Advance(30*time.Second + 12*time.Second) // the next slot passes and the loop wakes 12 s late
	waitFor(t, "second round", func() bool { return len(e.rounds(t, c.ID)) == 2 })
	e.idle(t, 2)
	if h := e.sched.Health(); h.Late != 1 || h.Skipping != 0 {
		t.Fatalf("a round 12 s after its slot must be late and not skipped: %+v", h)
	}

	e.clock.Advance(5 * 30 * time.Second) // four slots are lost in between
	waitFor(t, "third round", func() bool { return len(e.rounds(t, c.ID)) == 3 })
	e.idle(t, 2)
	if h := e.sched.Health(); h.Skipping != 1 || len(h.Problems) == 0 {
		t.Fatalf("a jump over several steps must show as a skipped round: %+v", h)
	}
}

func TestHealthForgetsRemovedChecks(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, nil)
	c := e.addHost(t, "H", "192.0.2.1", 30)
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(30 * time.Second)
	waitFor(t, "a round", func() bool { return len(e.rounds(t, c.ID)) == 1 })
	if e.sched.Health().Checks != 1 {
		t.Fatal("the running check must be counted")
	}
	if err := e.st.DeleteTarget(t.Context(), c.TargetID); err != nil {
		t.Fatal(err)
	}
	if err := e.sched.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := e.sched.Health().Checks; n != 0 {
		t.Errorf("%d checks counted after the only check was removed, want 0", n)
	}
}

func TestHealthNamesTheProblemsOfOtherParts(t *testing.T) {
	e := newEnv(t, map[string]probe.Probe{"icmp": &probe.Fake{Results: []probe.Result{ok3}}}, nil)
	var problems []string
	e.sched.AddProblems(func() []string { return problems })
	if h := e.sched.Health(); len(h.Problems) != 0 {
		t.Fatalf("problems = %v, want none", h.Problems)
	}
	problems = []string{"The copy of the database failed: the disk is full."}
	if h := e.sched.Health(); len(h.Problems) != 1 || h.Problems[0] != problems[0] {
		t.Errorf("problems = %v, want the one of the other part", h.Problems)
	}
}
