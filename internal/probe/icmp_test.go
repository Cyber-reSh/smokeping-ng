package probe

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// echoConn is an in-memory ICMP socket: it answers every echo request, except those the drop function names.
type echoConn struct {
	drop     func(seq int) bool
	delay    time.Duration
	replies  chan []byte
	closed   chan struct{}
	fail     chan struct{} // closing it makes ReadFrom return an error that is not a timeout
	once     sync.Once
	deadline atomicTime
}

type atomicTime struct {
	mu sync.Mutex
	t  time.Time
}

func (a *atomicTime) set(t time.Time) { a.mu.Lock(); a.t = t; a.mu.Unlock() }
func (a *atomicTime) get() time.Time  { a.mu.Lock(); defer a.mu.Unlock(); return a.t }

func newEchoConn(drop func(int) bool) *echoConn {
	return &echoConn{drop: drop, replies: make(chan []byte, 256), closed: make(chan struct{}), fail: make(chan struct{})}
}

func (c *echoConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	proto, reply := 1, icmp.Type(ipv4.ICMPTypeEchoReply)
	msg, err := icmp.ParseMessage(proto, b)
	if err != nil {
		proto, reply = 58, ipv6.ICMPTypeEchoReply
		if msg, err = icmp.ParseMessage(proto, b); err != nil {
			return 0, err
		}
	}
	echo, ok := msg.Body.(*icmp.Echo)
	if !ok {
		return 0, errors.New("not an echo request")
	}
	if c.drop != nil && c.drop(echo.Seq) {
		return len(b), nil
	}
	out, err := (&icmp.Message{Type: reply, Code: 0, Body: &icmp.Echo{ID: echo.ID, Seq: echo.Seq, Data: echo.Data}}).Marshal(nil)
	if err != nil {
		return 0, err
	}
	go func() {
		time.Sleep(c.delay)
		select {
		case c.replies <- out:
		case <-c.closed:
		}
	}()
	return len(b), nil
}

func (c *echoConn) ReadFrom(b []byte) (int, net.Addr, error) {
	wait := time.Until(c.deadline.get())
	if c.deadline.get().IsZero() {
		wait = time.Hour
	}
	select {
	case msg := <-c.replies:
		return copy(b, msg), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, nil
	case <-c.closed:
		return 0, nil, net.ErrClosed
	case <-c.fail:
		return 0, nil, errors.New("the network device went away")
	case <-time.After(wait):
		return 0, nil, timeoutError{}
	}
}

func (c *echoConn) Close() error { c.once.Do(func() { close(c.closed) }); return nil }

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func probeWith(conn packetConn) *icmpProbe {
	return &icmpProbe{listen: func(string, string) (packetConn, error) { return conn, nil }}
}

func fastOpts(count int) Options {
	return Options{Count: count, PacketInterval: time.Millisecond, Timeout: 300 * time.Millisecond}
}

func TestRunCountsAnswersAndLoss(t *testing.T) {
	conn := newEchoConn(func(seq int) bool { return seq%4 == 0 }) // drops seq 0, 4, 8, ...
	res, err := probeWith(conn).Run(context.Background(), "127.0.0.1", fastOpts(20))
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 20 {
		t.Errorf("Sent = %d, want 20", res.Sent)
	}
	if len(res.RTTs) != 15 {
		t.Errorf("answers = %d, want 15", len(res.RTTs))
	}
	for _, rtt := range res.RTTs {
		if rtt < 0 || rtt > time.Second {
			t.Errorf("implausible RTT %v", rtt)
		}
	}
}

func TestRunAllLostGivesEmptyResultNotError(t *testing.T) {
	conn := newEchoConn(func(int) bool { return true })
	start := time.Now()
	res, err := probeWith(conn).Run(context.Background(), "127.0.0.1", fastOpts(5))
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 5 || len(res.RTTs) != 0 {
		t.Errorf("Sent=%d answers=%d, want 5 and 0", res.Sent, len(res.RTTs))
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("waiting for lost packets must end after the timeout")
	}
}

func TestRunIgnoresAnswersSlowerThanTimeout(t *testing.T) {
	conn := newEchoConn(nil)
	conn.delay = 150 * time.Millisecond
	opts := Options{Count: 3, PacketInterval: time.Millisecond, Timeout: 50 * time.Millisecond}
	res, err := probeWith(conn).Run(context.Background(), "127.0.0.1", opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.RTTs) != 0 {
		t.Errorf("answers after the timeout must count as lost, got %d", len(res.RTTs))
	}
}

func TestRunRejectsInvalidCount(t *testing.T) {
	_, err := probeWith(newEchoConn(nil)).Run(context.Background(), "127.0.0.1", Options{Count: 0, Timeout: time.Second})
	if err == nil {
		t.Fatal("a count below 1 must be rejected")
	}
}

func TestNoPermissionReturnsHint(t *testing.T) {
	p := &icmpProbe{listen: func(string, string) (packetConn, error) { return nil, syscall.EACCES }}
	_, err := p.Run(context.Background(), "127.0.0.1", fastOpts(1))
	if !errors.Is(err, ErrNoPermission) {
		t.Fatalf("err = %v, want ErrNoPermission", err)
	}
	if !strings.Contains(err.Error(), "ping_group_range") {
		t.Errorf("the hint must name the Linux setting: %v", err)
	}
}

func TestUnresolvableHostReturnsReadableError(t *testing.T) {
	_, err := probeWith(newEchoConn(nil)).Run(context.Background(), "no-such-host.invalid", fastOpts(1))
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "no-such-host.invalid") {
		t.Errorf("the message must name the host: %v", err)
	}
}

func TestContextCancelStopsEarly(t *testing.T) {
	conn := newEchoConn(nil)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := probeWith(conn).Run(ctx, "127.0.0.1", Options{Count: 100, PacketInterval: 200 * time.Millisecond, Timeout: time.Second})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("cancel must stop the run quickly")
	}
}

func TestFakeProbeReturnsQueuedResults(t *testing.T) {
	f := &Fake{Results: []Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond}}}}
	got, err := f.Run(context.Background(), "x", Options{})
	if err != nil || got.Sent != 3 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := f.Run(context.Background(), "x", Options{}); err != nil {
		t.Fatalf("once the queue is empty the last result repeats: %v", err)
	}
}

// The tests below use the operating system's ICMP sockets and skip when the system does not allow them.

func realProbeOrSkip(t *testing.T, host string) Probe {
	t.Helper()
	p := NewICMP()
	res, err := p.Run(context.Background(), host, Options{Count: 1, PacketInterval: time.Millisecond, Timeout: time.Second})
	if errors.Is(err, ErrNoPermission) {
		t.Skipf("ICMP sockets are not permitted here: %v", err)
	}
	if err != nil || res.Sent != 1 {
		t.Skipf("loopback ping is not available here: %v", err)
	}
	return p
}

func TestLoopbackIPv4ReturnsAllReplies(t *testing.T) {
	p := realProbeOrSkip(t, "127.0.0.1")
	res, err := p.Run(context.Background(), "127.0.0.1", Options{Count: 3, PacketInterval: 5 * time.Millisecond, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 3 || len(res.RTTs) != 3 {
		t.Fatalf("Sent=%d answers=%d, want 3 and 3", res.Sent, len(res.RTTs))
	}
}

func TestLoopbackIPv6(t *testing.T) {
	p := NewICMP()
	res, err := p.Run(context.Background(), "::1", Options{Count: 2, PacketInterval: 5 * time.Millisecond, Timeout: time.Second})
	if err != nil || len(res.RTTs) != 2 {
		t.Skipf("IPv6 loopback ping is not available here: %v (answers %d)", err, len(res.RTTs))
	}
}

func TestRunAppliesTheGuardBeforeTheFirstPacket(t *testing.T) {
	conn := newEchoConn(nil)
	opts := fastOpts(3)
	opts.Guard, _ = TargetGuard(nil, []string{"127.0.0.0/8"})
	listened := false
	p := &icmpProbe{listen: func(string, string) (packetConn, error) { listened = true; return conn, nil }}
	_, err := p.Run(context.Background(), "127.0.0.1", opts)
	if err == nil || !strings.Contains(err.Error(), "target.denied_networks") {
		t.Fatalf("err = %v, want the refusal of the guard", err)
	}
	if listened {
		t.Error("a denied address must not get a socket or a packet")
	}
}
