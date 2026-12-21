package config

import (
	"strings"
	"testing"
)

func TestAgentSettingsHaveBounds(t *testing.T) {
	cases := []struct {
		key, low, high, ok string
		max                string
	}{
		{"satellite.offline_after_seconds", "59", "3601", "60", "3600"},
		{"satellite.poll_seconds", "4", "301", "5", "300"},
		{"satellite.push_seconds", "0", "301", "1", "300"},
		{"satellite.buffer_hours", "-1", "169", "0", "168"},
		{"satellite.max_clock_skew_seconds", "4", "601", "5", "600"},
	}
	for _, c := range cases {
		if err := Validate(c.key, c.high); err == nil || !strings.Contains(err.Error(), c.max) {
			t.Errorf("%s=%s: %v, want an error naming %s", c.key, c.high, err, c.max)
		}
		if err := Validate(c.key, c.low); err == nil {
			t.Errorf("%s=%s accepted, want refused", c.key, c.low)
		}
		if err := Validate(c.key, c.ok); err != nil {
			t.Errorf("%s=%s: %v, want accepted", c.key, c.ok, err)
		}
	}
	for key, def := range map[string]string{"satellite.offline_after_seconds": "180", "satellite.poll_seconds": "15", "satellite.push_seconds": "10", "satellite.buffer_hours": "24", "satellite.max_clock_skew_seconds": "30"} {
		if s, ok := Lookup(key); !ok || s.Default != def || s.Help == "" {
			t.Errorf("%s: %+v, want default %s with help", key, s, def)
		}
	}
}

func TestAgentSetupSettingsStayOneShellWord(t *testing.T) {
	for key, bad := range map[string][]string{
		"satellite.download_url": {"", "ftp://example.org/spng", "https://example.org/a b", "https://example.org/$(id)", "https://example.org/a;rm"},
		"satellite.image":        {"", "ghcr.io/x/spng:1.0", "ghcr.io/x/spng image", "img`id`"},
	} {
		for _, value := range bad {
			if err := Validate(key, value); err == nil {
				t.Errorf("%s=%q accepted, want refused", key, value)
			}
		}
	}
	for key, good := range map[string]string{
		"satellite.download_url": "http://mirror.example.org:8000/spng/{version}/spng_{os}_{arch}.{format}",
		"satellite.image":        "registry.example.org:5000/tools/spng",
	} {
		if err := Validate(key, good); err != nil {
			t.Errorf("%s=%q: %v, want accepted", key, good, err)
		}
	}
}
