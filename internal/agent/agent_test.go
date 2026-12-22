package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/agenthub"
	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/trace"
)

var t0 = time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)

func TestBufferDropsRoundsOlderThanTheLimit(t *testing.T) {
	for _, hours := range []int{1, 24} {
		b := &Buffer{}
		b.Add(agenthub.Round{CheckID: 1, At: t0.Add(-time.Duration(hours)*time.Hour - time.Minute)})
		b.Add(agenthub.Round{CheckID: 1, At: t0.Add(-time.Duration(hours)*time.Hour + time.Minute)})
		b.Add(agenthub.Round{CheckID: 1, At: t0})
		if dropped := b.Trim(t0, time.Duration(hours)*time.Hour); dropped != 1 || b.Len() != 2 {
			t.Errorf("%d h: dropped %d, kept %d; want 1 dropped, 2 kept", hours, dropped, b.Len())
		}
	}
	b := &Buffer{}
	b.Add(agenthub.Round{CheckID: 1, At: t0})
	if dropped := b.Trim(t0.Add(time.Second), 0); dropped != 1 || b.Len() != 0 {
		t.Errorf("0 h keeps %d rounds, want none", b.Len())
	}
}

func TestFailedDeliveryMarksRoundsLate(t *testing.T) {
	b := &Buffer{}
	for i := 0; i < 5; i++ {
		b.Add(agenthub.Round{CheckID: int64(i), At: t0})
	}
	batch := b.Take(3)
	if len(batch) != 3 || b.Len() != 2 {
		t.Fatalf("took %d, left %d", len(batch), b.Len())
	}
	b.Return(batch)
	again := b.Take(10)
	if len(again) != 5 || !again[0].Late || !again[2].Late || again[3].Late || again[0].CheckID != 0 {
		t.Errorf("after a failed delivery = %+v, want the returned rounds first and marked late", again)
	}
}

// The variables carry the new name; the names of the time the satellite was called agent keep working, and the new
// name wins when both are set.
func TestEnvironmentNamesOfTheSatelliteAndTheFormerAgent(t *testing.T) {
	file := "server = https://spng.example.org\ntoken = spng_fromfile\n"
	env := map[string]string{"SPNG_SATELLITE_TOKEN": "spng_new", "SPNG_AGENT_TOKEN": "spng_old", "SPNG_AGENT_ALLOW": "192.0.2.0/24"}
	c, err := Parse(file, func(k string) string { return env[k] }, Config{})
	if err != nil {
		t.Fatal(err)
	}
	if c.Token != "spng_new" || len(c.Allow) != 1 {
		t.Errorf("config = %+v, want the token of the new name and the allow list of the former one", c)
	}
}

func TestConfigComesFromFileEnvironmentAndFlags(t *testing.T) {
	file := "# agent\nserver = https://spng.example.org/\ntoken = spng_fromfile\nallow = 10.0.0.0/8, 192.0.2.0/24\n"
	env := map[string]string{"SPNG_AGENT_TOKEN": "spng_fromenv"}
	c, err := Parse(file, func(k string) string { return env[k] }, Config{})
	if err != nil {
		t.Fatal(err)
	}
	if c.Server != "https://spng.example.org" || c.Token != "spng_fromenv" || len(c.Allow) != 2 {
		t.Errorf("config = %+v", c)
	}
	c, _ = Parse(file, func(string) string { return "" }, Config{Token: "spng_fromflag"})
	if c.Token != "spng_fromflag" {
		t.Errorf("flag must win: %+v", c)
	}
	for _, bad := range []struct{ file, want string }{
		{"server = ftp://x\ntoken = spng_a", "http"},
		{"server = https://x\ntoken = abc", "token"},
		{"server = https://x\ntoken = spng_a\nallow = 10.0.0.0", "CIDR"},
		{"token = spng_a", "server"},
		{"server = https://x\ntoken = spng_a\ncolour = blue", "colour"},
	} {
		if _, err := Parse(bad.file, func(string) string { return "" }, Config{}); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%q: %v, want an error naming %s", bad.file, err, bad.want)
		}
	}
}

func TestContentWritesWhatParseReads(t *testing.T) {
	in := Config{Server: "https://spng.example.org", Token: "spng_x", Allow: []string{"10.0.0.0/8"}}
	out, err := Parse(in.Content(), func(string) string { return "" }, Config{})
	if err != nil || out.Server != in.Server || out.Token != in.Token || len(out.Allow) != 1 {
		t.Errorf("round trip = %+v, %v", out, err)
	}
}

func TestAllowListRefusesOtherAddresses(t *testing.T) {
	g, err := LocalGuard([]string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if err := g(netip.MustParseAddr("192.0.2.7")); err != nil {
		t.Errorf("inside: %v", err)
	}
	if err := g(netip.MustParseAddr("198.51.100.1")); err == nil || !strings.Contains(err.Error(), "--allow") {
		t.Errorf("outside: %v, want a reason naming --allow", err)
	}
	f := &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond}}}}
	r := measure(context.Background(), map[string]probe.Probe{"icmp": f}, agenthub.Job{ID: 4, Kind: "icmp", Address: "198.51.100.1", Options: probe.Options{Count: 3}}, nil, g, nil, t0)
	if r.Sent != 0 || !strings.Contains(r.Problem, "--allow") || f.Calls() != 0 {
		t.Errorf("round = %+v after %d probes, want a gap with the reason and no ping", r, f.Calls())
	}
}

func TestMeasureTurnsProbeResultsIntoRounds(t *testing.T) {
	ok := &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{2 * time.Millisecond, 4 * time.Millisecond}}}}
	r := measure(context.Background(), map[string]probe.Probe{"icmp": ok}, agenthub.Job{ID: 4, Kind: "icmp", Address: "192.0.2.1", Options: probe.Options{Count: 3}}, nil, nil, nil, t0)
	if r.CheckID != 4 || !r.At.Equal(t0) || r.Sent != 3 || len(r.RTTs) != 2 || r.RTTs[1] != 4 || r.Problem != "" {
		t.Errorf("round = %+v", r)
	}
	unres := &probe.Fake{Err: probe.ErrHostUnresolvable}
	r = measure(context.Background(), map[string]probe.Probe{"icmp": unres}, agenthub.Job{ID: 4, Kind: "icmp", Address: "nowhere.invalid", Options: probe.Options{Count: 3}}, nil, nil, nil, t0)
	if r.Sent != 3 || len(r.RTTs) != 0 || r.Problem == "" {
		t.Errorf("unresolvable = %+v, want a fully lost round with the reason", r)
	}
	broken := &probe.Fake{Err: probe.ErrNoPermission}
	r = measure(context.Background(), map[string]probe.Probe{"icmp": broken}, agenthub.Job{ID: 4, Kind: "icmp", Options: probe.Options{Count: 3}}, nil, nil, nil, t0)
	if r.Sent != 0 || !strings.Contains(r.Problem, "ping") {
		t.Errorf("no rights = %+v, want a gap with the reason", r)
	}
	r = measure(context.Background(), map[string]probe.Probe{}, agenthub.Job{ID: 4, Kind: "smtp"}, nil, nil, nil, t0)
	if r.Sent != 0 || !strings.Contains(r.Problem, "smtp") {
		t.Errorf("unknown kind = %+v", r)
	}
}

type fakeServer struct {
	mu      sync.Mutex
	jobs    agenthub.Jobs
	jobsErr error
	pushErr error
	batches []agenthub.Batch
	traces  []agenthub.TraceResult
}

func (f *fakeServer) Jobs(ctx context.Context) (agenthub.Jobs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.jobs
	f.jobs.Traces = nil
	return j, f.jobsErr
}

func (f *fakeServer) Push(ctx context.Context, b agenthub.Batch) (agenthub.Accepted, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pushErr != nil {
		return agenthub.Accepted{}, f.pushErr
	}
	f.batches = append(f.batches, b)
	return agenthub.Accepted{Accepted: len(b.Rounds)}, nil
}

func (f *fakeServer) Trace(ctx context.Context, r agenthub.TraceResult) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.traces = append(f.traces, r)
	return nil
}

func (f *fakeServer) rounds() []agenthub.Round {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []agenthub.Round
	for _, b := range f.batches {
		out = append(out, b.Rounds...)
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRunnerMeasuresAtTheSlotsOfTheStepAndDelivers(t *testing.T) {
	srv := &fakeServer{jobs: agenthub.Jobs{PollSeconds: 15, PushSeconds: 10, BufferHours: 24,
		Jobs: []agenthub.Job{{ID: 7, Kind: "icmp", Address: "192.0.2.1", StepSeconds: 30, Options: probe.Options{Count: 3}}}}}
	clock := scheduler.NewFakeClock(t0)
	f := &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond}}}}
	r := NewRunner(srv, map[string]probe.Probe{"icmp": f}, &trace.Fake{}, nil, clock, "0.16.0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "poll, push and the check waiting", func() bool { return clock.PendingTimers() == 3 })
	clock.Advance(30 * time.Second)
	// The delivery due at +10 s fires in the same jump; it may take the round at once or find the buffer empty.
	waitFor(t, "the round measured", func() bool { return (r.buffered() == 1 || len(srv.rounds()) == 1) && clock.PendingTimers() == 3 })
	slot := scheduler.LatestSlot(clock.Now(), 30*time.Second, scheduler.OffsetFor(7, 30*time.Second))
	if len(srv.rounds()) == 0 {
		clock.Advance(10 * time.Second)
	}
	waitFor(t, "a round delivered", func() bool { return len(srv.rounds()) >= 1 })
	got := srv.rounds()[0]
	if got.CheckID != 7 || !got.At.Equal(slot) || got.Late {
		t.Errorf("round = %+v, want check 7 at its slot", got)
	}
	if srv.batches[0].Version != "0.16.0" {
		t.Errorf("batch version = %q", srv.batches[0].Version)
	}
}

func TestRoundsWaitWhileTheServerIsAwayAndArriveLate(t *testing.T) {
	srv := &fakeServer{pushErr: apperr.New("server_unreachable", "down", ""), jobs: agenthub.Jobs{PollSeconds: 15, PushSeconds: 10, BufferHours: 24,
		Jobs: []agenthub.Job{{ID: 7, Kind: "icmp", Address: "192.0.2.1", StepSeconds: 30, Options: probe.Options{Count: 3}}}}}
	clock := scheduler.NewFakeClock(t0)
	f := &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond}}}}
	r := NewRunner(srv, map[string]probe.Probe{"icmp": f}, &trace.Fake{}, nil, clock, "0.16.0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "loops waiting", func() bool { return clock.PendingTimers() == 3 })
	clock.Advance(30 * time.Second)
	waitFor(t, "the round in the buffer", func() bool { return r.buffered() == 1 && clock.PendingTimers() == 3 })
	clock.Advance(10 * time.Second) // a failed delivery
	waitFor(t, "loops waiting", func() bool { return clock.PendingTimers() == 3 })
	srv.mu.Lock()
	srv.pushErr = nil
	srv.mu.Unlock()
	clock.Advance(10 * time.Second)
	waitFor(t, "the late round delivered", func() bool { return len(srv.rounds()) >= 1 })
	if !srv.rounds()[0].Late {
		t.Errorf("round = %+v, want it marked late", srv.rounds()[0])
	}
}

func TestTheAgentRunsTracesAndAnswers(t *testing.T) {
	srv := &fakeServer{jobs: agenthub.Jobs{PollSeconds: 15, PushSeconds: 10, Traces: []agenthub.TraceJob{{ID: 3, Address: "192.0.2.1", Options: trace.Options{MaxHops: 5}}}}}
	clock := scheduler.NewFakeClock(t0)
	tr := &trace.Fake{Result: trace.Result{Address: "192.0.2.1", Reached: true}}
	r := NewRunner(srv, map[string]probe.Probe{}, tr, nil, clock, "0.16.0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "the trace answered", func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return len(srv.traces) == 1 })
	if srv.traces[0].ID != 3 || !srv.traces[0].Result.Reached || tr.LastOptions().MaxHops != 5 {
		t.Errorf("answer = %+v", srv.traces[0])
	}
}

func TestARefusedTokenIsLoggedAndPollingGoesOn(t *testing.T) {
	srv := &fakeServer{jobsErr: errors.New("The token of this satellite is not valid.")}
	clock := scheduler.NewFakeClock(t0)
	r := NewRunner(srv, map[string]probe.Probe{}, &trace.Fake{}, nil, clock, "0.16.0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "loops waiting", func() bool { return clock.PendingTimers() == 2 })
	if p := r.Problem(); !strings.Contains(p, "token") {
		t.Errorf("problem = %q, want the reason", p)
	}
}

func TestDeliveriesStayBelowTheLimitOfTheServer(t *testing.T) {
	srv := &fakeServer{jobs: agenthub.Jobs{Jobs: []agenthub.Job{}, BufferHours: 24, MaxBatchBytes: 3000}}
	r := NewRunner(srv, nil, nil, nil, scheduler.NewFakeClock(t0), "1")
	var wg sync.WaitGroup
	r.refresh(context.Background(), &wg)
	rtts := make([]float64, 50)
	for i := range rtts {
		rtts[i] = 12.3456789
	}
	for i := range 10 {
		r.buf.Add(agenthub.Round{CheckID: 7, At: t0.Add(time.Duration(i) * time.Second), Sent: 50, RTTs: rtts})
	}
	r.deliver(context.Background())
	total := 0
	for _, b := range srv.batches {
		raw, _ := json.Marshal(b)
		if len(raw) > 3000 {
			t.Errorf("a delivery of %d bytes, want at most 3000", len(raw))
		}
		total += len(b.Rounds)
	}
	if total != 10 || len(srv.batches) < 2 || r.buffered() != 0 {
		t.Errorf("%d rounds in %d deliveries, %d left; want all 10 in parts", total, len(srv.batches), r.buffered())
	}
}

func TestTheAllowListLeavesDNSChecksToTheResolver(t *testing.T) {
	g, err := LocalGuard([]string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	f := &probe.Fake{Results: []probe.Result{{Sent: 1, RTTs: []time.Duration{time.Millisecond}}}}
	// A DNS check asks its resolver for the name; the guard applies to the resolver inside the probe.
	r := measure(context.Background(), map[string]probe.Probe{"dns": f}, agenthub.Job{ID: 4, Kind: "dns", Address: "198.51.100.1", Options: probe.Options{Count: 1}}, nil, g, nil, t0)
	if f.Calls() != 1 || r.Sent != 1 || r.Problem != "" {
		t.Errorf("round = %+v after %d probes, want the probe to decide", r, f.Calls())
	}
}

func TestTheAgentRefusesTracesOutsideItsAllowedNetworks(t *testing.T) {
	srv := &fakeServer{jobs: agenthub.Jobs{PollSeconds: 15, PushSeconds: 10, Traces: []agenthub.TraceJob{{ID: 4, Address: "10.0.0.1", Options: trace.Options{MaxHops: 5}}}}}
	clock := scheduler.NewFakeClock(t0)
	tr := &trace.Fake{Result: trace.Result{Address: "10.0.0.1", Reached: true}}
	local, err := probe.NetworkGuard([]string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	r := NewRunner(srv, map[string]probe.Probe{}, tr, local, clock, "0.16.0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "the trace answered", func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return len(srv.traces) == 1 })
	if tr.CallCount() != 0 {
		t.Errorf("the satellite traced %s although its allow list holds only 192.0.2.0/24", tr.LastAddress())
	}
	if got := srv.traces[0]; got.ID != 4 || got.Result.Reached || !strings.Contains(got.Problem, "10.0.0.1") {
		t.Errorf("answer = %+v, want a problem naming the refused address", got)
	}
}

func TestTheAgentRefusesTracesOutsideTheServersAllowedNetworks(t *testing.T) {
	srv := &fakeServer{jobs: agenthub.Jobs{PollSeconds: 15, PushSeconds: 10, AllowedNetworks: []string{"192.0.2.0/24"}, Traces: []agenthub.TraceJob{{ID: 5, Address: "198.51.100.7"}}}}
	clock := scheduler.NewFakeClock(t0)
	tr := &trace.Fake{}
	r := NewRunner(srv, map[string]probe.Probe{}, tr, nil, clock, "0.16.0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "the trace answered", func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return len(srv.traces) == 1 })
	if tr.CallCount() != 0 || srv.traces[0].Problem == "" {
		t.Errorf("calls = %d, answer = %+v, want a refusal", tr.CallCount(), srv.traces[0])
	}
}

func TestTheAgentBoundsTheTraceOptionsOfTheServer(t *testing.T) {
	huge := trace.Options{MaxHops: 1000, ProbesPerHop: 500, Timeout: time.Hour, GiveUpAfterSilentHops: 999}
	srv := &fakeServer{jobs: agenthub.Jobs{PollSeconds: 15, PushSeconds: 10, Traces: []agenthub.TraceJob{{ID: 6, Address: "192.0.2.1", Options: huge}}}}
	clock := scheduler.NewFakeClock(t0)
	tr := &trace.Fake{Result: trace.Result{Address: "192.0.2.1", Reached: true}}
	r := NewRunner(srv, map[string]probe.Probe{}, tr, nil, clock, "0.16.0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitFor(t, "the trace answered", func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return len(srv.traces) == 1 })
	got := tr.LastOptions()
	if got.MaxHops != 64 || got.ProbesPerHop != 10 || got.Timeout != 10*time.Second || got.GiveUpAfterSilentHops != 30 {
		t.Errorf("options = %+v, want the upper bounds of the trace settings (64 hops, 10 probes, 10 s, 30 silent hops)", got)
	}
}

func TestBoundTraceFollowsTheRegistry(t *testing.T) {
	limits := traceLimits{maxHops: 8, probesPerHop: 2, timeout: 300 * time.Millisecond, silentHops: 3}
	got := limits.bound(trace.Options{MaxHops: 9, ProbesPerHop: 3, Timeout: time.Second, GiveUpAfterSilentHops: 4, SourceAddress: "192.0.2.9"})
	want := trace.Options{MaxHops: 8, ProbesPerHop: 2, Timeout: 300 * time.Millisecond, GiveUpAfterSilentHops: 3, SourceAddress: "192.0.2.9"}
	if got != want {
		t.Errorf("bound = %+v, want %+v", got, want)
	}
	if got := limits.bound(trace.Options{MaxHops: 5}); got.MaxHops != 5 || got.ProbesPerHop != 0 {
		t.Errorf("values inside the limits and zero values must stay: %+v", got)
	}
}

func TestALimitedRoundLeavesAGapWithTheReason(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond}}}}
	l := probe.NewLimiter(func() time.Time { return t0 })
	l.Set(2, 2, time.Second)
	job := agenthub.Job{ID: 4, Kind: "icmp", Address: "192.0.2.1", Options: probe.Options{Count: 2}}
	if r := measure(context.Background(), map[string]probe.Probe{"icmp": f}, job, nil, nil, l, t0); r.Problem != "" {
		t.Fatalf("the first round fits: %+v", r)
	}
	r := measure(context.Background(), map[string]probe.Probe{"icmp": f}, job, nil, nil, l, t0)
	if !strings.Contains(r.Problem, "target.max_packets_per_second") || r.Sent != 0 {
		t.Errorf("round = %+v, want a gap naming the limit", r)
	}
	if f.Calls() != 1 {
		t.Errorf("probe calls = %d, a limited round must not run", f.Calls())
	}
}

func TestMeasurePassesTheNoticeOnBesideTheAnswers(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond}, Notice: "The name server gives no answer."}}}
	r := measure(context.Background(), map[string]probe.Probe{"icmp": f}, agenthub.Job{ID: 4, Kind: "icmp", Address: "192.0.2.1", Options: probe.Options{Count: 3}}, nil, nil, nil, t0)
	if r.Notice != "The name server gives no answer." || r.Problem != "" || len(r.RTTs) != 1 {
		t.Errorf("round = %+v, want the answers with the notice and no problem", r)
	}
}
