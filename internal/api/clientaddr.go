package api

import (
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// clientAddress returns the address of the client under the setting server.trusted_proxies.
func (s *server) clientAddress(r *http.Request) netip.Addr {
	trusted := s.Settings.Current().List("server.trusted_proxies")
	s.noteIgnoredProxy(r, trusted)
	return clientAddress(r, trusted)
}

// noteIgnoredProxy says once that a sender in a private network named a client in X-Forwarded-For and was not
// believed, which is what a proxy looks like that was never entered. Without the line all its visitors would share
// one limit for failed sign-ins without anyone knowing why. The header of a public address is nothing to report:
// anyone can send it.
func (s *server) noteIgnoredProxy(r *http.Request, trusted []string) {
	sender := clientAddress(r, nil)
	if r.Header.Get("X-Forwarded-For") == "" || !sender.IsPrivate() || inNetworks(sender, trusted) {
		return
	}
	s.proxyNote.Do(func() {
		slog.Warn("A request carried X-Forwarded-For, but its sender is no trusted proxy, so the header was ignored. "+
			"If this sender is your reverse proxy, add its address to the setting server.trusted_proxies "+
			"(environment variable SPNG_SERVER_TRUSTED_PROXIES); otherwise all its visitors count as one address at the sign-in.",
			"sender", sender.String())
	})
}

// inNetworks says whether a lies in one of the networks in CIDR notation; an entry that is none counts as no match.
func inNetworks(a netip.Addr, networks []string) bool {
	for _, n := range networks {
		if p, err := netip.ParsePrefix(strings.TrimSpace(n)); err == nil && p.Contains(a) {
			return true
		}
	}
	return false
}

// clientAddress returns the address of the client. A request from a proxy in trusted (setting
// server.trusted_proxies) is followed back through X-Forwarded-For to the first address that is no trusted
// proxy; a request from anywhere else counts with the address of the connection.
func clientAddress(r *http.Request, trusted []string) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	addr = addr.WithZone("").Unmap()
	if !inNetworks(addr, trusted) {
		return addr
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop := strings.TrimSpace(hops[i])
		if hop == "" {
			continue
		}
		next, err := netip.ParseAddr(hop)
		if err != nil {
			return addr
		}
		addr = next.WithZone("").Unmap()
		if !inNetworks(addr, trusted) {
			return addr
		}
	}
	return addr
}
