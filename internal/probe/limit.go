package probe

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// Limiter caps what all checks together send to one address: the packets of pings, and the connections, requests,
// queries and sign-ins of every other kind. Every address has a bucket per budget that fills at the allowed rate
// and holds the rate times the window. A round takes its count from the bucket before it starts; a round that finds
// too little leaves a gap with the reason, so many checks on one address cannot flood it.
type Limiter struct {
	now    func() time.Time
	lookup func(ctx context.Context, address string) (netip.Addr, bool)

	mu          sync.Mutex
	packets     float64 // per second; 0 is no limit
	connections float64 // per second; 0 is no limit
	window      time.Duration
	buckets     map[limitKey]*bucket
	swept       time.Time

	// names holds the address of every named host, so that the budget needs no question to the name server per round.
	names       map[string]*knownName
	keep        time.Duration // how long an address counts as fresh; 0 remembers none
	namesPruned time.Time
}

type knownName struct {
	ip       netip.Addr
	fresh    time.Time // until then the address is taken without a new question
	renewing bool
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
	return &Limiter{now: now, lookup: FirstAddress, window: time.Second, buckets: map[limitKey]*bucket{}, names: map[string]*knownName{}}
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

// RememberNames takes the setting target.dns_cache_seconds: how long the address of a named host counts as fresh. 0
// asks the name server before every round.
func (l *Limiter) RememberNames(keep time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.keep = max(keep, 0); l.keep == 0 {
		clear(l.names)
	}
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
// connections. A name is resolved within opts.Timeout (at least a second) and remembered; one that does not resolve is left to
// the probe, which reports it.
func (l *Limiter) Charge(ctx context.Context, kind, address string, opts Options) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	unlimited := l.packets <= 0 && l.connections <= 0
	l.mu.Unlock()
	if unlimited {
		return nil
	}
	ip, ok := l.addressOf(ctx, address, max(opts.Timeout, time.Second))
	if !ok {
		return nil
	}
	return l.Take(kind, ip, opts.Count)
}

// addressOf returns the address of a host. A name is asked for once; when its address is no longer fresh the round
// still takes it, and the new one arrives on the side. A question right before the round would warm up the name server
// and make the lookup that the probe measures look faster than it is.
func (l *Limiter) addressOf(ctx context.Context, address string, limit time.Duration) (netip.Addr, bool) {
	if ip, err := netip.ParseAddr(address); err == nil {
		return ip, true
	}
	now := l.now()
	l.mu.Lock()
	keep := l.keep
	l.pruneNames(now)
	if n := l.names[address]; keep > 0 && n != nil {
		ip := n.ip
		if !now.Before(n.fresh) && !n.renewing {
			n.renewing = true
			go l.renew(context.WithoutCancel(ctx), address, limit)
		}
		l.mu.Unlock()
		return ip, true
	}
	l.mu.Unlock()
	c, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ip, ok := l.lookup(c, address)
	if ok && keep > 0 {
		l.mu.Lock()
		l.names[address] = &knownName{ip: ip, fresh: now.Add(keep)}
		l.mu.Unlock()
	}
	return ip, ok
}

// renew asks for the address of a known name again. While the name server gives none, the known address stays and the
// next round asks again.
func (l *Limiter) renew(ctx context.Context, address string, limit time.Duration) {
	c, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ip, ok := l.lookup(c, address)
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.names[address]
	if n == nil {
		return
	}
	n.renewing = false
	if ok {
		n.ip, n.fresh = ip, now.Add(l.keep)
	}
}

// staleNames is how many times the fresh span a name is kept without a renewal. A check in use renews its name with the
// first round after the span, so a name older than that belongs to a removed check. The longest step of a check (an
// hour) is added, for checks that run less often than the span.
const (
	staleNames  = 3
	longestStep = time.Hour
)

// pruneNames forgets the names of removed checks, once per fresh span. The caller holds l.mu.
func (l *Limiter) pruneNames(now time.Time) {
	if l.keep <= 0 || now.Sub(l.namesPruned) < l.keep {
		return
	}
	l.namesPruned = now
	for name, n := range l.names {
		if now.Sub(n.fresh) > staleNames*l.keep+longestStep {
			delete(l.names, name)
		}
	}
}

// known returns the remembered address of a name, for tests.
func (l *Limiter) known(name string) (netip.Addr, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := l.names[name]; n != nil {
		return n.ip, true
	}
	return netip.Addr{}, false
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
