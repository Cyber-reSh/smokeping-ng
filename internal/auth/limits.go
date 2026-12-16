package auth

import (
	"context"
	"fmt"
	"net/netip"
	"sync"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// verify checks a password against its hash; tests replace it to watch how many checks run at once.
var verify = verifyPassword

// hashGate lets only as many password checks run at once as auth.max_concurrent_logins allows. The limit is
// read on every call, so a changed setting applies at once.
type hashGate struct {
	mu   sync.Mutex
	busy int
	wake chan struct{}
}

func (g *hashGate) acquire(ctx context.Context, limit int) error {
	for {
		g.mu.Lock()
		if g.wake == nil {
			g.wake = make(chan struct{})
		}
		if g.busy < limit {
			g.busy++
			g.mu.Unlock()
			return nil
		}
		wake := g.wake
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
	}
}

func (g *hashGate) release() {
	g.mu.Lock()
	g.busy--
	if g.wake != nil {
		close(g.wake)
	}
	g.wake = make(chan struct{})
	g.mu.Unlock()
}

// hashSlot waits for a free password check and returns the function that frees it again.
func (s *Service) hashSlot(ctx context.Context) (func(), error) {
	if err := s.gate.acquire(ctx, s.values().Int("auth.max_concurrent_logins")); err != nil {
		return nil, err
	}
	return s.gate.release, nil
}

// addressFailures counts failed sign-ins per client address (IPv6 per network of auth.address_ipv6_prefix).
type addressFailures struct {
	mu        sync.Mutex
	seen      map[netip.Prefix][]time.Time
	lastSweep time.Time
}

func (s *Service) addressKey(ip netip.Addr) netip.Prefix {
	ip = ip.WithZone("").Unmap()
	bits := ip.BitLen()
	if ip.Is6() {
		bits = s.values().Int("auth.address_ipv6_prefix")
	}
	p, err := ip.Prefix(bits)
	if err != nil {
		return netip.PrefixFrom(ip, ip.BitLen())
	}
	return p
}

// recent drops the failures older than the window and returns the rest; the caller holds the lock.
func (a *addressFailures) recent(key netip.Prefix, since time.Time) []time.Time {
	kept := a.seen[key][:0]
	for _, at := range a.seen[key] {
		if at.After(since) {
			kept = append(kept, at)
		}
	}
	if len(kept) == 0 {
		delete(a.seen, key)
		return nil
	}
	a.seen[key] = kept
	return kept
}

// CheckAddress refuses an address that failed auth.max_failures_per_address times within
// auth.address_window_minutes. An invalid address (no client address known) is not limited.
func (s *Service) CheckAddress(ip netip.Addr) error {
	if !ip.IsValid() {
		return nil
	}
	window := s.values().Duration("auth.address_window_minutes")
	now := s.now()
	key := s.addressKey(ip)
	s.failures.mu.Lock()
	defer s.failures.mu.Unlock()
	kept := s.failures.recent(key, now.Add(-window))
	if len(kept) < s.values().Int("auth.max_failures_per_address") {
		return nil
	}
	wait := kept[0].Add(window).Sub(now)
	minutes := int((wait + time.Minute - 1) / time.Minute)
	return apperr.New("too_many_attempts",
		fmt.Sprintf("Too many failed sign-in attempts came from your address. Sign-ins from it are paused for another %d minute(s).", minutes),
		"Wait for that time and check the user name and password. An administrator can change the limit in the setting auth.max_failures_per_address.")
}

// RecordFailure counts a failed sign-in or setup code of an address.
func (s *Service) RecordFailure(ip netip.Addr) {
	if !ip.IsValid() {
		return
	}
	window := s.values().Duration("auth.address_window_minutes")
	now := s.now()
	key := s.addressKey(ip)
	s.failures.mu.Lock()
	defer s.failures.mu.Unlock()
	if s.failures.seen == nil {
		s.failures.seen = map[netip.Prefix][]time.Time{}
	}
	if now.Sub(s.failures.lastSweep) > window {
		for k := range s.failures.seen {
			s.failures.recent(k, now.Add(-window))
		}
		s.failures.lastSweep = now
	}
	s.failures.seen[key] = append(s.failures.recent(key, now.Add(-window)), now)
}
