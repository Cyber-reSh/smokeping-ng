package scheduler

import (
	"context"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/probe"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// delayProbe answers after a fixed pause and counts its runs, like a real ping round of a reachable host.
type delayProbe struct {
	pause time.Duration
	runs  atomic.Int64
}

func (d *delayProbe) Run(ctx context.Context, _ string, _ probe.Options) (probe.Result, error) {
	d.runs.Add(1)
	select {
	case <-time.After(d.pause):
	case <-ctx.Done():
	}
	return ok3, nil
}

// TestLoadManyChecks runs many checks on the real clock and reports whether the scheduler and the database keep up.
// It is opt-in because it takes a while: SPNG_LOAD_CHECKS=2000 go test ./internal/scheduler -run TestLoadManyChecks -v
// SPNG_LOAD_PAUSE_MS is the duration of one simulated round (default 4000, like 20 pings at 200 ms) and
// SPNG_LOAD_PARALLEL the value of check.max_parallel (default: the setting's own default).
func TestLoadManyChecks(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("SPNG_LOAD_CHECKS"))
	if n == 0 {
		t.Skip("set SPNG_LOAD_CHECKS to the number of checks to run this load test")
	}
	pauseMs, _ := strconv.Atoi(os.Getenv("SPNG_LOAD_PAUSE_MS"))
	if pauseMs == 0 {
		pauseMs = 4000
	}
	const step = 30

	dp := &delayProbe{pause: time.Duration(pauseMs) * time.Millisecond}
	kv := map[string]string{"check.step_seconds": strconv.Itoa(step)}
	parallel := os.Getenv("SPNG_LOAD_PARALLEL")
	if parallel != "" {
		kv["check.max_parallel"] = parallel
	}
	st, err := store.Open(t.TempDir() + "/load.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	for i := 0; i < n; i++ {
		tg, err := st.CreateTarget(ctx, store.Target{Kind: "host", Name: "h" + strconv.Itoa(i), Address: "192.0.2." + strconv.Itoa(i%250+1)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.CreateCheck(ctx, store.Check{TargetID: tg.ID, Kind: "icmp", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	sc := New(st, map[string]probe.Probe{"icmp": dp}, settings(t, kv), RealClock{})
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = sc.Run(runCtx) }()

	began := time.Now()
	time.Sleep(3*step*time.Second + 5*time.Second)
	h := sc.Health()
	cancel()
	<-done

	rounds := 0
	if all, err := st.ListChecks(ctx); err == nil {
		for _, c := range all {
			rs, _ := st.Rounds(ctx, c.ID, began.Add(-time.Minute), time.Now().Add(time.Minute))
			rounds += len(rs)
		}
	}
	t.Logf("checks=%d parallel=%d round=%dms: probe runs=%d stored rounds=%d, late=%d skipping=%d utilization=%.0f%%",
		n, h.MaxParallel, pauseMs, dp.runs.Load(), rounds, h.Late, h.Skipping, h.Utilization*100)
	for _, p := range h.Problems {
		t.Logf("problem: %s", p)
	}
}
