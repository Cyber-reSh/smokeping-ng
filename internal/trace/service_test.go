package trace

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/store"
)

var svcT0 = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

type svcFixture struct {
	t     *testing.T
	st    *store.Store
	fake  *Fake
	svc   *Service
	clock time.Time
	mu    sync.Mutex
	rule  store.AlertRule
}

func svcValues(t *testing.T, kv map[string]string) config.Values {
	t.Helper()
	v, err := config.Load("", func(string) string { return "" }, kv)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func pathResult() Result {
	return Result{Address: "192.0.2.1", Reached: true, Hops: []Hop{
		{TTL: 1, Address: "10.0.0.1", Sent: 3, Received: 3, AvgMs: 1, MinMs: 1, MaxMs: 1},
		{TTL: 2, Address: "192.0.2.1", Sent: 3, Received: 3, AvgMs: 3, MinMs: 3, MaxMs: 3},
	}}
}

func newSvcFixture(t *testing.T, kv map[string]string) *svcFixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &svcFixture{t: t, st: st, fake: &Fake{Result: pathResult()}, clock: svcT0}
	f.svc = NewService(st, f.fake, svcValues(t, kv), func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.clock
	})
	t.Cleanup(f.svc.Close)
	return f
}

func (f *svcFixture) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clock = f.clock.Add(d)
}

func (f *svcFixture) host(name, addr string) store.Target {
	f.t.Helper()
	tg, err := f.st.CreateTarget(context.Background(), store.Target{Kind: store.KindHost, Name: name, Address: addr})
	if err != nil {
		f.t.Fatal(err)
	}
	return tg
}

// raised saves an alarm start in the history and returns it the way the engine hands it to the sink.
func (f *svcFixture) raised(tg store.Target) store.AlertEvent {
	f.t.Helper()
	ctx := context.Background()
	chk, err := f.checkOf(tg)
	if err != nil {
		f.t.Fatal(err)
	}
	if f.rule.ID == 0 {
		if f.rule, err = f.st.CreateAlertRule(ctx, store.AlertRule{Name: "Loss", Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1, Enabled: true}); err != nil {
			f.t.Fatal(err)
		}
	}
	rule := f.rule
	ev := store.AlertEvent{At: f.clock, Kind: store.EventRaised, RuleID: rule.ID, RuleName: rule.Name, TargetID: tg.ID, TargetName: tg.Name, Value: 50, Message: "Loss is 50 %."}
	id, err := f.st.RaiseAlert(ctx, store.AlertState{RuleID: rule.ID, CheckID: chk.ID, Since: f.clock, Value: 50, Message: ev.Message}, ev)
	if err != nil {
		f.t.Fatal(err)
	}
	ev.ID = id
	return ev
}

// checkOf returns the ping check of a host, creating it on first use.
func (f *svcFixture) checkOf(tg store.Target) (store.Check, error) {
	ctx := context.Background()
	if list, err := f.st.ListChecksForTarget(ctx, tg.ID); err != nil || len(list) > 0 {
		if len(list) > 0 {
			return list[0], err
		}
		return store.Check{}, err
	}
	return f.st.CreateCheck(ctx, store.Check{TargetID: tg.ID, Kind: "icmp", Enabled: true})
}

func (f *svcFixture) pendingCount() int {
	f.svc.mu.Lock()
	defer f.svc.mu.Unlock()
	return len(f.svc.pending)
}

func TestOnAlarmStoresTraceForEvent(t *testing.T) {
	f := newSvcFixture(t, map[string]string{"trace.max_hops": "12", "trace.probes_per_hop": "2", "trace.timeout_ms": "400", "trace.give_up_after_silent_hops": "4", "trace.resolve_names": "off"})
	tg := f.host("router", "192.0.2.1")
	ev := f.raised(tg)
	f.svc.OnAlarm(ev)
	text := f.svc.Summary(context.Background(), ev.ID, 5*time.Second)
	if !strings.HasPrefix(text, "Path to 192.0.2.1:") {
		t.Fatalf("the summary of the alarm: %q", text)
	}
	o := f.fake.LastOptions()
	if f.fake.LastAddress() != "192.0.2.1" || o.MaxHops != 12 || o.ProbesPerHop != 2 || o.Timeout != 400*time.Millisecond || o.GiveUpAfterSilentHops != 4 || o.ResolveNames {
		t.Errorf("the trace uses the settings: %q %+v", f.fake.LastAddress(), o)
	}
	tr, ok, err := f.st.TraceForEvent(context.Background(), ev.ID)
	if err != nil || !ok || tr.TargetID != tg.ID || tr.Source != "alarm" || tr.Status != "done" || !tr.Reached {
		t.Fatalf("stored trace: %+v %v %v", tr, ok, err)
	}
}

func TestOnAlarmIgnoresClearedAndDisabled(t *testing.T) {
	for name, kv := range map[string]map[string]string{
		"trace off":    {"trace.enabled": "off"},
		"on alarm off": {"trace.on_alarm": "off"},
	} {
		f := newSvcFixture(t, kv)
		ev := f.raised(f.host("router", "192.0.2.1"))
		f.svc.OnAlarm(ev)
		if f.pendingCount() != 0 || f.fake.CallCount() != 0 {
			t.Errorf("%s: an alarm must not start a trace", name)
		}
		if got := f.svc.Summary(context.Background(), ev.ID, 0); got != "" {
			t.Errorf("%s: no trace, no summary, got %q", name, got)
		}
	}
	f := newSvcFixture(t, nil)
	ev := f.raised(f.host("router", "192.0.2.1"))
	ev.Kind = store.EventCleared
	f.svc.OnAlarm(ev)
	if f.pendingCount() != 0 || f.fake.CallCount() != 0 {
		t.Error("an alarm that ends does not start a trace")
	}
}

func TestOnAlarmCooldownPerTarget(t *testing.T) {
	f := newSvcFixture(t, map[string]string{"trace.min_interval_seconds": "10"})
	a, b := f.host("a", "192.0.2.1"), f.host("b", "192.0.2.2")
	first := f.raised(a)
	f.svc.OnAlarm(first)
	f.svc.Summary(context.Background(), first.ID, 5*time.Second)

	f.advance(5 * time.Second)
	again := f.raised(a)
	f.svc.OnAlarm(again)
	if f.pendingCount() != 0 {
		t.Fatal("a second alarm of the same host within 10 seconds starts no trace")
	}
	other := f.raised(b)
	f.svc.OnAlarm(other)
	f.svc.Summary(context.Background(), other.ID, 5*time.Second)

	f.advance(6 * time.Second)
	later := f.raised(a)
	f.svc.OnAlarm(later)
	f.svc.Summary(context.Background(), later.ID, 5*time.Second)
	if f.fake.CallCount() != 3 {
		t.Fatalf("traces: %d, want 3 (first, other host, after the wait)", f.fake.CallCount())
	}
	if _, ok, _ := f.st.TraceForEvent(context.Background(), again.ID); ok {
		t.Error("the suppressed alarm has no trace")
	}
}

func TestZeroIntervalTracesEveryAlarm(t *testing.T) {
	f := newSvcFixture(t, map[string]string{"trace.min_interval_seconds": "0"})
	tg := f.host("a", "192.0.2.1")
	for i := 0; i < 2; i++ {
		ev := f.raised(tg)
		f.svc.OnAlarm(ev)
		f.svc.Summary(context.Background(), ev.ID, 5*time.Second)
	}
	if f.fake.CallCount() != 2 {
		t.Fatalf("traces: %d, want 2", f.fake.CallCount())
	}
}

func TestManualRunIgnoresCooldown(t *testing.T) {
	f := newSvcFixture(t, nil)
	tg := f.host("router", "192.0.2.1")
	ev := f.raised(tg)
	f.svc.OnAlarm(ev)
	f.svc.Summary(context.Background(), ev.ID, 5*time.Second)
	rec, err := f.svc.Run(context.Background(), tg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Source != "manual" || rec.AlertEventID != 0 || rec.ID == 0 || rec.Status != "done" || len(rec.Hops) != 2 || rec.TargetID != tg.ID {
		t.Fatalf("manual trace: %+v", rec)
	}
}

func TestConcurrencyLimit(t *testing.T) {
	f := newSvcFixture(t, map[string]string{"trace.max_concurrent": "1", "trace.min_interval_seconds": "0"})
	var running, peak, calls atomic.Int32
	gate := make(chan struct{})
	f.fake.Do = func(ctx context.Context, _ string, _ Options) (Result, error) {
		calls.Add(1)
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		select {
		case <-gate:
		case <-ctx.Done():
		}
		running.Add(-1)
		return pathResult(), nil
	}
	var events []store.AlertEvent
	var targets []store.Target
	for i := 0; i < 20; i++ {
		tg := f.host(fmt.Sprintf("h%d", i), fmt.Sprintf("192.0.2.%d", i+1))
		targets = append(targets, tg)
		ev := f.raised(tg)
		events = append(events, ev)
		f.svc.OnAlarm(ev)
	}
	waitFor(t, func() bool { return calls.Load() == 1 })
	time.Sleep(50 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("with a limit of 1 only one trace runs, %d started", calls.Load())
	}
	_, err := f.svc.Run(context.Background(), targets[0].ID)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "trace_busy" || !strings.Contains(err.Error(), "trace.max_concurrent") {
		t.Fatalf("the button asks to try again while all places are taken, got %v", err)
	}
	close(gate)
	for _, ev := range events {
		if f.svc.Summary(context.Background(), ev.ID, 10*time.Second) == "" {
			t.Fatalf("alarm %d never got its trace", ev.ID)
		}
	}
	if peak.Load() != 1 || calls.Load() != 20 {
		t.Fatalf("peak %d, traces %d; want 1 and 20", peak.Load(), calls.Load())
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the condition was not met in time")
}

func TestSummaryWaitsForPendingTrace(t *testing.T) {
	f := newSvcFixture(t, nil)
	release := make(chan struct{})
	f.fake.Do = func(context.Context, string, Options) (Result, error) {
		<-release
		return pathResult(), nil
	}
	ev := f.raised(f.host("router", "192.0.2.1"))
	f.svc.OnAlarm(ev)
	time.AfterFunc(100*time.Millisecond, func() { close(release) })
	if got := f.svc.Summary(context.Background(), ev.ID, 5*time.Second); !strings.HasPrefix(got, "Path to 192.0.2.1") {
		t.Fatalf("the summary waits for the trace and returns it, got %q", got)
	}
}

func TestSummaryGivesUpAfterTheWait(t *testing.T) {
	f := newSvcFixture(t, nil)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f.fake.Do = func(context.Context, string, Options) (Result, error) {
		<-release
		return pathResult(), nil
	}
	ev := f.raised(f.host("router", "192.0.2.1"))
	f.svc.OnAlarm(ev)
	start := time.Now()
	if got := f.svc.Summary(context.Background(), ev.ID, 50*time.Millisecond); got != "" {
		t.Fatalf("a trace that is not ready gives no summary, got %q", got)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("the summary must stop waiting at the given time")
	}
}

func TestSummaryOfAFailedTrace(t *testing.T) {
	f := newSvcFixture(t, nil)
	f.fake.Err = ErrNoPermission
	ev := f.raised(f.host("router", "192.0.2.1"))
	f.svc.OnAlarm(ev)
	got := f.svc.Summary(context.Background(), ev.ID, 5*time.Second)
	if !strings.HasPrefix(got, "The path could not be measured: ") || !strings.Contains(got, "NET_RAW") {
		t.Fatalf("a failed trace says why: %q", got)
	}
}

func TestFailedManualTraceIsReturnedAndKeptReadable(t *testing.T) {
	f := newSvcFixture(t, nil)
	f.fake.Err = ErrNoPermission
	tg := f.host("router", "192.0.2.1")
	_, err := f.svc.Run(context.Background(), tg.ID)
	if !errors.Is(err, ErrNoPermission) {
		t.Fatalf("the button returns the error, got %v", err)
	}
	list, err := f.svc.List(context.Background(), tg.ID, 5)
	if err != nil || len(list) != 1 || list[0].Status != "failed" || !strings.Contains(list[0].Error, "NET_RAW") {
		t.Fatalf("the failure is kept with a readable text: %+v %v", list, err)
	}
}

func TestRunRefusesFoldersAndSwitchedOff(t *testing.T) {
	f := newSvcFixture(t, nil)
	folder, err := f.st.CreateTarget(context.Background(), store.Target{Kind: store.KindFolder, Name: "Berlin"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Run(context.Background(), folder.ID)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "target_not_host" {
		t.Fatalf("a folder cannot be traced, got %v", err)
	}
	_, err = f.svc.Run(context.Background(), 4242)
	if err == nil {
		t.Fatal("an unknown target cannot be traced")
	}
	f.svc.SetValues(svcValues(t, map[string]string{"trace.enabled": "off"}))
	_, err = f.svc.Run(context.Background(), folder.ID)
	if !errors.As(err, &ae) || ae.Code != "trace_disabled" || !strings.Contains(err.Error(), "trace.enabled") {
		t.Fatalf("with the trace switched off the button says so, got %v", err)
	}
}

func TestTargetDeletedDuringTrace(t *testing.T) {
	f := newSvcFixture(t, nil)
	tg := f.host("router", "192.0.2.1")
	f.fake.Do = func(ctx context.Context, _ string, _ Options) (Result, error) {
		if err := f.st.DeleteTarget(ctx, tg.ID); err != nil {
			t.Error(err)
		}
		return pathResult(), nil
	}
	if _, err := f.svc.Run(context.Background(), tg.ID); err == nil {
		t.Fatal("a trace of a deleted host cannot be saved and says so")
	}
	list, _ := f.svc.List(context.Background(), tg.ID, 5)
	if len(list) != 0 {
		t.Fatalf("nothing is left of the deleted host: %+v", list)
	}

	// The same for an alarm: the pending entry is released and nothing hangs.
	tg2 := f.host("other", "192.0.2.2")
	ev := f.raised(tg2)
	f.fake.Do = func(ctx context.Context, _ string, _ Options) (Result, error) {
		_ = f.st.DeleteTarget(ctx, tg2.ID)
		return pathResult(), nil
	}
	f.svc.OnAlarm(ev)
	if got := f.svc.Summary(context.Background(), ev.ID, 5*time.Second); got != "" {
		t.Fatalf("no summary for a deleted host, got %q", got)
	}
	waitFor(t, func() bool { return f.pendingCount() == 0 })
}

func TestOwnSettingsOfTheCheckDecideTheIPVersion(t *testing.T) {
	f := newSvcFixture(t, map[string]string{"probe.icmp.ip_version": "4", "probe.icmp.source_address": "192.0.2.50"})
	plain := f.host("plain", "192.0.2.1")
	if _, err := f.svc.Run(context.Background(), plain.ID); err != nil {
		t.Fatal(err)
	}
	if o := f.fake.LastOptions(); o.IPVersion != 4 || o.SourceAddress != "192.0.2.50" {
		t.Fatalf("a host without own settings follows the global ping settings: %+v", o)
	}
	own := f.host("own", "2001:db8::1")
	if _, err := f.st.CreateCheck(context.Background(), store.Check{TargetID: own.ID, Kind: "icmp", Enabled: true, Settings: map[string]any{"ipVersion": "6", "sourceAddress": "2001:db8::99"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Run(context.Background(), own.ID); err != nil {
		t.Fatal(err)
	}
	if o := f.fake.LastOptions(); o.IPVersion != 6 || o.SourceAddress != "2001:db8::99" {
		t.Fatalf("the own settings of the check win: %+v", o)
	}
}

func TestStoredHopsAreMarkedWithTheSettings(t *testing.T) {
	f := newSvcFixture(t, map[string]string{"trace.highlight_loss_percent": "10"})
	f.fake.Result = Result{Address: "192.0.2.1", Reached: true, Hops: []Hop{
		{TTL: 1, Address: "10.0.0.1", Sent: 10, Received: 10},
		{TTL: 2, Address: "192.0.2.1", Sent: 10, Received: 8, LossPercent: 20},
	}}
	tg := f.host("router", "192.0.2.1")
	rec, err := f.svc.Run(context.Background(), tg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Hops[0].Notable || !rec.Hops[1].Notable {
		t.Fatalf("20 percent loss is notable with a limit of 10: %+v", rec.Hops)
	}
	got, err := f.svc.Get(context.Background(), rec.ID)
	if err != nil || !got.Hops[1].Notable || got.Hops[1].Note != "Loss from this hop on." {
		t.Fatalf("the marks are stored with the trace: %+v %v", got, err)
	}
}

func TestListIsNewestFirstAndUnknownNumberIsReadable(t *testing.T) {
	f := newSvcFixture(t, nil)
	tg := f.host("router", "192.0.2.1")
	var ids []int64
	for i := 0; i < 3; i++ {
		f.advance(time.Minute)
		rec, err := f.svc.Run(context.Background(), tg.ID)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, rec.ID)
	}
	list, err := f.svc.List(context.Background(), tg.ID, 2)
	if err != nil || len(list) != 2 || list[0].ID != ids[2] || list[1].ID != ids[1] {
		t.Fatalf("list: %+v %v", list, err)
	}
	if _, err := f.svc.Get(context.Background(), 999); !errors.Is(err, store.ErrTraceNotFound) {
		t.Fatalf("want trace_not_found, got %v", err)
	}
}

func TestMaintainPrunesAccordingToTheSetting(t *testing.T) {
	f := newSvcFixture(t, map[string]string{"trace.keep_days": "1"})
	tg := f.host("router", "192.0.2.1")
	ctx := context.Background()
	old, _ := f.st.SaveTrace(ctx, store.Trace{TargetID: tg.ID, At: svcT0.Add(-48 * time.Hour), Source: "manual", Address: "a", Status: "done", Hops: []byte("[]")})
	fresh, _ := f.st.SaveTrace(ctx, store.Trace{TargetID: tg.ID, At: svcT0.Add(-time.Hour), Source: "manual", Address: "a", Status: "done", Hops: []byte("[]")})
	f.svc.Maintain(ctx, svcT0)
	if _, err := f.st.GetTrace(ctx, old); err == nil {
		t.Error("the trace older than the retention is deleted")
	}
	if _, err := f.st.GetTrace(ctx, fresh); err != nil {
		t.Errorf("the recent trace stays: %v", err)
	}
}

func TestAnAlarmOnAnAgentRowTracesFromTheAgent(t *testing.T) {
	f := newSvcFixture(t, nil)
	ctx := context.Background()
	agent, err := f.st.CreatePath(ctx, store.Path{Name: "Office", Kind: store.PathAgent})
	if err != nil {
		t.Fatal(err)
	}
	tg := f.host("shop", "192.0.2.1")
	if _, err := f.st.CreateCheck(ctx, store.Check{TargetID: tg.ID, Kind: "icmp", Enabled: true, Selection: &store.PathSelection{Paths: []int64{agent.ID}}}); err != nil {
		t.Fatal(err)
	}
	var row store.Check
	all, _ := f.st.ListChecks(ctx)
	for _, c := range all {
		if c.PathID == agent.ID {
			row = c
		}
	}
	remote := &Fake{Result: Result{Address: "192.0.2.1", Reached: true, Hops: []Hop{{TTL: 1, Address: "198.51.100.1", Sent: 3, Received: 3}}}}
	var asked int64
	f.svc.SetAgentTracers(func(path int64) Tracer { asked = path; return remote })
	ev := f.raised(tg)
	ev.CheckID = row.ID
	f.svc.OnAlarm(ev)
	f.svc.Summary(ctx, ev.ID, 5*time.Second)
	tr, ok, err := f.st.TraceForEvent(ctx, ev.ID)
	if err != nil || !ok || tr.PathID != agent.ID || asked != agent.ID || remote.LastAddress() != "192.0.2.1" {
		t.Fatalf("trace = %+v %v %v, asked path %d; want the trace of the satellite", tr, ok, err, asked)
	}
	if f.fake.LastAddress() != "" {
		t.Errorf("the server traced %q itself", f.fake.LastAddress())
	}
}

func TestATraceToADeniedNetworkIsRefusedBeforeItRuns(t *testing.T) {
	for denied, addr := range map[string]string{"127.0.0.0/8": "127.0.0.1", "192.0.2.0/24": "192.0.2.7"} {
		f := newSvcFixture(t, map[string]string{"target.denied_networks": denied})
		ran := false
		f.fake.Do = func(context.Context, string, Options) (Result, error) { ran = true; return pathResult(), nil }
		tg := f.host("inside", addr)
		_, err := f.svc.Run(context.Background(), tg.ID)
		if !strings.Contains(fmt.Sprint(err), "target.denied_networks") {
			t.Errorf("%s: err = %v, want the refusal naming target.denied_networks", addr, err)
		}
		if ran {
			t.Errorf("%s: the tracer must not run for a denied address", addr)
		}
	}
}

type crashingTracer struct{}

func (crashingTracer) Trace(context.Context, string, Options) (Result, error) { panic("bug") }

func TestACrashingTraceFreesItsPlace(t *testing.T) {
	f := newSvcFixture(t, map[string]string{"trace.max_concurrent": "1"})
	ev := f.raised(f.host("router", "192.0.2.1"))
	f.svc.t = crashingTracer{}
	f.svc.OnAlarm(ev)
	if text := f.svc.Summary(context.Background(), ev.ID, 5*time.Second); text != "" {
		t.Errorf("summary = %q, want none", text)
	}
	if err := f.svc.acquire(false); err != nil {
		t.Errorf("the place of the crashed trace is still taken: %v", err)
	}
}
