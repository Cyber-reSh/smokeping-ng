package probe

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// Limiter caps what all checks together send to one address: the packets of pings, and the connections, requests,
// queries and sign-ins of every other kind. Every address has a bucket per budget that fills at the allowed rate
// and holds the rate times the window. A round takes its count from the bucket before it starts; a round that finds
// too little leaves a gap with the reason, so many checks on one address cannot flood it.
type Limiter struct {
	now func() time.Time

	mu          sync.Mutex
	packets     float64 // per second; 0 is no limit
	connections float64 // per second; 0 is no limit
	window      time.Duration
	buckets     map[limitKey]*bucket
	swept       time.Time
}

type limitKey struct {
	ip      netip.Addr
	packets bool
}

type bucket struct {
	tokens float64
	at     time.Time
}

// NewLimiter returns a limiter without limits; Set gives it the values of the settings.
func NewLimiter(now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{now: now, window: time.Second, buckets: map[limitKey]*bucket{}}
}

// Set takes the settings target.max_packets_per_second, target.max_connections_per_second and
// target.rate_window_seconds. 0 switches a limit off. A change applies from the next round on.
func (l *Limiter) Set(packetsPerSecond, connectionsPerSecond int, window time.Duration) {
	if window <= 0 {
		window = time.Second
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.packets, l.connections, l.window = float64(max(packetsPerSecond, 0)), float64(max(connectionsPerSecond, 0)), window
	clear(l.buckets)
}

// Take charges a round of n packets (kind icmp) or n connections (every other kind) to ip. A round larger than
// the bucket can hold runs when the bucket is full. It returns a target_rate_limited error when the bucket of the
// address holds too little. A nil limiter limits nothing.
func (l *Limiter) Take(kind string, ip netip.Addr, n int) error {
	if l == nil || n <= 0 {
		return nil
	}
	packets := kind == "icmp"
	l.mu.Lock()
	defer l.mu.Unlock()
	rate := l.connections
	if packets {
		rate = l.packets
	}
	if rate <= 0 {
		return nil
	}
	now := l.now()
	capacity := rate * l.window.Seconds()
	l.sweep(now)
	key := limitKey{ip: ip.WithZone("").Unmap(), packets: packets}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: capacity, at: now}
		l.buckets[key] = b
	}
	b.fill(now, rate, capacity)
	need := min(float64(n), capacity)
	if b.tokens < need {
		return rateLimited(key.ip, packets, rate)
	}
	b.tokens -= need
	return nil
}

func (b *bucket) fill(now time.Time, rate, capacity float64) {
	if elapsed := now.Sub(b.at).Seconds(); elapsed > 0 {
		b.tokens = min(capacity, b.tokens+elapsed*rate)
	}
	b.at = now
}

// sweep forgets the buckets that are full again, once per window, so the map holds only addresses in use.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.swept) < l.window {
		return
	}
	l.swept = now
	for key, b := range l.buckets {
		rate := l.connections
		if key.packets {
			rate = l.packets
		}
		capacity := rate * l.window.Seconds()
		b.fill(now, rate, capacity)
		if b.tokens >= capacity {
			delete(l.buckets, key)
		}
	}
}

// size returns the number of buckets kept, for tests.
func (l *Limiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

func rateLimited(ip netip.Addr, packets bool, rate float64) error {
	what, setting := "connections", "target.max_connections_per_second"
	if packets {
		what, setting = "packets", "target.max_packets_per_second"
	}
	return apperr.New("target_rate_limited",
		fmt.Sprintf("The round to %s was skipped: all checks of this address together ask for more than %g %s per second (%s).", ip, rate, what, setting),
		"Use fewer checks or a smaller count for this address, give them a longer step, or let an administrator raise the setting.")
}

// Charge takes a round of kind to address from the budget of the address it goes to: opts.Count packets or
// connections. The name is resolved within opts.Timeout (at least a second); a name that does not resolve is left to
// the probe, which reports it.
func (l *Limiter) Charge(ctx context.Context, kind, address string, opts Options) error {
	if l == nil {
		return nil
	}
	lookup, cancel := context.WithTimeout(ctx, max(opts.Timeout, time.Second))
	defer cancel()
	ip, ok := FirstAddress(lookup, address)
	if !ok {
		return nil
	}
	return l.Take(kind, ip, opts.Count)
}

// FirstAddress returns the IP address a round to address goes to: the address itself, or the first address a name
// resolves to. A name that does not resolve has none; the probe reports it then.
func FirstAddress(ctx context.Context, address string) (netip.Addr, bool) {
	if ip, err := netip.ParseAddr(address); err == nil {
		return ip, true
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", address)
	if err != nil || len(ips) == 0 {
		return netip.Addr{}, false
	}
	return ips[0], true
}
