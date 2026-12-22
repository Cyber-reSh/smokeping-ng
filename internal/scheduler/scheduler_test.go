package scheduler

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/store"
)

// start is aligned to a full hour so the slots are easy to reason about.
var start = time.Unix(1_700_000_400, 0).UTC().Truncate(time.Hour)

type env struct {
	st    *store.Store
	clock *FakeClock
	sched *Scheduler
}

func settings(t *testing.T, kv map[string]string) config.Values {
	t.Helper()
	v, err := config.Load("", func(string) string { return "" }, kv)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func newEnv(t *testing.T, probes map[string]probe.Probe, kv map[string]string) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	clock := NewFakeClock(start)
	return &env{st: st, clock: clock, sched: New(st, probes, settings(t, kv), clock)}
}

func (e *env) addHost(t *testing.T, name, addr string, step int) store.Check {
	t.Helper()
	tg, err := e.st.CreateTarget(context.Background(), store.Target{Kind: "host", Name: name, Address: addr})
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.st.CreateCheck(context.Background(), store.Check{TargetID: tg.ID, Kind: "icmp", StepSeconds: step, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (e *env) run(t *testing.T) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = e.sched.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return cancel
}

// rounds returns the stored rounds of a check.
func (e *env) rounds(t *testing.T, id int64) []store.Round {
	t.Helper()
	rs, err := e.st.Rounds(context.Background(), id, start.Add(-time.Hour), start.Add(100*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", what)
}

// idle waits until every running check and the maintenance loop wait on a timer again.
func (e *env) idle(t *testing.T, timers int) {
	t.Helper()
	waitFor(t, "all loops waiting on their timers", func() bool { return e.clock.PendingTimers() == timers })
}

var ok3 = probe.Result{Sent: 3, RTTs: []time.Duration{10 * time.Millisecond, 12 * time.Millisecond, 11 * time.Millisecond}}

func TestRunWritesRoundPerStep(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, nil)
	c := e.addHost(t, "H", "192.0.2.1", 60)
	e.run(t)
	e.idle(t, 2) // one check plus the maintenance loop

	e.clock.Advance(60 * time.Second)
	waitFor(t, "first round", func() bool { return len(e.rounds(t, c.ID)) == 1 })
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "second round", func() bool { return len(e.rounds(t, c.ID)) == 2 })

	rs := e.rounds(t, c.ID)
	if got := rs[1].At.Sub(rs[0].At); got != 60*time.Second {
		t.Errorf("rounds are %v apart, want 60s", got)
	}
	if rs[0].Sent != 3 || len(rs[0].RTTs) != 3 || rs[0].RTTs[0] != 10 {
		t.Errorf("round content wrong: %+v", rs[0])
	}
}

func TestOffsetsSpreadChecksWithinStep(t *testing.T) {
	step := 30 * time.Second
	seen := map[time.Duration]bool{}
	for id := int64(1); id <= 100; id++ {
		off := offsetFor(id, step)
		if off < 0 || off >= step {
			t.Fatalf("offset %v outside [0, %v)", off, step)
		}
		seen[off] = true
	}
	if len(seen) < 95 {
		t.Errorf("only %d distinct offsets for 100 checks; checks would fire in lockstep", len(seen))
	}
}

func TestSlotMath(t *testing.T) {
	step, off := 30*time.Second, 7*time.Second
	now := start.Add(100 * time.Second) // slots are at 7, 37, 67, 97, 127 s after start
	if got := latestSlot(now, step, off); !got.Equal(start.Add(97 * time.Second)) {
		t.Errorf("latestSlot = %v", got.Sub(start))
	}
	if got := nextSlot(now, step, off); !got.Equal(start.Add(127 * time.Second)) {
		t.Errorf("nextSlot = %v", got.Sub(start))
	}
	onSlot := start.Add(97 * time.Second)
	if got := nextSlot(onSlot, step, off); !got.Equal(start.Add(127 * time.Second)) {
		t.Errorf("nextSlot on a slot must be strictly later, got %v", got.Sub(start))
	}
}

func TestClockJumpSkipsMissedRoundsInsteadOfBurst(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, nil)
	c := e.addHost(t, "H", "192.0.2.1", 30)
	e.run(t)
	e.idle(t, 2)

	e.clock.Advance(10 * 30 * time.Second) // the machine slept for ten steps
	waitFor(t, "one round after the jump", func() bool { return len(e.rounds(t, c.ID)) == 1 })
	e.idle(t, 2)
	time.Sleep(50 * time.Millisecond)
	if n := len(e.rounds(t, c.ID)); n != 1 {
		t.Fatalf("%d rounds after a jump over ten steps, want exactly 1 (no catching up)", n)
	}
	if f.Calls() != 1 {
		t.Errorf("probe ran %d times, want 1", f.Calls())
	}
}

// routeProbe sends each address to its own probe, so tests can give two checks different behaviour.
type routeProbe map[string]probe.Probe

func (r routeProbe) Run(ctx context.Context, addr string, o probe.Options) (probe.Result, error) {
	return r[addr].Run(ctx, addr, o)
}

func TestNoPermissionErrorDoesNotStopOthers(t *testing.T) {
	broken := &probe.Fake{Err: probe.ErrNoPermission}
	good := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": routeProbe{"192.0.2.1": broken, "192.0.2.2": good}}, nil)
	a := e.addHost(t, "A", "192.0.2.1", 30)
	b := e.addHost(t, "B", "192.0.2.2", 30)
	e.run(t)
	e.idle(t, 3)

	e.clock.Advance(30 * time.Second)
	waitFor(t, "B measured", func() bool { return len(e.rounds(t, b.ID)) == 1 })
	waitFor(t, "A reported its problem", func() bool { msg, _ := e.sched.LastError(a.ID); return msg != "" })
	if n := len(e.rounds(t, a.ID)); n != 0 {
		t.Errorf("a local problem must leave a gap, not a fake all-lost round; got %d rounds", n)
	}
	msg, _ := e.sched.LastError(a.ID)
	if !strings.Contains(msg, "send pings") {
		t.Errorf("the stored problem must be the readable message, got %q", msg)
	}
	e.idle(t, 3)
	e.clock.Advance(30 * time.Second)
	waitFor(t, "B measured again", func() bool { return len(e.rounds(t, b.ID)) == 2 })
}

func TestUnresolvableHostStoresAllLostRound(t *testing.T) {
	f := &probe.Fake{Err: apperr.New("host_unresolvable", `The name "x" could not be resolved.`, "Check the spelling.")}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, map[string]string{"probe.icmp.count": "7"})
	c := e.addHost(t, "H", "x.example", 30)
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(30 * time.Second)
	waitFor(t, "round", func() bool { return len(e.rounds(t, c.ID)) == 1 })
	r := e.rounds(t, c.ID)[0]
	if r.Sent != 7 || len(r.RTTs) != 0 || r.Loss() != 1 {
		t.Errorf("an unresolvable target is unreachable: want 7 sent and all lost, got %+v", r)
	}
	if msg, _ := e.sched.LastError(c.ID); !strings.Contains(msg, "could not be resolved") {
		t.Errorf("the reason must stay visible, got %q", msg)
	}
}

func TestStepFromSettingAndFromCheck(t *testing.T) {
	for _, tc := range []struct {
		setting string
		check   int
		want    time.Duration
	}{
		{"", 0, 30 * time.Second},
		{"45", 0, 45 * time.Second},
		{"45", 60, 60 * time.Second},
		{"", 10, 10 * time.Second},
	} {
		kv := map[string]string{}
		if tc.setting != "" {
			kv["check.step_seconds"] = tc.setting
		}
		if got := stepFor(store.Check{StepSeconds: tc.check}, settings(t, kv)); got != tc.want {
			t.Errorf("setting=%q check=%d: step = %v, want %v", tc.setting, tc.check, got, tc.want)
		}
	}
}

func TestReloadAddsNewAndStopsRemovedChecks(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, nil)
	a := e.addHost(t, "A", "192.0.2.1", 30)
	e.run(t)
	e.idle(t, 2)

	b := e.addHost(t, "B", "192.0.2.2", 30)
	if err := e.sched.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.idle(t, 3)
	e.clock.Advance(30 * time.Second)
	waitFor(t, "both measured", func() bool { return len(e.rounds(t, a.ID)) == 1 && len(e.rounds(t, b.ID)) == 1 })

	tgs, _ := e.st.ListTargets(context.Background())
	for _, tg := range tgs {
		if tg.Name == "A" {
			_ = e.st.DeleteTarget(context.Background(), tg.ID)
		}
	}
	if err := e.sched.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.idle(t, 2) // the removed check no longer waits
}

// slowProbe records how many runs overlap.
type slowProbe struct {
	current, peak atomic.Int32
	release       chan struct{}
}

func (s *slowProbe) Run(ctx context.Context, _ string, _ probe.Options) (probe.Result, error) {
	n := s.current.Add(1)
	for {
		p := s.peak.Load()
		if n <= p || s.peak.CompareAndSwap(p, n) {
			break
		}
	}
	select {
	case <-s.release:
	case <-ctx.Done():
	}
	s.current.Add(-1)
	return ok3, nil
}

func TestMaxParallelLimitsRunningProbes(t *testing.T) {
	for _, limit := range []string{"2", "4"} {
		sp := &slowProbe{release: make(chan struct{})}
		e := newEnv(t, map[string]probe.Probe{"icmp": sp}, map[string]string{"check.max_parallel": limit})
		for i := 0; i < 8; i++ {
			e.addHost(t, string(rune('A'+i)), "192.0.2."+string(rune('1'+i)), 30)
		}
		e.run(t)
		e.idle(t, 9)
		e.clock.Advance(30 * time.Second)
		want := int32(2)
		if limit == "4" {
			want = 4
		}
		waitFor(t, "limit reached", func() bool { return sp.current.Load() == want })
		time.Sleep(50 * time.Millisecond)
		if peak := sp.peak.Load(); peak != want {
			t.Errorf("max_parallel=%s: %d probes ran at once, want %d", limit, peak, want)
		}
		close(sp.release)
	}
}

func TestMaintenanceConsolidatesAndDeletesOldRounds(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, map[string]string{
		"retention.consolidate_interval_minutes": "10",
		"retention.raw_days":                     "1",
		"retention.rollups":                      "300:90",
	})
	c := e.addHost(t, "H", "192.0.2.1", 30)
	old := start.Add(-3 * 24 * time.Hour)
	for i := 0; i < 4; i++ {
		_ = e.st.AppendRound(context.Background(), store.Round{CheckID: c.ID, At: old.Add(time.Duration(i) * time.Minute), Sent: 3, RTTs: []float64{10, 11, 12}})
	}
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(10 * time.Minute)
	// The rollups are written first and the raw rounds deleted afterwards: wait for both.
	waitFor(t, "rollup written and old raw rounds gone", func() bool {
		pts, _ := e.st.Rollup(context.Background(), c.ID, 300, old.Add(-time.Hour), old.Add(time.Hour))
		rs, _ := e.st.Rounds(context.Background(), c.ID, old.Add(-time.Hour), old.Add(time.Hour))
		return len(pts) > 0 && len(rs) == 0
	})
}

func TestUnknownProbeKindIsReportedNotRun(t *testing.T) {
	e := newEnv(t, map[string]probe.Probe{}, nil)
	c := e.addHost(t, "H", "192.0.2.1", 30)
	e.run(t)
	waitFor(t, "problem reported", func() bool { msg, _ := e.sched.LastError(c.ID); return msg != "" })
	if msg, _ := e.sched.LastError(c.ID); !strings.Contains(msg, "icmp") {
		t.Errorf("message must name the unknown check kind: %q", msg)
	}
}

func TestWriterSavesEveryQueuedRoundInBatchesAndOnStop(t *testing.T) {
	e := newEnv(t, map[string]probe.Probe{"icmp": &probe.Fake{}}, nil)
	c := e.addHost(t, "A", "192.0.2.1", 30)
	queue := make(chan store.Round, 50)
	stop := make(chan struct{})
	for i := 0; i < 11; i++ {
		queue <- store.Round{CheckID: c.ID, At: start.Add(time.Duration(i) * time.Minute), Sent: 3, RTTs: []float64{3, 1, 2}}
	}
	e.sched.writerWG.Add(1)
	go e.sched.writer(queue, stop, 4, 0, 0)
	close(stop)
	e.sched.writerWG.Wait()
	if got := len(e.rounds(t, c.ID)); got != 11 {
		t.Fatalf("stored rounds = %d, want all 11 although the batch size is 4", got)
	}
}

func TestRoundsAreSavedWhileTheQueueIsSmallerThanTheNumberOfChecks(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, map[string]string{"store.write_queue_rounds": "100", "store.write_batch_rounds": "7"})
	var ids []int64
	for i := 0; i < 250; i++ {
		ids = append(ids, e.addHost(t, "host"+strconv.Itoa(i), "192.0.2."+strconv.Itoa(i%250+1), 30).ID)
	}
	e.run(t)
	e.idle(t, len(ids)+1)
	e.clock.Advance(30 * time.Second)
	waitFor(t, "every check saved its round", func() bool {
		for _, id := range ids {
			if len(e.rounds(t, id)) != 1 {
				return false
			}
		}
		return true
	})
}

func TestStoppingSavesTheRoundsThatAreFinished(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, nil)
	var ids []int64
	for i := 0; i < 20; i++ {
		ids = append(ids, e.addHost(t, "host"+strconv.Itoa(i), "192.0.2."+strconv.Itoa(i+1), 30).ID)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = e.sched.Run(ctx) }()
	e.idle(t, len(ids)+1)
	e.clock.Advance(30 * time.Second)
	// A probe that was called has not returned yet, and a round counts as finished once its probe returned
	// before the stop. The health counts a check from that moment on.
	waitFor(t, "all probes returned", func() bool { return f.Calls() == len(ids) && e.sched.Health().Checks == len(ids) })
	cancel()
	<-done
	saved := 0
	for _, id := range ids {
		saved += len(e.rounds(t, id))
	}
	if saved != len(ids) {
		t.Errorf("saved rounds = %d, want %d: a round that finished before stopping must not be lost", saved, len(ids))
	}
}

func TestProbeOptionsCarryTheCacheAndBufferSettings(t *testing.T) {
	e := newEnv(t, map[string]probe.Probe{"icmp": &probe.Fake{}}, map[string]string{
		"probe.icmp.dns_cache_seconds": "77", "probe.icmp.receive_buffer_kb": "512",
		"probe.icmp.dns_timeout_ms": "1500", "probe.icmp.dns_outage_hours": "3",
	})
	o, err := e.sched.options("icmp", "192.0.2.1", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if o.ResolveCacheTTL != 77*time.Second || o.ReceiveBufferBytes != 512*1024 {
		t.Errorf("options = %+v, want 77 s name cache and a 512 KiB buffer", o)
	}
	if o.ResolveTimeout != 1500*time.Millisecond || o.LastKnownFor != 3*time.Hour {
		t.Errorf("options = %+v, want 1.5 s for the name server and 3 h for the last known address", o)
	}
}

type recordingObserver struct {
	mu       sync.Mutex
	rounds   []store.Round
	maintain atomic.Int32
}

func (o *recordingObserver) Observe(r store.Round) {
	o.mu.Lock()
	o.rounds = append(o.rounds, r)
	o.mu.Unlock()
}
func (o *recordingObserver) Maintain(context.Context, time.Time) { o.maintain.Add(1) }
func (o *recordingObserver) count() int                          { o.mu.Lock(); defer o.mu.Unlock(); return len(o.rounds) }

func TestObserverSeesEveryRoundAndTheMaintenanceRuns(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, map[string]string{"retention.consolidate_interval_minutes": "7"})
	c := e.addHost(t, "A", "192.0.2.1", 30)
	obs := &recordingObserver{}
	e.sched.SetObserver(obs)
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(30 * time.Second)
	waitFor(t, "the observer saw the round", func() bool { return obs.count() == 1 })
	obs.mu.Lock()
	got := obs.rounds[0]
	obs.mu.Unlock()
	if got.CheckID != c.ID || got.Sent != 3 || len(got.RTTs) != 3 {
		t.Errorf("observed round = %+v, want the 3 answers of check %d", got, c.ID)
	}
	e.clock.Advance(7 * time.Minute)
	waitFor(t, "the maintenance told the observer", func() bool { return obs.maintain.Load() >= 1 })
}

func TestChecksMeasureWithTheirOwnPingSettings(t *testing.T) {
	plain := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": plain}, map[string]string{"probe.icmp.count": "12", "probe.icmp.packet_size": "64"})
	c := e.addHost(t, "Own", "192.0.2.5", 60)
	if _, err := e.st.UpdateCheck(context.Background(), c.ID, store.CheckUpdate{Settings: &map[string]any{"count": 5, "packetSize": 900, "ipVersion": "4", "sourceAddress": "192.0.2.77"}}); err != nil {
		t.Fatal(err)
	}
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "a round", func() bool { return plain.Calls() == 1 })
	o := plain.LastOptions()
	if o.Count != 5 || o.PacketSize != 900 || o.IPVersion != 4 || o.SourceAddress != "192.0.2.77" {
		t.Errorf("options = %+v, want the own settings of the check", o)
	}
	if o.PacketInterval != 200*time.Millisecond {
		t.Errorf("the interval still follows the setting, got %v", o.PacketInterval)
	}
}

func TestAChangedPingSettingTakesEffectAfterReload(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, map[string]probe.Probe{"icmp": f}, map[string]string{"probe.icmp.packet_size": "64"})
	c := e.addHost(t, "A", "192.0.2.5", 60)
	e.run(t)
	e.idle(t, 2)
	if _, err := e.st.UpdateCheck(context.Background(), c.ID, store.CheckUpdate{Settings: &map[string]any{"packetSize": 1000}}); err != nil {
		t.Fatal(err)
	}
	if err := e.sched.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // the old loop stops and the new one sets its timer in their own goroutines
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "a round", func() bool { return f.Calls() >= 1 })
	if n := f.LastOptions().PacketSize; n != 1000 {
		t.Errorf("packet size = %d, want the changed 1000", n)
	}
}
