package probe

import (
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
