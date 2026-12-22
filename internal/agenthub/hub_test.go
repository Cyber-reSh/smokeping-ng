package agenthub

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/store"
	"github.com/brightcolor/spng/internal/trace"
)

var t0 = time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)

type fakeOptions struct{}

func (fakeOptions) JobOptions(kind, address string, settings map[string]any) (probe.Options, error) {
	return probe.Options{Count: 5, Timeout: time.Second}, nil
}

type heard struct {
	mu     sync.Mutex
	rounds []store.Round
}

func (h *heard) Observe(r store.Round) {
	h.mu.Lock()
	h.rounds = append(h.rounds, r)
	h.mu.Unlock()
}

type fixture struct {
	t      *testing.T
	st     *store.Store
	hub    *Hub
	now    time.Time
	obs    *heard
	events []store.AlertEvent
	agent  store.Path
	host   store.Target
}

func newFixture(t *testing.T, kv map[string]string) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	vals, err := config.Load("", func(string) string { return "" }, kv)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, st: st, now: t0, obs: &heard{}}
	f.hub = New(st, fakeOptions{}, vals, func() time.Time { return f.now })
	f.hub.SetObserver(f.obs)
	f.hub.SetSink(func(ev store.AlertEvent) { f.events = append(f.events, ev) })
	ctx := context.Background()
	if f.agent, err = st.CreatePath(ctx, store.Path{Name: "Office", Kind: store.PathAgent}); err != nil {
		t.Fatal(err)
	}
	if f.host, err = st.CreateTarget(ctx, store.Target{Kind: store.KindHost, Name: "shop", Address: "192.0.2.1"}); err != nil {
		t.Fatal(err)
	}
	return f
}

// check adds a check on the host that measures from the server and over the agent and returns the row of the agent.
func (f *fixture) check(kind string, settings map[string]any) (store.Check, store.Check) {
	f.t.Helper()
	ctx := context.Background()
	c, err := f.st.CreateCheck(ctx, store.Check{TargetID: f.host.ID, Kind: kind, Enabled: true, Settings: settings,
		Selection: &store.PathSelection{Paths: []int64{store.ServerPathID, f.agent.ID}}})
	if err != nil {
		f.t.Fatal(err)
	}
	all, _ := f.st.ListChecks(ctx)
	for _, row := range all {
		if row.ParentID == c.ID && row.PathID == f.agent.ID {
			return c, row
		}
	}
	f.t.Fatal("no row for the satellite")
	return c, store.Check{}
}

func (f *fixture) path() store.Path {
	p, err := f.st.GetPath(context.Background(), f.agent.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func TestJobsListTheRowsOfTheAgent(t *testing.T) {
	f := newFixture(t, map[string]string{"satellite.poll_seconds": "20", "target.allowed_networks": "192.0.2.0/24", "target.denied_networks": "192.0.2.128/25, 127.0.0.0/8",
		"target.max_packets_per_second": "7", "target.max_connections_per_second": "3", "target.rate_window_seconds": "30", "target.dns_cache_seconds": "77"})
	_, row := f.check("icmp", nil)
	jobs, err := f.hub.Jobs(context.Background(), f.path(), "0.16.0", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs.Jobs) != 1 || jobs.Jobs[0].ID != row.ID || jobs.Jobs[0].Address != "192.0.2.1" || jobs.Jobs[0].StepSeconds != 30 || jobs.Jobs[0].Kind != "icmp" {
		t.Errorf("jobs = %+v, want the row of the satellite with the address of the host", jobs.Jobs)
	}
	if jobs.PollSeconds != 20 || jobs.PushSeconds != 10 || jobs.BufferHours != 24 || len(jobs.AllowedNetworks) != 1 || len(jobs.DeniedNetworks) != 2 || jobs.DeniedNetworks[0] != "192.0.2.128/25" ||
		jobs.MaxPacketsPerSecond != 7 || jobs.MaxConnectionsPerSecond != 3 || jobs.RateWindowSeconds != 30 || jobs.NameCacheSeconds != 77 {
		t.Errorf("settings in the answer = %+v", jobs)
	}
	if p := f.path(); !p.LastSeen.Equal(t0) || p.AgentVersion != "0.16.0" {
		t.Errorf("contact not noted: %+v", p)
	}
}

func TestCredentialChecksAreSkippedWithAReason(t *testing.T) {
	f := newFixture(t, nil)
	_, row := f.check("http", map[string]any{"headers": []any{"Authorization: Bearer x"}})
	jobs, _ := f.hub.Jobs(context.Background(), f.path(), "0.16.0", true)
	if len(jobs.Jobs) != 0 {
		t.Fatalf("jobs = %+v, want none: the satellite may not run checks with credentials", jobs.Jobs)
	}
	if note, _ := f.hub.LastError(row.ID); !strings.Contains(note, "credentials") {
		t.Errorf("note = %q, want the reason", note)
	}
	if err := f.st.SetAgentCredentials(context.Background(), f.agent.ID, true); err != nil {
		t.Fatal(err)
	}
	jobs, _ = f.hub.Jobs(context.Background(), f.path(), "0.16.0", true)
	if len(jobs.Jobs) != 1 {
		t.Errorf("jobs = %+v, want the check once credentials are allowed", jobs.Jobs)
	}
	if note, _ := f.hub.LastError(row.ID); note != "" {
		t.Errorf("note = %q, want cleared", note)
	}
}

func TestClockSkewRefusesTheBatch(t *testing.T) {
	for _, c := range []struct {
		max    string
		offBy  time.Duration
		refuse bool
	}{{"30", 40 * time.Second, true}, {"60", 40 * time.Second, false}, {"5", -6 * time.Second, true}} {
		f := newFixture(t, map[string]string{"satellite.max_clock_skew_seconds": c.max})
		_, row := f.check("icmp", nil)
		_, err := f.hub.Accept(context.Background(), f.path(), Batch{Version: "0.16.0", SentAt: t0.Add(c.offBy),
			Rounds: []Round{{CheckID: row.ID, At: t0.Add(-time.Minute), Sent: 5, RTTs: []float64{1, 2, 3, 4, 5}}}})
		stored, _ := f.st.Rounds(context.Background(), row.ID, t0.Add(-time.Hour), t0.Add(time.Hour))
		if c.refuse {
			if err == nil || !strings.Contains(err.Error(), "clock") || len(stored) != 0 {
				t.Errorf("max %s, off by %s: err %v, %d rounds stored; want refused", c.max, c.offBy, err, len(stored))
			}
			if p := f.path(); !strings.Contains(p.AgentProblem, "clock") {
				t.Errorf("max %s: problem at the place = %q, want the reason", c.max, p.AgentProblem)
			}
		} else if err != nil || len(stored) != 1 {
			t.Errorf("max %s, off by %s: err %v, %d rounds stored; want accepted", c.max, c.offBy, err, len(stored))
		}
	}
}

func TestForeignRowsAreDropped(t *testing.T) {
	f := newFixture(t, nil)
	c, row := f.check("icmp", nil)
	res, err := f.hub.Accept(context.Background(), f.path(), Batch{SentAt: t0, Rounds: []Round{
		{CheckID: c.ID, At: t0, Sent: 5},
		{CheckID: 999, At: t0, Sent: 5},
		{CheckID: row.ID, At: t0, Sent: 5, RTTs: []float64{1}},
	}})
	if err != nil || res.Accepted != 1 || res.Dropped != 2 {
		t.Errorf("result = %+v, %v; want 1 accepted, 2 dropped", res, err)
	}
	if own, _ := f.st.Rounds(context.Background(), c.ID, t0.Add(-time.Hour), t0.Add(time.Hour)); len(own) != 0 {
		t.Errorf("the satellite wrote %d rounds into the row of the server", len(own))
	}
}

func TestLateRoundsRaiseNoAlarm(t *testing.T) {
	f := newFixture(t, nil)
	_, row := f.check("icmp", nil)
	_, err := f.hub.Accept(context.Background(), f.path(), Batch{SentAt: t0, Rounds: []Round{
		{CheckID: row.ID, At: t0.Add(-2 * time.Hour), Sent: 5, Late: true},
		{CheckID: row.ID, At: t0, Sent: 5},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.obs.rounds) != 1 || !f.obs.rounds[0].At.Equal(t0) {
		t.Errorf("observed = %+v, want only the live round", f.obs.rounds)
	}
	if stored, _ := f.st.Rounds(context.Background(), row.ID, t0.Add(-3*time.Hour), t0.Add(time.Hour)); len(stored) != 2 {
		t.Errorf("stored %d rounds, want both", len(stored))
	}
}

func TestAProblemWithoutPacketsLeavesAGapAndANote(t *testing.T) {
	f := newFixture(t, nil)
	_, row := f.check("icmp", nil)
	_, _ = f.hub.Accept(context.Background(), f.path(), Batch{SentAt: t0, Rounds: []Round{{CheckID: row.ID, At: t0, Problem: "The satellite may not send pings."}}})
	if stored, _ := f.st.Rounds(context.Background(), row.ID, t0.Add(-time.Hour), t0.Add(time.Hour)); len(stored) != 0 {
		t.Errorf("stored %d rounds, want a gap", len(stored))
	}
	if note, _ := f.hub.LastError(row.ID); note != "The satellite may not send pings." {
		t.Errorf("note = %q", note)
	}
}

func TestOfflineRaisesOneEventAndContactEndsIt(t *testing.T) {
	for _, after := range []int{60, 180} {
		f := newFixture(t, map[string]string{"satellite.offline_after_seconds": itoa(after)})
		ctx := context.Background()
		f.hub.CheckOffline(ctx)
		if len(f.events) != 0 {
			t.Fatalf("after %d: a satellite that never called in raised %+v", after, f.events)
		}
		_, _ = f.hub.Jobs(ctx, f.path(), "0.16.0", true)
		f.now = t0.Add(time.Duration(after-1) * time.Second)
		f.hub.CheckOffline(ctx)
		if len(f.events) != 0 {
			t.Fatalf("after %d: raised too early: %+v", after, f.events)
		}
		f.now = t0.Add(time.Duration(after+1) * time.Second)
		f.hub.CheckOffline(ctx)
		f.hub.CheckOffline(ctx)
		if len(f.events) != 1 || f.events[0].Kind != store.EventRaised || !strings.Contains(f.events[0].Message, "Office") || !f.path().Offline {
			t.Fatalf("after %d: events = %+v, want one message that the place Office is offline", after, f.events)
		}
		_, _ = f.hub.Jobs(ctx, f.path(), "0.16.0", true)
		f.hub.CheckOffline(ctx)
		if len(f.events) != 2 || f.events[1].Kind != store.EventCleared || f.path().Offline {
			t.Errorf("after %d: events = %+v, want the message that it is back", after, f.events)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestATraceRunsOnTheAgent(t *testing.T) {
	f := newFixture(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got := make(chan error, 1)
	var res trace.Result
	go func() {
		var err error
		res, err = f.hub.Tracer(f.agent.ID).Trace(ctx, "192.0.2.1", trace.Options{MaxHops: 9, SourceAddress: "10.0.0.1"})
		got <- err
	}()
	var jobs Jobs
	for i := 0; i < 100 && len(jobs.Traces) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
		jobs, _ = f.hub.Jobs(ctx, f.path(), "0.16.0", true)
	}
	if len(jobs.Traces) != 1 || jobs.Traces[0].Address != "192.0.2.1" || jobs.Traces[0].Options.MaxHops != 9 || jobs.Traces[0].Options.SourceAddress != "" {
		t.Fatalf("traces = %+v, want the trace without the source address of the server", jobs.Traces)
	}
	if f.hub.AcceptTrace(f.agent.ID+1, TraceResult{ID: jobs.Traces[0].ID}) {
		t.Error("another place answered the trace")
	}
	if !f.hub.AcceptTrace(f.agent.ID, TraceResult{ID: jobs.Traces[0].ID, Result: trace.Result{Address: "192.0.2.1", Reached: true}}) {
		t.Fatal("answer refused")
	}
	if err := <-got; err != nil || !res.Reached {
		t.Errorf("trace = %+v, %v", res, err)
	}
	if again, _ := f.hub.Jobs(ctx, f.path(), "0.16.0", true); len(again.Traces) != 0 {
		t.Errorf("the trace was handed out twice: %+v", again.Traces)
	}
}

func TestRoundsThatCannotBeTrueAreDropped(t *testing.T) {
	f := newFixture(t, nil)
	_, row := f.check("icmp", nil)
	count := f.hub.jobOf(t, f.path(), row.ID).Options.Count
	res, err := f.hub.Accept(context.Background(), f.path(), Batch{SentAt: t0, Rounds: []Round{
		{CheckID: row.ID, At: t0, Sent: count + 1},                                      // more pings than the check sends
		{CheckID: row.ID, At: t0.Add(time.Second), Sent: 2, RTTs: []float64{1, 2, 3}},   // more answers than pings
		{CheckID: row.ID, At: t0.Add(2 * time.Second), Sent: 2, RTTs: []float64{-1}},    // a negative time
		{CheckID: row.ID, At: t0.Add(5 * time.Minute), Sent: 2, RTTs: []float64{1}},     // from the future
		{CheckID: row.ID, At: t0.Add(-time.Second), Sent: count, RTTs: []float64{1, 2}}, // a real round
	}})
	if err != nil || res.Accepted != 1 || res.Dropped != 4 {
		t.Errorf("result = %+v, %v; want 1 accepted, 4 dropped", res, err)
	}
	if stored, _ := f.st.Rounds(context.Background(), row.ID, t0.Add(-time.Hour), t0.Add(time.Hour)); len(stored) != 1 {
		t.Errorf("stored %d rounds, want only the real one", len(stored))
	}
}

func TestJobsNameTheLargestDelivery(t *testing.T) {
	f := newFixture(t, nil)
	jobs, err := f.hub.Jobs(context.Background(), f.path(), "1", true)
	if err != nil || jobs.MaxBatchBytes != DefaultMaxBatchBytes {
		t.Errorf("max batch = %d, %v; want %d", jobs.MaxBatchBytes, err, DefaultMaxBatchBytes)
	}
}

// jobOf returns the job the agent of p gets for one row.
func (h *Hub) jobOf(t *testing.T, p store.Path, id int64) Job {
	t.Helper()
	jobs, err := h.Jobs(context.Background(), p, "1", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs.Jobs {
		if j.ID == id {
			return j
		}
	}
	t.Fatalf("no job for row %d in %+v", id, jobs.Jobs)
	return Job{}
}

func TestJobsTellTheAllowedClockSkew(t *testing.T) {
	f := newFixture(t, map[string]string{"satellite.max_clock_skew_seconds": "45"})
	jobs, err := f.hub.Jobs(context.Background(), f.path(), "0.21.0", true)
	if err != nil {
		t.Fatal(err)
	}
	if jobs.MaxClockSkewSeconds != 45 {
		t.Errorf("maxClockSkewSeconds = %d, want the setting 45", jobs.MaxClockSkewSeconds)
	}
}

func TestMailChecksNeedTheCredentialsPermission(t *testing.T) {
	for _, kind := range []string{"imap", "jmap"} {
		f := newFixture(t, nil)
		_, row := f.check(kind, map[string]any{"username": "u"})
		jobs, _ := f.hub.Jobs(context.Background(), f.path(), "0.16.0", true)
		if len(jobs.Jobs) != 0 {
			t.Fatalf("%s: jobs = %+v, want none: a mail sign-in always carries credentials", kind, jobs.Jobs)
		}
		if note, _ := f.hub.LastError(row.ID); !strings.Contains(note, "credentials") {
			t.Errorf("%s: note = %q, want the reason", kind, note)
		}
		if err := f.st.SetAgentCredentials(context.Background(), f.agent.ID, true); err != nil {
			t.Fatal(err)
		}
		if jobs, _ = f.hub.Jobs(context.Background(), f.path(), "0.16.0", true); len(jobs.Jobs) != 1 {
			t.Errorf("%s: jobs = %+v, want the check once credentials are allowed", kind, jobs.Jobs)
		}
	}
}

func TestStagesOfASatelliteAreKeptWhenTheyAreKnownAndPlausible(t *testing.T) {
	f := newFixture(t, nil)
	_, row := f.check("icmp", nil)
	_, err := f.hub.Accept(context.Background(), f.path(), Batch{SentAt: t0, Rounds: []Round{
		{CheckID: row.ID, At: t0, Sent: 1, RTTs: []float64{30}, Stages: map[string]float64{"lookup": 10, "connect": 20, "teleport": 5, "tls": -1, "login": 1e12}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.st.StageSeries(context.Background(), row.ID, t0.Add(-time.Hour), t0.Add(time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stages) != 2 || got.Median["lookup"] != 10 || got.Median["connect"] != 20 {
		t.Errorf("stages = %v %v, want only lookup and connect: the others are unknown, negative or absurd", got.Stages, got.Median)
	}
}

func TestOnlyASignInThatSendsASecretNeedsTheSwitchForCredentials(t *testing.T) {
	vals, err := config.Load("", func(string) string { return "" }, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kind     string
		settings map[string]any
		want     bool
	}{
		{"imap", nil, true},
		{"pop3", map[string]any{"depth": "login"}, true},
		{"smtp", map[string]any{"depth": "ready"}, false},
		{"ftp", map[string]any{"depth": "reject"}, false},
		{"ftp", map[string]any{"depth": "reject", "rejectWith": "wrong_password"}, true},
		{"tcp", nil, false},
	} {
		if got := sendsCredentials(store.Check{Kind: c.kind, Settings: c.settings}, vals); got != c.want {
			t.Errorf("%s %v: sendsCredentials = %v, want %v", c.kind, c.settings, got, c.want)
		}
	}
}

func TestCredentialChecksNeedTLSUnderTheSettingAndGoOutOverIt(t *testing.T) {
	f := newFixture(t, nil)
	_, row := f.check("http", map[string]any{"headers": []any{"Authorization: Bearer x"}})
	if err := f.st.SetAgentCredentials(context.Background(), f.agent.ID, true); err != nil {
		t.Fatal(err)
	}
	jobs, _ := f.hub.Jobs(context.Background(), f.path(), "0.16.0", false)
	if len(jobs.Jobs) != 0 {
		t.Fatalf("jobs = %+v, want none over plain http", jobs.Jobs)
	}
	note, _ := f.hub.LastError(row.ID)
	for _, want := range []string{"plain http", "unencrypted", "https address", "server.trusted_proxies", "satellite.credentials_need_tls"} {
		if !strings.Contains(note, want) {
			t.Errorf("note = %q, want %q in it", note, want)
		}
	}
	jobs, _ = f.hub.Jobs(context.Background(), f.path(), "0.16.0", true)
	if len(jobs.Jobs) != 1 {
		t.Fatalf("jobs = %+v, want the check over TLS", jobs.Jobs)
	}
	if note, _ := f.hub.LastError(row.ID); note != "" {
		t.Errorf("note = %q, want cleared once the satellite uses TLS", note)
	}
	// A check without credentials is no reason to wait for TLS.
	g := newFixture(t, nil)
	g.check("icmp", nil)
	if jobs, _ := g.hub.Jobs(context.Background(), g.path(), "0.16.0", false); len(jobs.Jobs) != 1 {
		t.Errorf("jobs = %+v, want a ping over plain http", jobs.Jobs)
	}
	// The setting lifts the rule.
	h := newFixture(t, map[string]string{"satellite.credentials_need_tls": "off"})
	h.check("http", map[string]any{"headers": []any{"Authorization: Bearer x"}})
	if err := h.st.SetAgentCredentials(context.Background(), h.agent.ID, true); err != nil {
		t.Fatal(err)
	}
	if jobs, _ := h.hub.Jobs(context.Background(), h.path(), "0.16.0", false); len(jobs.Jobs) != 1 {
		t.Errorf("jobs = %+v, want the check once the setting is off", jobs.Jobs)
	}
	if _, err := config.Load("", func(string) string { return "" }, map[string]string{"satellite.credentials_need_tls": "maybe"}); err == nil {
		t.Error("a value other than on and off must be refused")
	}
}

func TestANoticeOfASatelliteIsKeptBesideItsRound(t *testing.T) {
	f := newFixture(t, nil)
	_, row := f.check("icmp", nil)
	round := Round{CheckID: row.ID, At: t0, Sent: 3, RTTs: []float64{1, 2}, Notice: "The name server gives no answer."}
	if _, err := f.hub.Accept(context.Background(), f.path(), Batch{SentAt: t0, Rounds: []Round{round}}); err != nil {
		t.Fatal(err)
	}
	if got := f.hub.Notice(row.ID); got != round.Notice {
		t.Errorf("notice = %q, want %q", got, round.Notice)
	}
	if note, _ := f.hub.LastError(row.ID); note != "" {
		t.Errorf("note = %q, want none: the round ran", note)
	}
	round.At, round.Notice = t0.Add(time.Second), ""
	_, _ = f.hub.Accept(context.Background(), f.path(), Batch{SentAt: t0, Rounds: []Round{round}})
	if got := f.hub.Notice(row.ID); got != "" {
		t.Errorf("notice = %q, want it gone with the next round", got)
	}
}
