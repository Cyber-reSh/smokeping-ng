package probe

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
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
