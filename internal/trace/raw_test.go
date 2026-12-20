package trace

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/probe"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// fakeClock is the clock of a fake network: answers arrive at the time the fake sets.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) AtLeast(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t.After(c.t) {
		c.t = t
	}
}

type fakeHop struct {
	addr    string
	alt     string       // answers from this address at the probes in altAt
	altAt   map[int]bool // probe indexes answered from alt
	dropAt  map[int]bool // probe indexes that get no answer
	silent  bool         // the router never answers
	latency time.Duration
}

type queued struct {
	msg  []byte
	from net.IP
	at   time.Time
}

// fakeNet plays the network between the tracer and a destination: routers answer a probe whose TTL runs out
// with "time exceeded", and the destination answers with an echo reply once the probe reaches it.
type fakeNet struct {
	v6      bool
	hops    []fakeHop
	dest    string
	destAt  int // TTL from which the destination answers; 0 means never
	destLat time.Duration
	noise   bool
	clock   *fakeClock
	onRead  func()

	ttl   int
	queue []queued
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func (f *fakeNet) SetTTL(ttl int) error { f.ttl = ttl; return nil }

func (f *fakeNet) proto() int {
	if f.v6 {
		return 58
	}
	return 1
}

func (f *fakeNet) WriteTo(msg []byte, dst net.IP) error {
	m, err := icmp.ParseMessage(f.proto(), msg)
	if err != nil {
		return err
	}
	echo := m.Body.(*icmp.Echo)
	probeIdx := echo.Seq & 0xff
	now := f.clock.Now()
	add := func(b []byte, from string, lat time.Duration) {
		f.queue = append(f.queue, queued{msg: b, from: net.ParseIP(from), at: now.Add(lat)})
	}
	if f.noise {
		other := *echo
		other.ID ^= 0xffff
		add(f.echoReply(&other), "203.0.113.99", 0)
		wrong := msg[:8:8]
		wrong = append([]byte(nil), wrong...)
		wrong[4] ^= 0xff
		add(f.timeExceeded(wrong), "203.0.113.99", 0)
		late := *echo
		late.Seq = (f.ttl+1)<<8 | probeIdx
		add(f.echoReply(&late), "203.0.113.99", 0)
		add([]byte{1, 2, 3}, "203.0.113.99", 0)
	}
	switch {
	case f.destAt > 0 && f.ttl >= f.destAt:
		add(f.echoReply(echo), f.dest, f.destLat)
	case f.ttl >= 1 && f.ttl <= len(f.hops):
		h := f.hops[f.ttl-1]
		if h.silent || h.dropAt[int(probeIdx)] {
			return nil
		}
		from := h.addr
		if h.altAt[int(probeIdx)] {
			from = h.alt
		}
		add(f.timeExceeded(msg), from, h.latency)
	}
	return nil
}

func (f *fakeNet) echoReply(e *icmp.Echo) []byte {
	typ := icmp.Type(ipv4.ICMPTypeEchoReply)
	if f.v6 {
		typ = ipv6.ICMPTypeEchoReply
	}
	b, _ := (&icmp.Message{Type: typ, Body: &icmp.Echo{ID: e.ID, Seq: e.Seq, Data: e.Data}}).Marshal(nil)
	return b
}

// timeExceeded builds the answer of a router: the start of the original packet, as routers send it.
func (f *fakeNet) timeExceeded(request []byte) []byte {
	var data []byte
	typ := icmp.Type(ipv4.ICMPTypeTimeExceeded)
	if f.v6 {
		h := make([]byte, 40)
		h[0], h[6] = 0x60, 58
		data = append(h, request[:8]...)
		typ = ipv6.ICMPTypeTimeExceeded
	} else {
		h := make([]byte, 20)
		h[0], h[9] = 0x45, 1
		data = append(h, request[:8]...)
	}
	b, _ := (&icmp.Message{Type: typ, Body: &icmp.TimeExceeded{Data: data}}).Marshal(nil)
	return b
}

func (f *fakeNet) ReadFrom(b []byte) (int, net.IP, error) {
	if f.onRead != nil {
		f.onRead()
	}
	if len(f.queue) == 0 {
		return 0, nil, timeoutError{}
	}
	q := f.queue[0]
	f.queue = f.queue[1:]
	f.clock.AtLeast(q.at)
	return copy(b, q.msg), q.from, nil
}

func (f *fakeNet) SetReadDeadline(time.Time) error { return nil }
func (f *fakeNet) Close() error                    { return nil }

type fakeResolver struct {
	addrs map[string][]netip.Addr
	calls int
}

func (r *fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	r.calls++
	a, ok := r.addrs[host]
	if !ok {
		return nil, errors.New("no such host")
	}
	return a, nil
}

type dialLog struct {
	version int
	source  net.IP
	err     error
}

func tracerFor(f *fakeNet, r *fakeResolver) (*rawTracer, *dialLog) {
	log := &dialLog{}
	return &rawTracer{
		dial: func(version int, source net.IP) (rawConn, error) {
			log.version, log.source = version, source
			if log.err != nil {
				return nil, log.err
			}
			return f, nil
		},
		resolver:   r,
		lookupAddr: func(context.Context, string) ([]string, error) { return nil, errors.New("no names") },
		now:        f.clock.Now,
	}, log
}

func newFakeNet() *fakeNet {
	return &fakeNet{dest: "192.0.2.10", clock: &fakeClock{t: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}}
}

func testOptions() Options {
	return Options{MaxHops: 30, ProbesPerHop: 3, Timeout: time.Second, GiveUpAfterSilentHops: 5}
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func TestTraceReachesDestination(t *testing.T) {
	f := newFakeNet()
	f.hops = []fakeHop{{addr: "10.0.0.1", latency: 2 * time.Millisecond}, {addr: "10.0.0.2", latency: 5 * time.Millisecond}, {addr: "10.0.0.3", latency: 9 * time.Millisecond}}
	f.destAt, f.destLat = 4, 12*time.Millisecond
	tr, log := tracerFor(f, &fakeResolver{})
	res, err := tr.Trace(context.Background(), "192.0.2.10", testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Reached || len(res.Hops) != 4 || res.Address != "192.0.2.10" {
		t.Fatalf("want a reached trace of 4 hops to 192.0.2.10, got %+v", res)
	}
	want := []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "192.0.2.10"}
	for i, h := range res.Hops {
		if h.TTL != i+1 || h.Address != want[i] || h.Sent != 3 || h.Received != 3 || h.LossPercent != 0 {
			t.Errorf("hop %d: %+v", i+1, h)
		}
	}
	if h := res.Hops[1]; h.MinMs != 5 || h.AvgMs != 5 || h.MaxMs != 5 {
		t.Errorf("round trip times of hop 2: %+v", h)
	}
	if log.version != 4 {
		t.Errorf("an IPv4 destination must open an IPv4 socket, got %d", log.version)
	}
}

func TestTraceSilentDestinationStops(t *testing.T) {
	f := newFakeNet()
	f.hops = []fakeHop{{silent: true}, {silent: true}, {silent: true}, {silent: true}, {silent: true}}
	tr, _ := tracerFor(f, &fakeResolver{})
	o := testOptions()
	o.GiveUpAfterSilentHops = 3
	res, err := tr.Trace(context.Background(), "192.0.2.10", o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Reached || len(res.Hops) != 3 {
		t.Fatalf("want 3 silent hops and no destination, got %+v", res)
	}
	for _, h := range res.Hops {
		if h.Address != "" || h.Received != 0 || h.LossPercent != 100 {
			t.Errorf("a silent hop shows no address and total loss: %+v", h)
		}
	}
}

func TestTraceStopsAtMaxHops(t *testing.T) {
	f := newFakeNet()
	for i := 0; i < 10; i++ {
		f.hops = append(f.hops, fakeHop{addr: "10.0.0.1", latency: time.Millisecond})
	}
	tr, _ := tracerFor(f, &fakeResolver{})
	o := testOptions()
	o.MaxHops = 5
	res, err := tr.Trace(context.Background(), "192.0.2.10", o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Reached || len(res.Hops) != 5 {
		t.Fatalf("want 5 hops, got %+v", res)
	}
}

func TestTraceLossPerHop(t *testing.T) {
	f := newFakeNet()
	f.hops = []fakeHop{{addr: "10.0.0.1"}, {addr: "10.0.0.2", dropAt: map[int]bool{1: true, 3: true}}}
	f.destAt = 3
	tr, _ := tracerFor(f, &fakeResolver{})
	o := testOptions()
	o.ProbesPerHop = 4
	res, err := tr.Trace(context.Background(), "192.0.2.10", o)
	if err != nil {
		t.Fatal(err)
	}
	if h := res.Hops[1]; h.Sent != 4 || h.Received != 2 || h.LossPercent != 50 {
		t.Fatalf("hop 2 must show 50 percent loss: %+v", h)
	}
	if res.Hops[0].LossPercent != 0 {
		t.Errorf("hop 1 answered everything: %+v", res.Hops[0])
	}
}

func TestTraceIgnoresForeignPackets(t *testing.T) {
	f := newFakeNet()
	f.noise = true
	f.hops = []fakeHop{{addr: "10.0.0.1"}, {addr: "10.0.0.2"}}
	f.destAt = 3
	tr, _ := tracerFor(f, &fakeResolver{})
	res, err := tr.Trace(context.Background(), "192.0.2.10", testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Reached || len(res.Hops) != 3 {
		t.Fatalf("foreign packets must not change the path: %+v", res)
	}
	for _, h := range res.Hops {
		if h.Received != 3 || strings.HasPrefix(h.Address, "203.0.113") {
			t.Errorf("a foreign packet was counted: %+v", h)
		}
	}
}

func TestTraceMostFrequentResponder(t *testing.T) {
	f := newFakeNet()
	f.hops = []fakeHop{{addr: "10.0.0.1"}, {addr: "10.0.0.2", alt: "10.0.9.9", altAt: map[int]bool{2: true}}}
	f.destAt = 3
	tr, _ := tracerFor(f, &fakeResolver{})
	res, err := tr.Trace(context.Background(), "192.0.2.10", testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if res.Hops[1].Address != "10.0.0.2" || res.Hops[1].Received != 3 {
		t.Fatalf("hop 2 shows the address that answered most often: %+v", res.Hops[1])
	}
}

func TestTraceIPv6(t *testing.T) {
	f := newFakeNet()
	f.v6, f.dest = true, "2001:db8::10"
	f.hops = []fakeHop{{addr: "2001:db8::1", latency: time.Millisecond}, {addr: "2001:db8::2", latency: 2 * time.Millisecond}}
	f.destAt = 3
	tr, log := tracerFor(f, &fakeResolver{})
	res, err := tr.Trace(context.Background(), "2001:db8::10", testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Reached || len(res.Hops) != 3 || res.Hops[1].Address != "2001:db8::2" || res.Hops[2].Address != "2001:db8::10" {
		t.Fatalf("unexpected IPv6 path: %+v", res)
	}
	if log.version != 6 {
		t.Errorf("an IPv6 destination must open an IPv6 socket, got %d", log.version)
	}
}

func TestTraceTargetForms(t *testing.T) {
	f := newFakeNet()
	f.hops = []fakeHop{{addr: "10.0.0.1"}}
	f.destAt = 2
	res := &fakeResolver{addrs: map[string][]netip.Addr{
		"both.example":   {netip.MustParseAddr("2001:db8::7"), netip.MustParseAddr("192.0.2.7")},
		"v4only.example": {netip.MustParseAddr("192.0.2.8")},
	}}
	tr, log := tracerFor(f, res)

	if _, err := tr.Trace(context.Background(), "192.0.2.10", testOptions()); err != nil || res.calls != 0 {
		t.Fatalf("an IP address is traced without a lookup: err %v, lookups %d", err, res.calls)
	}

	o := testOptions()
	o.IPVersion = 4
	out, err := tr.Trace(context.Background(), "both.example", o)
	if err != nil || out.Address != "192.0.2.7" || log.version != 4 {
		t.Fatalf("IP version 4 takes the IPv4 address of the name: %+v %v", out, err)
	}

	o.IPVersion = 6
	_, err = tr.Trace(context.Background(), "v4only.example", o)
	if !errors.Is(err, probe.ErrHostUnresolvable) {
		t.Fatalf("a name without an address of the chosen version cannot be resolved, got %v", err)
	}

	o.IPVersion = 0
	_, err = tr.Trace(context.Background(), "nowhere.example", o)
	if !errors.Is(err, probe.ErrHostUnresolvable) || !strings.Contains(err.Error(), "nowhere.example") {
		t.Fatalf("an unknown name names itself in the message, got %v", err)
	}

	o.IPVersion = 6
	_, err = tr.Trace(context.Background(), "192.0.2.10", o)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "ip_version_mismatch" {
		t.Fatalf("an IPv4 address with IP version 6 is refused, got %v", err)
	}

	o.IPVersion = 0
	o.SourceAddress = "192.0.2.99"
	if _, err := tr.Trace(context.Background(), "192.0.2.10", o); err != nil || log.source.String() != "192.0.2.99" {
		t.Fatalf("the source address reaches the socket: %v %v", log.source, err)
	}
	o.SourceAddress = "2001:db8::99"
	_, err = tr.Trace(context.Background(), "192.0.2.10", o)
	if !errors.As(err, &ae) || ae.Code != "source_address_mismatch" {
		t.Fatalf("a source address of the other family is refused, got %v", err)
	}
}

func TestTraceNames(t *testing.T) {
	f := newFakeNet()
	f.hops = []fakeHop{{addr: "10.0.0.1"}, {silent: true}}
	f.destAt = 3
	tr, _ := tracerFor(f, &fakeResolver{})
	tr.lookupAddr = func(_ context.Context, ip string) ([]string, error) {
		if ip == "10.0.0.1" {
			return []string{"gw.example."}, nil
		}
		return nil, errors.New("no name")
	}
	o := testOptions()
	o.ResolveNames = true
	res, err := tr.Trace(context.Background(), "192.0.2.10", o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Hops[0].Name != "gw.example" || res.Hops[1].Name != "" || res.Hops[2].Name != "" {
		t.Fatalf("names: %q %q %q", res.Hops[0].Name, res.Hops[1].Name, res.Hops[2].Name)
	}

	f2 := newFakeNet()
	f2.hops = []fakeHop{{addr: "10.0.0.1"}}
	f2.destAt = 2
	tr2, _ := tracerFor(f2, &fakeResolver{})
	called := false
	tr2.lookupAddr = func(context.Context, string) ([]string, error) { called = true; return []string{"x"}, nil }
	o.ResolveNames = false
	res, err = tr2.Trace(context.Background(), "192.0.2.10", o)
	if err != nil || called || res.Hops[0].Name != "" {
		t.Fatalf("with ResolveNames off no lookup happens: err %v, called %v, name %q", err, called, res.Hops[0].Name)
	}
}

func TestTraceNoPermission(t *testing.T) {
	f := newFakeNet()
	tr, log := tracerFor(f, &fakeResolver{})
	log.err = &os.PathError{Op: "socket", Path: "ip4:icmp", Err: os.ErrPermission}
	_, err := tr.Trace(context.Background(), "192.0.2.10", testOptions())
	if !errors.Is(err, ErrNoPermission) {
		t.Fatalf("want trace_no_permission, got %v", err)
	}
	for _, want := range []string{"NET_RAW", "setcap"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message must tell what to do and mention %q: %v", want, err)
		}
	}
}

func TestTraceOtherSocketFailure(t *testing.T) {
	f := newFakeNet()
	tr, log := tracerFor(f, &fakeResolver{})
	log.err = errors.New("network is unreachable")
	_, err := tr.Trace(context.Background(), "192.0.2.10", testOptions())
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "trace_socket_failed" || !strings.Contains(err.Error(), "network is unreachable") {
		t.Fatalf("want trace_socket_failed with the cause, got %v", err)
	}
}

func TestTraceRefusesUnusableOptions(t *testing.T) {
	f := newFakeNet()
	tr, _ := tracerFor(f, &fakeResolver{})
	for _, mod := range []func(*Options){
		func(o *Options) { o.MaxHops = 0 },
		func(o *Options) { o.ProbesPerHop = 0 },
		func(o *Options) { o.Timeout = 0 },
		func(o *Options) { o.GiveUpAfterSilentHops = 0 },
		func(o *Options) { o.MaxHops = 256 },
		func(o *Options) { o.ProbesPerHop = 256 },
	} {
		o := testOptions()
		mod(&o)
		_, err := tr.Trace(context.Background(), "192.0.2.10", o)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != "trace_options_invalid" {
			t.Errorf("%+v: want trace_options_invalid, got %v", o, err)
		}
	}
}

func TestTraceCancel(t *testing.T) {
	f := newFakeNet()
	for i := 0; i < 10; i++ {
		f.hops = append(f.hops, fakeHop{silent: true})
	}
	tr, _ := tracerFor(f, &fakeResolver{})
	ctx, cancel := context.WithCancel(context.Background())
	f.onRead = cancel
	o := testOptions()
	o.GiveUpAfterSilentHops = 30
	_, err := tr.Trace(ctx, "192.0.2.10", o)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled trace returns the context error, got %v", err)
	}
}

func TestTraceLoopback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	o := testOptions()
	o.MaxHops, o.ProbesPerHop = 3, 2
	res, err := NewRaw().Trace(ctx, "127.0.0.1", o)
	if errors.Is(err, ErrNoPermission) {
		t.Skip("the system does not allow raw ICMP sockets for this user: " + err.Error())
	}
	if err != nil {
		t.Fatal(err)
	}
	if !res.Reached || len(res.Hops) != 1 || res.Hops[0].Address != "127.0.0.1" {
		t.Fatalf("the loopback address answers at the first hop: %+v", res)
	}
}

func TestFakeReturnsResultAndCountsCalls(t *testing.T) {
	want := Result{Address: "192.0.2.1", Reached: true}
	f := &Fake{Result: want}
	got, err := f.Trace(context.Background(), "host", Options{MaxHops: 7})
	if err != nil || got.Address != want.Address || f.CallCount() != 1 || f.LastAddress() != "host" || f.LastOptions().MaxHops != 7 {
		t.Fatalf("fake: %+v %v calls %d", got, err, f.CallCount())
	}
	f.Err = ErrNoPermission
	if _, err := f.Trace(context.Background(), "host", Options{}); !errors.Is(err, ErrNoPermission) {
		t.Fatalf("the fake returns its error: %v", err)
	}
}

// A source address of another machine cannot be bound. The message names that address as the cause.
func TestTraceNamesAForeignSourceAddress(t *testing.T) {
	tr, _ := tracerFor(newFakeNet(), &fakeResolver{})
	tr.dial = func(int, net.IP) (rawConn, error) {
		return nil, errors.New("listen ip4:icmp 192.0.2.99: bind: cannot assign requested address")
	}
	o := testOptions()
	var ae *apperr.Error

	o.SourceAddress = "192.0.2.99"
	_, err := tr.Trace(context.Background(), "192.0.2.10", o)
	if !errors.As(err, &ae) || ae.Code != "source_address_unusable" || !strings.Contains(ae.Message, "192.0.2.99") {
		t.Fatalf("a foreign source address is named as the cause, got %v", err)
	}

	o.SourceAddress = ""
	_, err = tr.Trace(context.Background(), "192.0.2.10", o)
	if !errors.As(err, &ae) || ae.Code != "trace_socket_failed" {
		t.Fatalf("without a source address the socket problem stays, got %v", err)
	}
}
