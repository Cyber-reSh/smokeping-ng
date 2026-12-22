package config

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/probe"
)

// ruleError is the result of a failed setting-specific rule.
type ruleError struct{ message, hint string }

// splitStrict splits a comma-separated value and reports empty items, which a plain list would hide.
func splitStrict(value string) ([]string, *ruleError) {
	parts := strings.Split(value, ",")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
		if parts[i] == "" {
			return nil, &ruleError{"the list contains an empty item.", "Remove the extra comma."}
		}
	}
	return parts, nil
}

// ruleHeaderValue keeps a value that becomes an HTTP header on one line of printable characters.
func ruleHeaderValue(value string) *ruleError {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return &ruleError{"the value contains a line break or a control character.", "Write the whole value on one line."}
		}
	}
	return nil
}

func ruleListen(value string) *ruleError {
	_, port, err := net.SplitHostPort(value)
	if err != nil {
		return &ruleError{fmt.Sprintf("%q is not an address with a port.", value), "Use the form :8080 or 127.0.0.1:8080."}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return &ruleError{fmt.Sprintf("the port %q is not a number from 1 to 65535.", port), "Use a port such as 8080."}
	}
	return nil
}

func ruleRollups(value string) *ruleError {
	parts, re := splitStrict(value)
	if re != nil {
		return re
	}
	for _, p := range parts {
		secs, days, ok := strings.Cut(p, ":")
		s, err1 := strconv.Atoi(secs)
		d, err2 := strconv.Atoi(days)
		if !ok || err1 != nil || err2 != nil || s < 1 || d < 1 {
			return &ruleError{fmt.Sprintf("%q is not a pair of bucket-seconds:days.", p), "Use positive numbers like 300:90."}
		}
	}
	return nil
}

func ruleIPAddress(value string) *ruleError {
	if _, err := netip.ParseAddr(value); err != nil {
		return &ruleError{fmt.Sprintf("%q is not an IP address.", value), "Enter an IPv4 or IPv6 address of this machine, for example 192.0.2.10, or leave the field empty."}
	}
	return nil
}

var hostNamePattern = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)*[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.?$`)

func ruleHostOrIP(value string) *ruleError {
	if _, err := netip.ParseAddr(value); err == nil {
		return nil
	}
	if len(value) <= 253 && hostNamePattern.MatchString(value) {
		return nil
	}
	return &ruleError{fmt.Sprintf("%q is neither a host name nor an IP address.", value), "Enter a host name such as one.one.one.one or an IP address such as 1.1.1.1."}
}

var probeNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

func ruleProbeNames(value string) *ruleError {
	parts, re := splitStrict(value)
	if re != nil {
		return re
	}
	for _, p := range parts {
		if !probeNamePattern.MatchString(p) {
			return &ruleError{fmt.Sprintf("%q is not the name of a probe.", p), "Use names as they stand in the SmokePing configuration, for example FPing."}
		}
	}
	return nil
}

func ruleCIDRs(value string) *ruleError {
	parts, re := splitStrict(value)
	if re != nil {
		return re
	}
	for _, p := range parts {
		if _, err := netip.ParsePrefix(p); err != nil {
			return &ruleError{fmt.Sprintf("%q is not a network in CIDR notation.", p), "Use a form like 10.0.0.0/8 or 2001:db8::/32."}
		}
	}
	return nil
}

var (
	colorPattern  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	cookiePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func ruleLossColors(value string) *ruleError {
	parts, re := splitStrict(value)
	if re != nil {
		return re
	}
	last := -1.0
	for _, p := range parts {
		share, color, ok := strings.Cut(p, ":")
		f, err := strconv.ParseFloat(share, 64)
		if !ok || err != nil || f < 0 || f > 1 {
			return &ruleError{fmt.Sprintf("%q is not a loss-share:color pair with a share from 0 to 1.", p), "Use a form like 0.05:#2f8fe0."}
		}
		if !colorPattern.MatchString(color) {
			return &ruleError{fmt.Sprintf("%q is not a color in #rrggbb form.", color), "Use a form like #2f8fe0."}
		}
		if f <= last {
			return &ruleError{"the shares must rise from step to step.", "Sort the steps by share and remove duplicates."}
		}
		last = f
	}
	if last != 1 {
		return &ruleError{"the last step must have the share 1.", "Add a final step such as 1:#e03030 so every loss has a color."}
	}
	return nil
}

func ruleCookieName(value string) *ruleError {
	if !cookiePattern.MatchString(value) {
		return &ruleError{fmt.Sprintf("%q contains characters a cookie name cannot have.", value), "Use letters, digits, underscore and hyphen only."}
	}
	return nil
}

// dataSourceNamePattern is what RRDtool allows in the name of a data source: up to 19 letters, digits, hyphens and
// underscores.
var dataSourceNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,19}$`)

func ruleDataSourceName(value string) *ruleError {
	if !dataSourceNamePattern.MatchString(value) {
		return &ruleError{fmt.Sprintf("%q is not the name of a data source.", value),
			"Use 1 to 19 letters, digits, hyphens or underscores, as in the RRD files, for example ping."}
	}
	return nil
}

// ruleResolverAddress accepts the address of a DNS server: an IP address, or an IP address with a port.
func ruleResolverAddress(value string) *ruleError {
	if _, err := netip.ParseAddr(value); err == nil {
		return nil
	}
	if _, err := netip.ParseAddrPort(value); err == nil {
		return nil
	}
	return &ruleError{fmt.Sprintf("%q is not the address of a DNS server.", value),
		"Enter an IP address such as 10.0.0.53, or an address with a port such as 10.0.0.53:5353, or leave the field empty."}
}

// maxPortListLength is the most ports a port list may hold; every port is tried when an endpoint is added.
const maxPortListLength = 20

func rulePortList(value string) *ruleError {
	parts, re := splitStrict(value)
	if re != nil {
		return re
	}
	if len(parts) > maxPortListLength {
		return &ruleError{fmt.Sprintf("the list holds %d ports, but at most %d are allowed.", len(parts), maxPortListLength), "Remove the ports you do not need."}
	}
	seen := map[int]bool{}
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return &ruleError{fmt.Sprintf("%q is not a port from 1 to 65535.", p), "Use whole numbers such as 22, 80, 443."}
		}
		if seen[n] {
			return &ruleError{fmt.Sprintf("the port %d appears twice.", n), "Remove the duplicate."}
		}
		seen[n] = true
	}
	return nil
}

// ruleStatusList checks a list of status codes and ranges such as "200-399, 401".
func ruleStatusList(value string) *ruleError {
	if _, err := probe.ParseStatusList(value); err != nil {
		e := err.(*apperr.Error)
		return &ruleError{e.Message, e.Hint}
	}
	return nil
}

// ruleURLPath accepts the path part of an address: it starts with / and holds no spaces or control characters.
func ruleURLPath(value string) *ruleError {
	if _, err := pathValue(value); err != nil {
		return &ruleError{"the path must start with / and must not contain spaces or control characters.", "Write the path as in the address bar, for example /.well-known/jmap."}
	}
	return nil
}

// ruleIssuer keeps the name of the issuer usable in an otpauth address: it must not be empty, hold a colon (which
// separates issuer and account there) or control characters.
func ruleIssuer(value string) *ruleError {
	n := utf8.RuneCountInString(strings.TrimSpace(value))
	if n == 0 || n > 64 {
		return &ruleError{fmt.Sprintf("The name needs 1 to 64 characters, %q has %d.", value, n), "Choose a short name, for example Smokeping-ng."}
	}
	if strings.Contains(value, ":") {
		return &ruleError{fmt.Sprintf("%q contains a colon, which authenticator apps read as the end of the name.", value), "Leave out the colon, for example Smokeping-ng Office."}
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return &ruleError{"The name contains control characters.", "Use letters, digits, spaces and common punctuation."}
		}
	}
	return nil
}

// shellSafe reports whether value can stand unquoted in a command a person pastes into a shell: letters, digits and
// the punctuation of addresses and image names.
func shellSafe(value string) bool {
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("./:-_~{}", r)) {
			return false
		}
	}
	return value != ""
}

// ruleDownloadURL accepts an http or https address that can stand in a setup command.
func ruleDownloadURL(value string) *ruleError {
	if !(strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://")) || !shellSafe(value) {
		return &ruleError{fmt.Sprintf("%q is not a plain web address.", value), "Start it with https:// and use letters, digits and . / - _ ~ only, plus the placeholders {version}, {os}, {arch} and {format}."}
	}
	return nil
}

// ruleImageName accepts the name of a container image without a tag.
func ruleImageName(value string) *ruleError {
	if !shellSafe(value) || strings.ContainsAny(value, "{}~") || strings.Contains(value[strings.LastIndex(value, "/")+1:], ":") {
		return &ruleError{fmt.Sprintf("%q is not the name of an image without a tag.", value), "Write it like ghcr.io/brightcolor/spng; the version tag is added by Smokeping-ng."}
	}
	return nil
}
