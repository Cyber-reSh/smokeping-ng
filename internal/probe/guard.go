package probe

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// Guard decides whether a connection to an IP address is allowed. It returns an *apperr.Error that says why not.
// A nil Guard allows every address.
type Guard func(ip netip.Addr) error

// NetworkGuard builds a Guard from the setting target.allowed_networks: a list of networks in CIDR notation.
// An empty list allows every address.
func NetworkGuard(networks []string) (Guard, error) {
	if len(networks) == 0 {
		return func(netip.Addr) error { return nil }, nil
	}
	prefixes := make([]netip.Prefix, 0, len(networks))
	for _, n := range networks {
		p, err := netip.ParsePrefix(n)
		if err != nil {
			return nil, apperr.New("invalid_setting",
				fmt.Sprintf("target.allowed_networks contains %q, which is not a network in CIDR notation.", n),
				"Correct the setting, for example 10.0.0.0/8.")
		}
		prefixes = append(prefixes, p)
	}
	return func(ip netip.Addr) error {
		plain := ip.WithZone("").Unmap()
		for _, p := range prefixes {
			if p.Contains(plain) {
				return nil
			}
		}
		return notAllowed(plain)
	}, nil
}

// TargetGuard builds the guard of the settings target.allowed_networks and target.denied_networks. A denied
// network wins over an allowed one; an empty allow list allows every address that is not denied. Without both lists
// there is no guard (nil).
func TargetGuard(allowed, denied []string) (Guard, error) {
	if len(allowed) == 0 && len(denied) == 0 {
		return nil, nil
	}
	allow, err := NetworkGuard(allowed)
	if err != nil {
		return nil, err
	}
	refused := make([]netip.Prefix, 0, len(denied))
	for _, n := range denied {
		p, err := netip.ParsePrefix(n)
		if err != nil {
			return nil, apperr.New("invalid_setting",
				fmt.Sprintf("target.denied_networks contains %q, which is not a network in CIDR notation.", n),
				"Correct the setting, for example 169.254.0.0/16.")
		}
		refused = append(refused, p)
	}
	return func(ip netip.Addr) error {
		plain := ip.WithZone("").Unmap()
		for _, p := range refused {
			if p.Contains(plain) {
				return apperr.New("network_denied",
					fmt.Sprintf("The address %s lies in %s, a network Smokeping-ng must not monitor.", plain, p),
					"An administrator can remove the network from the setting target.denied_networks.")
			}
		}
		return allow(plain)
	}, nil
}

// CheckAddress applies the guard to the address of a host before a round that has no connection the guard could
// watch, for example a ping or a trace. Every address a name resolves to must pass. A name that does not resolve is
// left to the probe, which reports it as an unreachable host.
func CheckAddress(ctx context.Context, address string, g Guard) error {
	if g == nil {
		return nil
	}
	if ip, err := netip.ParseAddr(address); err == nil {
		return g(ip)
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", address)
	if err != nil {
		return nil
	}
	for _, ip := range ips {
		if err := g(ip); err != nil {
			return err
		}
	}
	return nil
}

func notAllowed(ip netip.Addr) error {
	return apperr.New("network_not_allowed",
		fmt.Sprintf("The address %s lies outside the networks Smokeping-ng may monitor.", ip),
		"An administrator can allow the network in the setting target.allowed_networks.")
}

// Network returns the network name for a dialer: tcp, or tcp4 and tcp6 when the IP version is fixed.
func Network(ipVersion int) string {
	switch ipVersion {
	case 4:
		return "tcp4"
	case 6:
		return "tcp6"
	}
	return "tcp"
}

// GuardedDialer returns a dialer that applies the guard to the address every single connection really uses, after
// the name was resolved, for every redirect and at every new lookup. source is the local IP address to leave from
// (empty lets the system choose).
func GuardedDialer(g Guard, ipVersion int, source string, timeout time.Duration) (*net.Dialer, error) {
	d := &net.Dialer{Timeout: timeout}
	if source != "" {
		ip, err := netip.ParseAddr(source)
		if err != nil {
			return nil, apperr.New("invalid_setting", fmt.Sprintf("The source address %q is not an IP address.", source),
				"Enter an IPv4 or IPv6 address of this machine, or leave the field empty.")
		}
		d.LocalAddr = &net.TCPAddr{IP: ip.AsSlice()}
	}
	if g != nil {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			return g(ap.Addr())
		}
	}
	return d, nil
}
