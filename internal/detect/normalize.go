// Package detect turns what a person types when adding an endpoint into a proposal of checks.
package detect

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"golang.org/x/net/idna"
)

var (
	labelPattern  = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?$`)
	schemePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*$`)
	portPattern   = regexp.MustCompile(`^[0-9]{1,5}$`)
)

func invalidInput(input string) error {
	return apperr.New("invalid_input",
		fmt.Sprintf("%q is not a host name, an IP address or a URL.", strings.TrimSpace(input)),
		"Enter something like api.example.de, 192.0.2.10 or https://api.example.de/health.")
}

// Normalize extracts the host from whatever was typed: a name, an IP address (IPv6 with or without
// brackets), a host with port, or a full URL. Names are lower-cased and international names are converted to
// their ASCII form (punycode). The result is a name or an IP address.
func Normalize(input string) (string, error) {
	in := strings.TrimSpace(input)
	if in == "" {
		return "", invalidInput(input)
	}

	bare := in
	if strings.HasPrefix(in, "[") && strings.HasSuffix(in, "]") {
		bare = in[1 : len(in)-1]
	}
	if a, err := netip.ParseAddr(bare); err == nil {
		return a.String(), nil
	}

	rest := in
	if i := strings.Index(rest, "://"); i >= 0 {
		if !schemePattern.MatchString(rest[:i]) {
			return "", invalidInput(input)
		}
		rest = rest[i+3:]
	} else {
		rest = strings.TrimPrefix(rest, "//")
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		rest = rest[at+1:]
	}

	var host string
	switch {
	case strings.HasPrefix(rest, "["):
		end := strings.Index(rest, "]")
		if end < 0 {
			return "", invalidInput(input)
		}
		host = rest[1:end]
		if tail := rest[end+1:]; tail != "" && !(strings.HasPrefix(tail, ":") && portPattern.MatchString(tail[1:])) {
			return "", invalidInput(input)
		}
	case strings.Count(rest, ":") == 1:
		var port string
		host, port, _ = strings.Cut(rest, ":")
		if !portPattern.MatchString(port) {
			return "", invalidInput(input)
		}
	case strings.Contains(rest, ":"):
		return "", invalidInput(input)
	default:
		host = rest
	}

	if a, err := netip.ParseAddr(host); err == nil {
		return a.String(), nil
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return "", invalidInput(input)
	}
	if !isASCII(host) {
		ascii, err := idna.Lookup.ToASCII(host)
		if err != nil {
			return "", invalidInput(input)
		}
		host = ascii
	}
	if len(host) > 253 {
		return "", invalidInput(input)
	}
	labels := strings.Split(host, ".")
	for _, l := range labels {
		if !labelPattern.MatchString(l) {
			return "", invalidInput(input)
		}
	}
	if isDigits(labels[len(labels)-1]) { // looks like an IPv4 address but is not a valid one
		return "", invalidInput(input)
	}
	return host, nil
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}
