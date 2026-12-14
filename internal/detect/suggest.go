package detect

import (
	"context"
	"fmt"
	"net"
	"net/netip"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/probe"
)

// Resolver looks up the addresses of a name. *net.Resolver implements it.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// DefaultResolver is the system resolver.
var DefaultResolver Resolver = net.DefaultResolver

// CheckProposal is one check that Suggest recommends.
type CheckProposal struct {
	Kind        string `json:"kind"`
	StepSeconds int    `json:"stepSeconds"`
	Count       int    `json:"count"`
}

// Suggestion is what the interface shows after a person typed an endpoint.
type Suggestion struct {
	Name      string          `json:"name"`
	Host      string          `json:"host"`
	Addresses []netip.Addr    `json:"addresses"`
	Reachable bool            `json:"reachable"`
	Checks    []CheckProposal `json:"checks"`
	Notes     []string        `json:"notes,omitempty"` // readable remarks, for example why a proposal is made although the host is silent
}

// Suggest examines what was typed and proposes checks. Stage 1 proposes one ping check, taking step and packet
// count from the settings check.step_seconds and probe.icmp.count. It resolves the name, applies the setting
// target.allowed_networks and sends a few test pings (setting detect.ping_count).
//
// A host that does not answer still gets a proposal, with a note; a problem with the test ping itself ends up in
// the notes as well. Only a name that cannot be resolved, a network that is not allowed or an unreadable
// input stop Suggest with an error.
func Suggest(ctx context.Context, input string, r Resolver, p probe.Probe, vals config.Values) (Suggestion, error) {
	host, err := Normalize(input)
	if err != nil {
		return Suggestion{}, err
	}
	s := Suggestion{Name: host, Host: host}

	if a, err := netip.ParseAddr(host); err == nil {
		s.Addresses = []netip.Addr{a}
	} else {
		found, err := r.LookupNetIP(ctx, "ip", host)
		if ctx.Err() != nil {
			return Suggestion{}, ctx.Err()
		}
		if err != nil || len(found) == 0 {
			return Suggestion{}, apperr.New("host_unresolvable",
				fmt.Sprintf("The name %q could not be resolved to an IP address.", host),
				"Check the spelling. If the DNS entry is not ready yet, add the host later or enter its IP address.")
		}
		seen := map[netip.Addr]bool{}
		for _, a := range found {
			if !seen[a] {
				seen[a] = true
				s.Addresses = append(s.Addresses, a)
			}
		}
	}

	allowed, err := filterAllowed(s.Addresses, vals.List("target.allowed_networks"))
	if err != nil {
		return Suggestion{}, err
	}
	if len(allowed) == 0 {
		return Suggestion{}, apperr.New("network_not_allowed",
			fmt.Sprintf("%s resolves to %s, which lies outside the networks Smokeping-ng may monitor.", host, s.Addresses[0]),
			"An administrator can allow the network in the setting target.allowed_networks.")
	}
	s.Addresses = allowed

	res, err := p.Run(ctx, s.Addresses[0].String(), probe.Options{
		Count:          vals.Int("detect.ping_count"),
		PacketInterval: vals.Duration("probe.icmp.packet_interval_ms"),
		Timeout:        vals.Duration("probe.icmp.timeout_ms"),
	})
	switch {
	case ctx.Err() != nil:
		return Suggestion{}, ctx.Err()
	case err != nil:
		s.Notes = append(s.Notes, err.Error())
	case len(res.RTTs) > 0:
		s.Reachable = true
	default:
		s.Notes = append(s.Notes, "The host did not answer the test pings. It may block pings or be switched off. "+
			"You can still add it; the graph will show what happens over time.")
	}

	s.Checks = []CheckProposal{{
		Kind:        "icmp",
		StepSeconds: int(vals.Duration("check.step_seconds").Seconds()),
		Count:       vals.Int("probe.icmp.count"),
	}}
	return s, nil
}

// filterAllowed keeps the addresses inside the allowed networks. An empty list allows every address.
func filterAllowed(addrs []netip.Addr, networks []string) ([]netip.Addr, error) {
	if len(networks) == 0 {
		return addrs, nil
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
	var out []netip.Addr
	for _, a := range addrs {
		plain := a.WithZone("").Unmap()
		for _, p := range prefixes {
			if p.Contains(plain) {
				out = append(out, a)
				break
			}
		}
	}
	return out, nil
}

// AddressAllowed reports whether a host may be monitored under the networks of the setting target.allowed_networks.
// A name passes: where it points is only known when it is measured. An IP address must lie inside one of the networks;
// without networks everything is allowed.
func AddressAllowed(host string, networks []string) (bool, error) {
	a, err := netip.ParseAddr(host)
	if err != nil {
		return true, nil
	}
	allowed, err := filterAllowed([]netip.Addr{a}, networks)
	if err != nil {
		return false, err
	}
	return len(allowed) > 0, nil
}
