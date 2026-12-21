// Package agent is the side of Smokeping-ng that measures from another place: it asks the server for its checks,
// measures them with the same probes as the server and delivers the rounds.
package agent

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/probe"
)

// Config is what an agent needs: the address of the server, its token and the networks it may measure.
type Config struct {
	Server string
	Token  string
	Allow  []string // networks in CIDR notation; empty allows what the server allows
	Status string   // path of the status file; empty writes none
	Buffer string   // path of the file for rounds that wait for the server; empty keeps them in memory only
}

// The keys of the configuration file and the environment variables that override them.
const (
	EnvServer = "SPNG_SATELLITE_SERVER"
	EnvToken  = "SPNG_SATELLITE_TOKEN"
	EnvAllow  = "SPNG_SATELLITE_ALLOW"
	EnvStatus = "SPNG_SATELLITE_STATUS"
	EnvBuffer = "SPNG_SATELLITE_BUFFER"
)

// legacyEnv names the variables of the time the satellite was called agent; they keep working.
var legacyEnv = map[string]string{
	EnvServer: "SPNG_AGENT_SERVER",
	EnvToken:  "SPNG_AGENT_TOKEN",
	EnvAllow:  "SPNG_AGENT_ALLOW",
	EnvStatus: "SPNG_AGENT_STATUS",
}

// env reads an environment variable of the satellite, also under its former name.
func env(getenv func(string) string, name string) string {
	if v := getenv(name); v != "" {
		return v
	}
	if former := legacyEnv[name]; former != "" {
		return getenv(former)
	}
	return ""
}

func invalid(msg, hint string) error { return apperr.New("invalid_agent_config", msg, hint) }

func splitList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Parse reads the configuration file text, then the environment, then the values given on the command line; a later
// source wins. It checks the result and says what to change.
func Parse(file string, getenv func(string) string, flags Config) (Config, error) {
	var c Config
	for n, line := range strings.Split(file, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return Config{}, invalid(fmt.Sprintf("Line %d of the satellite configuration has no \"=\".", n+1), "Write one setting per line as key = value.")
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "server":
			c.Server = value
		case "token":
			c.Token = value
		case "allow":
			c.Allow = splitList(value)
		case "status":
			c.Status = value
		case "buffer":
			c.Buffer = value
		default:
			return Config{}, invalid(fmt.Sprintf("The satellite configuration names the unknown setting %q in line %d.", key, n+1), "Use server, token, allow, status and buffer.")
		}
	}
	if v := env(getenv, EnvServer); v != "" {
		c.Server = v
	}
	if v := env(getenv, EnvToken); v != "" {
		c.Token = v
	}
	if v := env(getenv, EnvAllow); v != "" {
		c.Allow = splitList(v)
	}
	if v := env(getenv, EnvStatus); v != "" {
		c.Status = v
	}
	if v := env(getenv, EnvBuffer); v != "" {
		c.Buffer = v
	}
	if flags.Server != "" {
		c.Server = flags.Server
	}
	if flags.Token != "" {
		c.Token = flags.Token
	}
	if flags.Allow != nil {
		c.Allow = flags.Allow
	}
	c.Server = strings.TrimRight(strings.TrimSpace(c.Server), "/")
	c.Token = strings.TrimSpace(c.Token)
	return c, c.Validate()
}

// Validate checks the configuration.
func (c Config) Validate() error {
	if c.Server == "" {
		return invalid("The satellite does not know its server.", "Give it with --server https://… or the environment variable "+EnvServer+".")
	}
	u, err := url.Parse(c.Server)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return invalid(fmt.Sprintf("The server address %q is not an http or https address.", c.Server), "Use the address of the web interface, for example https://spng.example.org.")
	}
	if !strings.HasPrefix(c.Token, "spng_") {
		return invalid("The token of the satellite is missing or not a Smokeping-ng token.",
			"Copy the token from the page Satellites of the server; it starts with spng_. Give it with --token or "+EnvToken+".")
	}
	for _, n := range c.Allow {
		if _, err := netip.ParsePrefix(n); err != nil {
			return invalid(fmt.Sprintf("The allowed network %q is not in CIDR notation.", n), "Write networks like 10.0.0.0/8 or 2001:db8::/32, separated by commas.")
		}
	}
	return nil
}

// Content is the configuration file that spng agent install writes.
func (c Config) Content() string {
	var b strings.Builder
	b.WriteString("# Smokeping-ng satellite. One setting per line as key = value.\n")
	b.WriteString("# The token is secret: keep this file readable for the satellite only.\n")
	fmt.Fprintf(&b, "server = %s\ntoken = %s\n", c.Server, c.Token)
	if len(c.Allow) > 0 {
		fmt.Fprintf(&b, "allow = %s\n", strings.Join(c.Allow, ", "))
	}
	if c.Status != "" {
		fmt.Fprintf(&b, "status = %s\n", c.Status)
	}
	if c.Buffer != "" {
		fmt.Fprintf(&b, "buffer = %s\n", c.Buffer)
	}
	return b.String()
}

// LocalGuard builds the guard of the allowed networks of the agent. An empty list allows every address.
func LocalGuard(networks []string) (probe.Guard, error) {
	if len(networks) == 0 {
		return nil, nil
	}
	prefixes := make([]netip.Prefix, 0, len(networks))
	for _, n := range networks {
		p, err := netip.ParsePrefix(n)
		if err != nil {
			return nil, invalid(fmt.Sprintf("The allowed network %q is not in CIDR notation.", n), "Write networks like 10.0.0.0/8.")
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
		return apperr.New("network_not_allowed",
			fmt.Sprintf("The address %s lies outside the networks this satellite may measure (--allow).", plain),
			"Widen the list allow in the configuration of the satellite, or take this place off the check.")
	}, nil
}
