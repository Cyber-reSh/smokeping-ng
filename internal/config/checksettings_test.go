package config

import (
	"strings"
	"testing"
)

func TestNormalizeCheckSettings(t *testing.T) {
	got, err := NormalizeCheckSettings("icmp", map[string]any{"count": float64(10), "packetSize": "1200", "ipVersion": "6", "sourceAddress": " 2001:db8::5 "})
	if err != nil {
		t.Fatal(err)
	}
	if got["count"] != 10 || got["packetSize"] != 1200 || got["ipVersion"] != "6" || got["sourceAddress"] != "2001:db8::5" {
		t.Errorf("normalized = %#v", got)
	}
	empty, err := NormalizeCheckSettings("icmp", map[string]any{"count": nil, "sourceAddress": "", "ipVersion": ""})
	if err != nil || empty != nil {
		t.Errorf("empty values must clear the settings, got %v, %v", empty, err)
	}
}

func TestNormalizeCheckSettingsExplainsEachMistake(t *testing.T) {
	cases := []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"count": float64(2)}, "The number of pings must be between 3 and 100, got 2"},
		{map[string]any{"count": float64(10.5)}, "The number of pings must be a whole number"},
		{map[string]any{"packetSize": float64(8)}, "The packet size must be between 16 and 1400"},
		{map[string]any{"packetSize": "big"}, "The packet size must be a whole number"},
		{map[string]any{"ipVersion": "5"}, "must be one of: auto, 4, 6"},
		{map[string]any{"sourceAddress": "eth0"}, `"eth0" is not an IP address`},
		{map[string]any{"colour": "red"}, `A check has no setting named "colour". Use one of: count, ipVersion, packetSize, sourceAddress.`},
		{map[string]any{"count": true}, "wrong type"},
	}
	for _, c := range cases {
		_, err := NormalizeCheckSettings("icmp", c.in)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: error %v, want it to contain %q", c.in, err, c.want)
		}
	}
}

func TestResolveFollowsTheSettingsUnlessTheCheckHasItsOwn(t *testing.T) {
	v, err := Load("", func(string) string { return "" }, map[string]string{
		"probe.icmp.count": "7", "probe.icmp.packet_size": "100", "probe.icmp.ip_version": "4", "probe.icmp.source_address": "192.0.2.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if e := ParseCheckSettings(nil).Resolve(v); e != (Effective{Count: 7, PacketSize: 100, IPVersion: 4, SourceAddress: "192.0.2.1"}) {
		t.Errorf("follows settings: %+v", e)
	}
	own := ParseCheckSettings(map[string]any{"count": float64(30), "packetSize": 900, "ipVersion": "6", "sourceAddress": "2001:db8::1"})
	if e := own.Resolve(v); e != (Effective{Count: 30, PacketSize: 900, IPVersion: 6, SourceAddress: "2001:db8::1"}) {
		t.Errorf("own settings: %+v", e)
	}
	if e := ParseCheckSettings(map[string]any{"ipVersion": "auto"}).Resolve(v); e.IPVersion != 0 {
		t.Errorf("auto must override the setting 4, got %d", e.IPVersion)
	}
}

func TestProbeSettingValidation(t *testing.T) {
	for key, bad := range map[string]string{"probe.icmp.packet_size": "15", "probe.icmp.ip_version": "7", "probe.icmp.source_address": "not-an-ip"} {
		if Validate(key, bad) == nil {
			t.Errorf("%s = %q must be refused", key, bad)
		}
	}
	if err := Validate("probe.icmp.source_address", ""); err != nil {
		t.Errorf("an empty source address is the default: %v", err)
	}
}
