package detect

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/probe"
)

func TestNormalize(t *testing.T) {
	ok := map[string]string{
		"https://api.example.de/path?q=1":     "api.example.de",
		"  host.example.de ":                  "host.example.de",
		"HOST.Example.DE":                     "host.example.de",
		"münchen.example.de":                  "xn--mnchen-3ya.example.de",
		"[2001:db8::1]":                       "2001:db8::1",
		"2001:db8::1":                         "2001:db8::1",
		"[2001:db8::1]:8443":                  "2001:db8::1",
		"https://[2001:db8::1]:8443/x":        "2001:db8::1",
		"host.example.de:8443":                "host.example.de",
		"192.0.2.10":                          "192.0.2.10",
		"192.0.2.10:80":                       "192.0.2.10",
		"router":                              "router",
		"host.example.de.":                    "host.example.de",
		"http://user:pw@host.example.de:81/p": "host.example.de",
		"example.de/some/path":                "example.de",
		"my_host.example.de":                  "my_host.example.de",
	}
	for in, want := range ok {
		got, err := Normalize(in)
		if err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{"", "   ", "ht!tp://", "http://", "exa mple.de", "-bad.example.de", "bad-.example.de",
		"a..b.example.de", strings.Repeat("a", 64) + ".example.de", "http://:80", "ftp://", "[2001:db8::1", "192.0.2.300"}
	for _, in := range bad {
		_, err := Normalize(in)
		if err == nil {
			t.Errorf("Normalize(%q) must fail", in)
			continue
		}
		if !strings.Contains(err.Error(), "api.example.de") {
			t.Errorf("Normalize(%q): the message must show an example of a valid input: %v", in, err)
		}
	}
}

type fakeResolver struct {
	answers map[string][]netip.Addr
}

func (f fakeResolver) LookupNetIP(_ context.Context, _ string, host string) ([]netip.Addr, error) {
	if a, ok := f.answers[host]; ok {
		return a, nil
	}
	return nil, errors.New("no such host")
}

func vals(t *testing.T, kv map[string]string) config.Values {
	t.Helper()
	v, err := config.Load("", func(string) string { return "" }, kv)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

var replies = &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond, time.Millisecond}}}}

func addr(s string) netip.Addr { return netip.MustParseAddr(s) }

func TestSuggestUnresolvableNameGivesHint(t *testing.T) {
	_, err := Suggest(context.Background(), "nope.example.de", fakeResolver{}, replies, nil, vals(t, nil))
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "nope.example.de") || !strings.Contains(msg, "could not be resolved") {
		t.Errorf("message must name the host and the problem: %q", msg)
	}
}

func TestSuggestUsesSettingsForStepAndCount(t *testing.T) {
	r := fakeResolver{answers: map[string][]netip.Addr{"h.example.de": {addr("192.0.2.1")}}}
	for _, tc := range []struct {
		kv          map[string]string
		step, count int
	}{
		{nil, 30, 20},
		{map[string]string{"check.step_seconds": "60", "probe.icmp.count": "10"}, 60, 10},
	} {
		s, err := Suggest(context.Background(), "h.example.de", r, replies, nil, vals(t, tc.kv))
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Checks) != 1 || s.Checks[0].Kind != "icmp" || s.Checks[0].StepSeconds != tc.step || s.Checks[0].Count != tc.count {
			t.Errorf("checks = %+v, want one icmp check with step %d and count %d", s.Checks, tc.step, tc.count)
		}
		if s.Name != "h.example.de" || s.Host != "h.example.de" || !s.Reachable {
			t.Errorf("suggestion = %+v", s)
		}
	}
}

func TestSuggestDualStackListsBothFamilies(t *testing.T) {
	r := fakeResolver{answers: map[string][]netip.Addr{"d.example.de": {addr("2001:db8::1"), addr("192.0.2.1"), addr("192.0.2.1")}}}
	s, err := Suggest(context.Background(), "d.example.de", r, replies, nil, vals(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Addresses) != 2 {
		t.Fatalf("addresses = %v, want both families without duplicates", s.Addresses)
	}
}

func TestSuggestLiteralAddressNeedsNoDNS(t *testing.T) {
	s, err := Suggest(context.Background(), "[2001:db8::7]:443", fakeResolver{}, replies, nil, vals(t, nil))
	if err != nil || len(s.Addresses) != 1 || s.Addresses[0] != addr("2001:db8::7") {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestSuggestHonorsAllowedNetworks(t *testing.T) {
	r := fakeResolver{answers: map[string][]netip.Addr{
		"in.example.de":    {addr("10.1.2.3")},
		"out.example.de":   {addr("203.0.113.5")},
		"mixed.example.de": {addr("10.1.2.3"), addr("203.0.113.5")},
	}}
	v := vals(t, map[string]string{"target.allowed_networks": "10.0.0.0/8"})
	if _, err := Suggest(context.Background(), "in.example.de", r, replies, nil, v); err != nil {
		t.Errorf("an allowed address must pass: %v", err)
	}
	_, err := Suggest(context.Background(), "out.example.de", r, replies, nil, v)
	if err == nil || !strings.Contains(err.Error(), "target.allowed_networks") {
		t.Errorf("a forbidden address must be refused with the setting named, got %v", err)
	}
	s, err := Suggest(context.Background(), "mixed.example.de", r, replies, nil, v)
	if err != nil || len(s.Addresses) != 1 || s.Addresses[0] != addr("10.1.2.3") {
		t.Errorf("only allowed addresses remain: %+v, %v", s, err)
	}
	if _, err := Suggest(context.Background(), "out.example.de", r, replies, nil, vals(t, nil)); err != nil {
		t.Errorf("an empty setting allows every network: %v", err)
	}
}

func TestSuggestReportsProbeProblemWithoutFailing(t *testing.T) {
	r := fakeResolver{answers: map[string][]netip.Addr{"h.example.de": {addr("192.0.2.1")}}}
	broken := &probe.Fake{Err: probe.ErrNoPermission}
	s, err := Suggest(context.Background(), "h.example.de", r, broken, nil, vals(t, nil))
	if err != nil {
		t.Fatalf("a probe problem must not hide the rest of the suggestion: %v", err)
	}
	if s.Reachable || len(s.Notes) != 1 || !strings.Contains(s.Notes[0], "ping_group_range") {
		t.Errorf("want Reachable=false and the readable problem in Notes, got %+v", s)
	}
}

func TestSuggestUnreachableHostStillSuggestsChecks(t *testing.T) {
	r := fakeResolver{answers: map[string][]netip.Addr{"h.example.de": {addr("192.0.2.1")}}}
	silent := &probe.Fake{Results: []probe.Result{{Sent: 3}}}
	s, err := Suggest(context.Background(), "h.example.de", r, silent, nil, vals(t, nil))
	if err != nil || s.Reachable || len(s.Checks) != 1 {
		t.Fatalf("a host that does not answer can still be monitored: %+v, %v", s, err)
	}
	if len(s.Notes) == 0 {
		t.Error("an unreachable host needs a note that explains why the proposal is still offered")
	}
}

func TestSuggestUsesDetectPingCountSetting(t *testing.T) {
	r := fakeResolver{answers: map[string][]netip.Addr{"h.example.de": {addr("192.0.2.1")}}}
	spy := &optsSpy{}
	if _, err := Suggest(context.Background(), "h.example.de", r, spy, nil, vals(t, map[string]string{"detect.ping_count": "6"})); err != nil {
		t.Fatal(err)
	}
	if spy.opts.Count != 6 {
		t.Errorf("test ping count = %d, want 6", spy.opts.Count)
	}
}

type optsSpy struct{ opts probe.Options }

func (o *optsSpy) Run(_ context.Context, _ string, opts probe.Options) (probe.Result, error) {
	o.opts = opts
	return probe.Result{Sent: opts.Count, RTTs: []time.Duration{time.Millisecond}}, nil
}

func TestAddressRefusal(t *testing.T) {
	nets := []string{"10.0.0.0/8", "2001:db8::/32"}
	denied := []string{"10.9.0.0/16", "127.0.0.0/8"}
	cases := []struct {
		host          string
		allowed, deny []string
		want          string // the code of the refusal; empty when the host may be monitored
	}{
		{"10.1.2.3", nets, nil, ""},
		{"192.0.2.1", nets, nil, "network_not_allowed"},
		{"2001:db8::5", nets, nil, ""},
		{"example.org", nets, denied, ""}, // a name is only checked when it is measured
		{"192.0.2.1", nil, nil, ""},       // no networks allow everything
		{"10.9.1.1", nets, denied, "network_denied"},
		{"127.0.0.1", nil, denied, "network_denied"},
		{"10.1.2.3", nets, denied, ""},
	}
	for _, c := range cases {
		err := AddressRefusal(c.host, c.allowed, c.deny)
		var ae *apperr.Error
		got := ""
		if errors.As(err, &ae) {
			got = ae.Code
		}
		if got != c.want || (err != nil && got == "") {
			t.Errorf("AddressRefusal(%q, %v, %v) = %v; want %q", c.host, c.allowed, c.deny, err, c.want)
		}
	}
	if err := AddressRefusal("10.0.0.1", []string{"nonsense"}, nil); err == nil {
		t.Error("a broken network list must be reported")
	}
}
