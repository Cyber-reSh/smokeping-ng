package config

import (
	"strings"
	"testing"
	"time"
)

func TestNewProbeSettingsHaveTheirDefaults(t *testing.T) {
	v, err := Load("", noEnv, nil)
	if err != nil {
		t.Fatal(err)
	}
	ints := map[string]int{
		"probe.tcp.count": 5, "probe.http.count": 3, "probe.dns.count": 5,
		"probe.http.follow_redirects": 3, "probe.http.max_body_kb": 64, "probe.http.cert_warn_days": 14,
	}
	for k, want := range ints {
		if got := v.Int(k); got != want {
			t.Errorf("%s = %d, want %d", k, got, want)
		}
	}
	durations := map[string]time.Duration{
		"probe.tcp.interval_ms": 200 * time.Millisecond, "probe.tcp.timeout_ms": 2 * time.Second,
		"probe.http.interval_ms": time.Second, "probe.http.timeout_ms": 5 * time.Second,
		"probe.dns.interval_ms": 200 * time.Millisecond, "probe.dns.timeout_ms": 2 * time.Second,
		"detect.port_timeout_ms": 500 * time.Millisecond,
	}
	for k, want := range durations {
		if got := v.Duration(k); got != want {
			t.Errorf("%s = %v, want %v", k, got, want)
		}
	}
	strs := map[string]string{
		"probe.http.ok_status": "200-399", "probe.http.verify_certificate": "on", "probe.http.user_agent": "Smokeping-ng/{version}",
		"probe.tcp.ip_version": "auto", "probe.http.ip_version": "auto", "probe.dns.ip_version": "auto",
		"probe.tcp.source_address": "", "probe.http.source_address": "", "probe.dns.source_address": "",
		"probe.dns.resolver": "", "alerts.default_check_kind": "",
	}
	for k, want := range strs {
		if got := v.String(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if got := strings.Join(v.List("detect.ports"), ","); got != "22,80,443" {
		t.Errorf("detect.ports = %q", got)
	}
	if got := strings.Join(v.List("detect.https_ports"), ","); got != "443,8443" {
		t.Errorf("detect.https_ports = %q", got)
	}
	if got := strings.Join(v.List("detect.http_ports"), ","); got != "80,8080" {
		t.Errorf("detect.http_ports = %q", got)
	}
}

func TestNewProbeSettingsAcceptOtherValues(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{"probe.http.count": "7", "probe.dns.timeout_ms": "500", "detect.ports": "22, 8080", "probe.dns.resolver": "10.0.0.53"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Int("probe.http.count") != 7 || v.Duration("probe.dns.timeout_ms") != 500*time.Millisecond {
		t.Errorf("other values were not taken over")
	}
	if got := strings.Join(v.List("detect.ports"), ","); got != "22,8080" {
		t.Errorf("detect.ports = %q", got)
	}
	if v.String("probe.dns.resolver") != "10.0.0.53" {
		t.Errorf("resolver = %q", v.String("probe.dns.resolver"))
	}
}

func TestProbeSettingBoundsAreEnforced(t *testing.T) {
	for _, c := range []struct{ key, bad string }{
		{"probe.tcp.count", "0"}, {"probe.http.count", "21"}, {"probe.http.timeout_ms", "99"},
		{"probe.http.follow_redirects", "21"}, {"probe.http.max_body_kb", "0"}, {"probe.http.cert_warn_days", "366"},
		{"probe.http.verify_certificate", "maybe"}, {"probe.tcp.ip_version", "5"}, {"probe.dns.source_address", "not-an-ip"},
		{"probe.dns.resolver", "example.org"}, {"detect.port_timeout_ms", "49"},
	} {
		if err := Validate(c.key, c.bad); err == nil {
			t.Errorf("%s = %q must be rejected", c.key, c.bad)
		}
	}
	for _, ok := range []string{"10.0.0.53", "10.0.0.53:5353", "2001:db8::1", "[2001:db8::1]:53", ""} {
		if err := Validate("probe.dns.resolver", ok); err != nil {
			t.Errorf("resolver %q must be accepted: %v", ok, err)
		}
	}
}

func TestPortListRuleRejectsBadPorts(t *testing.T) {
	for _, bad := range []string{"0", "70000", "80, 80", "abc", "22,,80"} {
		err := Validate("detect.ports", bad)
		if err == nil {
			t.Errorf("detect.ports %q must be rejected", bad)
			continue
		}
		if !strings.Contains(err.Error(), "detect.ports") {
			t.Errorf("error %q must name the setting", err)
		}
	}
	long := make([]string, 21)
	for i := range long {
		long[i] = strings.Repeat("1", 1) + strings.Repeat("0", 0) + string(rune('0'+i%10)) + string(rune('0'+i/10)) + "1"
	}
	if err := Validate("detect.ports", strings.Join(long, ", ")); err == nil {
		t.Error("more than 20 ports must be rejected")
	}
	if err := Validate("detect.ports", "22, 8080"); err != nil {
		t.Errorf("a valid list was rejected: %v", err)
	}
}

func TestDefaultCheckKindAllowsEmptyAndKnownKinds(t *testing.T) {
	for _, ok := range []string{"", "icmp", "tcp", "http", "dns"} {
		if err := Validate("alerts.default_check_kind", ok); err != nil {
			t.Errorf("%q must be accepted: %v", ok, err)
		}
	}
	err := Validate("alerts.default_check_kind", "gopher")
	if err == nil || !strings.Contains(err.Error(), "icmp, tcp, http, dns") {
		t.Errorf("err = %v, want the list of kinds", err)
	}
}
