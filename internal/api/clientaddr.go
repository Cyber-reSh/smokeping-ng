package api

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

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
	var proxies []netip.Prefix
	for _, t := range trusted {
		if p, err := netip.ParsePrefix(strings.TrimSpace(t)); err == nil {
			proxies = append(proxies, p)
		}
	}
	isProxy := func(a netip.Addr) bool {
		for _, p := range proxies {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	if !isProxy(addr) {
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
		if !isProxy(addr) {
			return addr
		}
	}
	return addr
}
