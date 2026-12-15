package detect

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"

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
	Label       string `json:"label"` // what a person sees: "Ping", "TCP 22", "HTTPS /"
	// Settings are the own settings of the check, for example {"port": 22} for a TCP check.
	Settings map[string]any `json:"settings,omitempty"`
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

// Suggest examines what was typed and proposes checks. It resolves the name, applies the setting
// target.allowed_networks and sends a few test pings (setting detect.ping_count). The ping check is always
// proposed, taking step and packet count from the settings check.step_seconds and probe.icmp.count. Then it asks
// the ports of the setting detect.ports at the same time and adds a check for every open one: an HTTPS check for
// the ports of detect.https_ports, an HTTP check for those of detect.http_ports and a TCP check for the rest.
// ports may be nil, which skips this step.
//
// A host that does not answer still gets a proposal, with a note; a problem with the test ping itself ends up in
// the notes as well. Only a name that cannot be resolved, a network that is not allowed or an unreadable
// input stop Suggest with an error.
func Suggest(ctx context.Context, input string, r Resolver, p probe.Probe, ports PortProber, vals config.Values) (Suggestion, error) {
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
	pingFailed := false
	switch {
	case ctx.Err() != nil:
		return Suggestion{}, ctx.Err()
	case err != nil:
		s.Notes = append(s.Notes, err.Error())
	case len(res.RTTs) > 0:
		s.Reachable = true
	default:
		pingFailed = true
	}

	step := int(vals.Duration("check.step_seconds").Seconds())
	s.Checks = []CheckProposal{{Kind: "icmp", StepSeconds: step, Count: vals.Int("probe.icmp.count"), Label: "Ping"}}

	var open []int
	if ports != nil {
		open = openPorts(ctx, ports, s.Addresses[0], vals)
		if ctx.Err() != nil {
			return Suggestion{}, ctx.Err()
		}
	}
	https, http := portList(vals, "detect.https_ports"), portList(vals, "detect.http_ports")
	for _, port := range open {
		s.Checks = append(s.Checks, proposalFor(port, https, http, step, host, vals))
	}
	if len(open) > 0 {
		s.Reachable = true
	}
	if pingFailed {
		if len(open) > 0 {
			s.Notes = append(s.Notes, "The host does not answer pings, but "+portsOpen(open)+".")
		} else {
			s.Notes = append(s.Notes, "The host did not answer the test pings. It may block pings or be switched off. "+
				"You can still add it; the graph will show what happens over time.")
		}
	}
	return s, nil
}

// proposalFor makes the check that fits an open port.
func proposalFor(port int, https, http []int, step int, host string, vals config.Values) CheckProposal {
	switch {
	case contains(https, port) || contains(http, port):
		scheme := "http"
		if contains(https, port) {
			scheme = "https"
		}
		settings := map[string]any{"scheme": scheme, "port": port}
		return CheckProposal{Kind: "http", StepSeconds: step, Count: vals.Int("probe.http.count"), Settings: settings,
			Label: config.CheckLabel("http", settings, host)}
	default:
		settings := map[string]any{"port": port}
		return CheckProposal{Kind: "tcp", StepSeconds: step, Count: vals.Int("probe.tcp.count"), Settings: settings,
			Label: config.CheckLabel("tcp", settings, host)}
	}
}

// portsOpen writes "port 443 is open" or "ports 22, 443 are open".
func portsOpen(open []int) string {
	if len(open) == 1 {
		return "port " + strconv.Itoa(open[0]) + " is open"
	}
	text := ""
	for i, p := range open {
		if i > 0 {
			text += ", "
		}
		text += strconv.Itoa(p)
	}
	return "ports " + text + " are open"
}

// filterAllowed keeps the addresses inside the allowed networks. An empty list allows every address.
func filterAllowed(addrs []netip.Addr, networks []string) ([]netip.Addr, error) {
	guard, err := probe.NetworkGuard(networks)
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, a := range addrs {
		if guard(a) == nil {
			out = append(out, a)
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
