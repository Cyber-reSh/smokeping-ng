package probe

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

type limitClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *limitClock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *limitClock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }
func newLimitClock() *limitClock {
	return &limitClock{t: time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)}
}
func isRateLimited(err error) bool { return errors.Is(err, apperr.New("target_rate_limited", "", "")) }

var victim = netip.MustParseAddr("192.0.2.10")

func TestLimiterLetsTheWindowThroughThenRefuses(t *testing.T) {
	c := newLimitClock()
	l := NewLimiter(c.now)
	l.Set(10, 5, 2*time.Second) // 20 packets or 10 connections per address
	for i := 0; i < 4; i++ {
		if err := l.Take("icmp", victim, 5); err != nil {
			t.Fatalf("round %d of 5 packets fits into 20: %v", i, err)
		}
	}
	err := l.Take("icmp", victim, 5)
	if !isRateLimited(err) || !strings.Contains(err.Error(), "192.0.2.10") || !strings.Contains(err.Error(), "10 packets per second") || !strings.Contains(err.Error(), "target.max_packets_per_second") {
		t.Fatalf("err = %v, want target_rate_limited naming the address, the rate and the setting", err)
	}
	c.add(time.Second) // 10 packets come back
	if err := l.Take("icmp", victim, 10); err != nil {
		t.Errorf("after a second, 10 packets fit again: %v", err)
	}
	if err := l.Take("icmp", victim, 1); !isRateLimited(err) {
		t.Errorf("the bucket is empty again: %v", err)
	}
}

func TestLimiterKeepsPacketsAndConnectionsApart(t *testing.T) {
	c := newLimitClock()
	l := NewLimiter(c.now)
	l.Set(10, 2, time.Second)
	if err := l.Take("icmp", victim, 10); err != nil {
		t.Fatal(err)
	}
	if err := l.Take("http", victim, 2); err != nil {
		t.Errorf("connections have their own budget: %v", err)
	}
	err := l.Take("tcp", victim, 1)
	if !isRateLimited(err) || !strings.Contains(err.Error(), "2 connections per second") || !strings.Contains(err.Error(), "target.max_connections_per_second") {
		t.Errorf("err = %v, want the connection limit", err)
	}
}

func TestLimiterCountsEveryAddressOnItsOwn(t *testing.T) {
	l := NewLimiter(newLimitClock().now)
	l.Set(5, 5, time.Second)
	if err := l.Take("icmp", victim, 5); err != nil {
		t.Fatal(err)
	}
	if err := l.Take("icmp", netip.MustParseAddr("192.0.2.11"), 5); err != nil {
		t.Errorf("another address has its own budget: %v", err)
	}
	if err := l.Take("icmp", netip.MustParseAddr("::ffff:192.0.2.10"), 1); !isRateLimited(err) {
		t.Errorf("a mapped IPv6 address is the same host: %v", err)
	}
}

func TestLimiterLetsALargeRoundThroughWhenTheBucketIsFull(t *testing.T) {
	l := NewLimiter(newLimitClock().now)
	l.Set(2, 2, time.Second)
	if err := l.Take("icmp", victim, 50); err != nil {
		t.Errorf("a round larger than the window still runs once on a full bucket: %v", err)
	}
	if err := l.Take("icmp", victim, 1); !isRateLimited(err) {
		t.Errorf("then the bucket is empty: %v", err)
	}
}

func TestLimiterWithZeroIsOff(t *testing.T) {
	var none *Limiter
	if err := none.Take("icmp", victim, 1000); err != nil {
		t.Errorf("no limiter limits nothing: %v", err)
	}
	l := NewLimiter(newLimitClock().now)
	l.Set(0, 0, time.Second)
	for i := 0; i < 100; i++ {
		if err := l.Take("tcp", victim, 100); err != nil {
			t.Fatalf("0 switches the limit off: %v", err)
		}
	}
}

func TestLimiterForgetsQuietAddresses(t *testing.T) {
	c := newLimitClock()
	l := NewLimiter(c.now)
	l.Set(10, 10, time.Second)
	for i := 0; i < 50; i++ {
		_ = l.Take("icmp", netip.AddrFrom4([4]byte{192, 0, 2, byte(i)}), 1)
	}
	c.add(3 * time.Second)
	_ = l.Take("icmp", victim, 1)
	if n := l.size(); n > 1 {
		t.Errorf("%d buckets kept, want only the one in use: full buckets are forgotten", n)
	}
}

func TestFirstAddressResolvesOrPasses(t *testing.T) {
	if a, ok := FirstAddress(context.Background(), "192.0.2.10"); !ok || a != victim {
		t.Errorf("an IP address is its own first address: %v %v", a, ok)
	}
	if a, ok := FirstAddress(context.Background(), "localhost"); !ok || !a.IsLoopback() {
		t.Errorf("localhost = %v %v, want a loopback address", a, ok)
	}
	if _, ok := FirstAddress(context.Background(), "name.invalid"); ok {
		t.Error("a name that does not resolve has no address")
	}
}

// nameServer answers every name with ip and counts the questions; while down it knows no name.
type nameServer struct {
	mu    sync.Mutex
	asked int
	ip    netip.Addr
	down  bool
}

func (n *nameServer) look(_ context.Context, _ string) (netip.Addr, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.asked++
	return n.ip, !n.down
}

func (n *nameServer) questions() int { n.mu.Lock(); defer n.mu.Unlock(); return n.asked }

func (n *nameServer) set(ip netip.Addr, down bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ip, n.down = ip, down
}

func namedLimiter(c *limitClock, ns *nameServer, keep time.Duration) *Limiter {
	l := NewLimiter(c.now)
	l.lookup = ns.look
	l.Set(1, 1, 10*time.Second)
	l.RememberNames(keep)
	return l
}

func TestLimiterRemembersTheAddressOfAName(t *testing.T) {
	c, ns := newLimitClock(), &nameServer{ip: victim}
	l := namedLimiter(c, ns, 5*time.Minute)
	for range 10 {
		if err := l.Charge(context.Background(), "tcp", "host.example.org", Options{Count: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if n := ns.questions(); n != 1 {
		t.Errorf("%d questions for 10 rounds, want 1", n)
	}
	if err := l.Charge(context.Background(), "tcp", victim.String(), Options{Count: 1}); err == nil {
		t.Error("the name and its address must share one budget")
	}
}

// After the time is up the round goes on with the address it knows, and the new one arrives on the side: a question
// right before the round would warm up the name server and make the measured lookup look faster than it is.
func TestLimiterRenewsTheAddressOnTheSide(t *testing.T) {
	c, ns := newLimitClock(), &nameServer{ip: victim}
	l := namedLimiter(c, ns, 5*time.Minute)
	charge := func() { _ = l.Charge(context.Background(), "tcp", "host.example.org", Options{Count: 1}) }
	charge()
	other := netip.MustParseAddr("192.0.2.77")
	ns.set(other, false)
	c.add(6 * time.Minute)
	charge()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if ip, ok := l.known("host.example.org"); ok && ip == other {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the new address never arrived")
		}
	}
	if n := ns.questions(); n != 2 {
		t.Errorf("%d questions, want 2", n)
	}
}

func TestLimiterAsksForNoNameWithoutLimits(t *testing.T) {
	c, ns := newLimitClock(), &nameServer{ip: victim}
	l := namedLimiter(c, ns, 0)
	l.Set(0, 0, time.Second)
	_ = l.Charge(context.Background(), "tcp", "host.example.org", Options{Count: 1})
	if n := ns.questions(); n != 0 {
		t.Errorf("%d questions although nothing is limited", n)
	}
	l.Set(1, 1, 10*time.Second)
	for range 3 {
		_ = l.Charge(context.Background(), "tcp", "host.example.org", Options{Count: 1})
	}
	if n := ns.questions(); n != 3 {
		t.Errorf("%d questions for 3 rounds, want one each when nothing is remembered", n)
	}
}

func TestLimiterForgetsNamesOfRemovedChecks(t *testing.T) {
	c, ns := newLimitClock(), &nameServer{ip: victim}
	l := namedLimiter(c, ns, time.Minute)
	for i := range 50 {
		_ = l.Charge(context.Background(), "tcp", fmt.Sprintf("h%d.example.org", i), Options{Count: 1})
	}
	c.add(2 * time.Hour)
	_ = l.Charge(context.Background(), "tcp", "new.example.org", Options{Count: 1})
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.names) != 1 {
		t.Errorf("%d names kept, want only the one in use", len(l.names))
	}
}
