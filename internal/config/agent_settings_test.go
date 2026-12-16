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
		{"agent.offline_after_seconds", "59", "3601", "60", "3600"},
		{"agent.poll_seconds", "4", "301", "5", "300"},
		{"agent.push_seconds", "0", "301", "1", "300"},
		{"agent.buffer_hours", "-1", "169", "0", "168"},
		{"agent.max_clock_skew_seconds", "4", "601", "5", "600"},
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
	for key, def := range map[string]string{"agent.offline_after_seconds": "180", "agent.poll_seconds": "15", "agent.push_seconds": "10", "agent.buffer_hours": "24", "agent.max_clock_skew_seconds": "30"} {
		if s, ok := Lookup(key); !ok || s.Default != def || s.Help == "" {
			t.Errorf("%s: %+v, want default %s with help", key, s, def)
		}
	}
}
