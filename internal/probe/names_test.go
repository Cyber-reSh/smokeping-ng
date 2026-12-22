package probe

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeNames is a name server for tests with a clock of its own. A question waits while block is set.
type fakeNames struct {
	mu     sync.Mutex
	now    time.Time
	ips    []string
	err    error
	block  chan struct{}
	asked  int
	limits []time.Duration
}

func (f *fakeNames) names() *names {
	return &names{lookup: f.lookup, now: f.clock}
}

func (f *fakeNames) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeNames) lookup(ctx context.Context, _ string) ([]net.IPAddr, error) {
	f.mu.Lock()
	f.asked++
	if end, ok := ctx.Deadline(); ok {
		f.limits = append(f.limits, time.Until(end))
	}
	block := f.block
	f.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return nil, &net.DNSError{Err: "i/o timeout", IsTimeout: true}
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var out []net.IPAddr
	for _, ip := range f.ips {
		out = append(out, net.IPAddr{IP: net.ParseIP(ip)})
	}
	return out, nil
}

// set changes the answer of the name server and moves the clock.
func (f *fakeNames) set(later time.Duration, err error, ips ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now, f.err, f.ips = f.now.Add(later), err, ips
}

var (
	servfail = &net.DNSError{Err: "server misbehaving", IsTemporary: true}
	nxdomain = &net.DNSError{Err: "no such host", IsNotFound: true}
)

func nameOpts() Options {
	return Options{Timeout: time.Second, ResolveCacheTTL: 5 * time.Minute, ResolveTimeout: 10 * time.Second, LastKnownFor: 24 * time.Hour}
}

func newFakeNames(ips ...string) *fakeNames {
	return &fakeNames{now: time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC), ips: ips}
}

func wantIP(t *testing.T, n *names, opts Options, ip string, noticed bool) {
	t.Helper()
	got, notice, err := n.resolve(context.Background(), "h.example", 0, opts)
	if err != nil || got.String() != ip {
		t.Fatalf("ip = %v, err = %v, want %s", got, err, ip)
	}
	if noticed != (notice != "") {
		t.Errorf("notice = %q, want one: %v", notice, noticed)
	}
}

func TestANameServerOutageKeepsTheLastKnownAddress(t *testing.T) {
	f := newFakeNames("192.0.2.7")
	n := f.names()
	wantIP(t, n, nameOpts(), "192.0.2.7", false)
	f.set(6*time.Minute, servfail)
	got, notice, err := n.resolve(context.Background(), "h.example", 0, nameOpts())
	if err != nil || got.String() != "192.0.2.7" {
		t.Fatalf("ip = %v, err = %v, want the last known address", got, err)
	}
	if !strings.Contains(notice, "h.example") || !strings.Contains(notice, "192.0.2.7") || !strings.Contains(notice, "name server") {
		t.Errorf("notice = %q, want the name, the address and the cause", notice)
	}
	// The name server is back with a new address: it is used at once and the notice ends.
	f.set(time.Minute, nil, "192.0.2.8")
	wantIP(t, n, nameOpts(), "192.0.2.8", false)
}

func TestANameThatNoLongerExistsIsNotKept(t *testing.T) {
	f := newFakeNames("192.0.2.7")
	n := f.names()
	wantIP(t, n, nameOpts(), "192.0.2.7", false)
	f.set(6*time.Minute, nxdomain)
	if _, _, err := n.resolve(context.Background(), "h.example", 0, nameOpts()); !errors.Is(err, ErrHostUnresolvable) {
		t.Fatalf("err = %v, want host_unresolvable", err)
	}
	// Forgotten for good: a later outage has no address to fall back to.
	f.set(time.Minute, servfail)
	_, _, err := n.resolve(context.Background(), "h.example", 0, nameOpts())
	if !errors.Is(err, ErrHostUnresolvable) || !strings.Contains(err.Error(), "name server") {
		t.Errorf("err = %v, want host_unresolvable that names the name server", err)
	}
}

func TestTheLastKnownAddressEndsAfterItsTime(t *testing.T) {
	f := newFakeNames("192.0.2.7")
	n := f.names()
	opts := nameOpts()
	opts.LastKnownFor = time.Hour
	wantIP(t, n, opts, "192.0.2.7", false)
	f.set(64*time.Minute, servfail) // 5 minutes fresh, 59 of the hour gone
	wantIP(t, n, opts, "192.0.2.7", true)
	f.set(2*time.Minute, servfail)
	if _, _, err := n.resolve(context.Background(), "h.example", 0, opts); !errors.Is(err, ErrHostUnresolvable) {
		t.Errorf("err = %v, want host_unresolvable after the hour", err)
	}
}

func TestZeroHoursKeepNoAddress(t *testing.T) {
	f := newFakeNames("192.0.2.7")
	n := f.names()
	opts := nameOpts()
	opts.LastKnownFor = 0
	wantIP(t, n, opts, "192.0.2.7", false)
	f.set(6*time.Minute, servfail)
	if _, _, err := n.resolve(context.Background(), "h.example", 0, opts); !errors.Is(err, ErrHostUnresolvable) {
		t.Errorf("err = %v, want host_unresolvable", err)
	}
}

func TestASilentNameServerHoldsARoundOnlyBriefly(t *testing.T) {
	f := newFakeNames("192.0.2.7")
	n := f.names()
	opts := nameOpts()
	opts.Timeout = 20 * time.Millisecond
	n.leastWait = 20 * time.Millisecond
	wantIP(t, n, opts, "192.0.2.7", false)
	f.set(6*time.Minute, nil, "192.0.2.9")
	f.mu.Lock()
	f.block = make(chan struct{})
	f.mu.Unlock()
	// The question is still open: the round goes to the known address, and nothing has failed yet.
	wantIP(t, n, opts, "192.0.2.7", false)
	wantIP(t, n, opts, "192.0.2.7", false)
	f.mu.Lock()
	asked := f.asked
	close(f.block)
	f.block = nil
	f.mu.Unlock()
	if asked != 2 {
		t.Errorf("asked %d times, want one question for the first round and one shared by the next two", asked)
	}
	// The late answer counts for the next round.
	for i := 0; i < 500; i++ {
		if ip, _, err := n.resolve(context.Background(), "h.example", 0, opts); err == nil && ip.String() == "192.0.2.9" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the answer that came late was not used")
}

func TestAQuestionHasItsOwnTimeLimit(t *testing.T) {
	f := newFakeNames("192.0.2.7")
	opts := nameOpts()
	opts.ResolveTimeout = 7 * time.Second
	wantIP(t, f.names(), opts, "192.0.2.7", false)
	if len(f.limits) != 1 || f.limits[0] > 7*time.Second || f.limits[0] < 5*time.Second {
		t.Errorf("limits = %v, want about 7 s", f.limits)
	}
}

func TestACancelledRoundStopsWaitingForTheNameServer(t *testing.T) {
	f := newFakeNames("192.0.2.7")
	f.block = make(chan struct{})
	defer close(f.block)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := f.names().resolve(ctx, "h.example", 0, nameOpts()); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestANameKeepsAnAddressPerIPVersion(t *testing.T) {
	f := newFakeNames("192.0.2.7", "2001:db8::7")
	n := f.names()
	for version, want := range map[int]string{0: "192.0.2.7", 4: "192.0.2.7", 6: "2001:db8::7"} {
		ip, _, err := n.resolve(context.Background(), "h.example", version, nameOpts())
		if err != nil || ip.String() != want {
			t.Errorf("version %d: %v, %v, want %s", version, ip, err, want)
		}
	}
	f.set(6*time.Minute, nil, "192.0.2.7")
	_, _, err := n.resolve(context.Background(), "h.example", 6, nameOpts())
	if !errors.Is(err, ErrHostUnresolvable) || !strings.Contains(err.Error(), "IPv6") {
		t.Errorf("err = %v, want the missing IPv6 address named", err)
	}
}

func TestFreshNamesAreNotAskedAgain(t *testing.T) {
	f := newFakeNames("192.0.2.7")
	n := f.names()
	wantIP(t, n, nameOpts(), "192.0.2.7", false)
	f.set(299*time.Second, nil, "192.0.2.8")
	wantIP(t, n, nameOpts(), "192.0.2.7", false)
	f.set(2*time.Second, nil, "192.0.2.8")
	wantIP(t, n, nameOpts(), "192.0.2.8", false)
	opts := nameOpts()
	opts.ResolveCacheTTL = 0
	f.set(0, nil, "192.0.2.9")
	wantIP(t, f.names(), opts, "192.0.2.9", false)
}

func TestNamesOfRemovedChecksAreForgotten(t *testing.T) {
	f := newFakeNames("192.0.2.7")
	n := f.names()
	for _, h := range []string{"a.example", "b.example"} {
		if _, _, err := n.resolve(context.Background(), h, 0, nameOpts()); err != nil {
			t.Fatal(err)
		}
	}
	f.set(26*time.Hour, nil, "192.0.2.7")
	wantIP(t, n, nameOpts(), "192.0.2.7", false)
	if len(n.known) != 1 {
		t.Errorf("%d names remembered, want only the one in use", len(n.known))
	}
}

func TestAPingDuringANameServerOutageCarriesTheNotice(t *testing.T) {
	f := newFakeNames("127.0.0.1")
	conn := newEchoConn(nil)
	p := &icmpProbe{listen: func(string, string) (packetConn, error) { return conn, nil }}
	p.names.lookup, p.names.now = f.lookup, f.clock
	defer p.Close()
	opts := fastOpts(2)
	opts.ResolveCacheTTL, opts.ResolveTimeout, opts.LastKnownFor = time.Minute, time.Second, time.Hour
	if res, err := p.Run(context.Background(), "h.example", opts); err != nil || res.Notice != "" {
		t.Fatalf("first round: %+v, %v", res, err)
	}
	f.set(2*time.Minute, servfail)
	res, err := p.Run(context.Background(), "h.example", opts)
	if err != nil || len(res.RTTs) != 2 || res.Notice == "" || res.Note != "" {
		t.Errorf("round = %+v, err = %v, want answers and the notice about the name", res, err)
	}
}
