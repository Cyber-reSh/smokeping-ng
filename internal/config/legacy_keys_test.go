package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The agent was renamed satellite: a configuration file, an environment variable or a saved value under the former
// name must keep working, and the new name wins when both are given.
func TestFormerSettingNamesKeepWorking(t *testing.T) {
	file := filepath.Join(t.TempDir(), "spng.conf")
	if err := os.WriteFile(file, []byte("agent.poll_seconds = 20\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := Load(file, noEnv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Int("satellite.poll_seconds"); got != 20 {
		t.Errorf("file with the former name: satellite.poll_seconds = %d, want 20", got)
	}

	env := func(name string) string {
		return map[string]string{"SPNG_AGENT_PUSH_SECONDS": "7", "SPNG_PATHS_TEST_ADDRESS": "192.0.2.9", "SPNG_SATELLITE_BUFFER_HOURS": "12", "SPNG_AGENT_BUFFER_HOURS": "99"}[name]
	}
	v, err = Load("", env, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Int("satellite.push_seconds") != 7 || v.String("uplink.test_address") != "192.0.2.9" {
		t.Errorf("former environment names not read: push %d, address %q", v.Int("satellite.push_seconds"), v.String("uplink.test_address"))
	}
	if v.Int("satellite.buffer_hours") != 12 {
		t.Errorf("both names set: satellite.buffer_hours = %d, want 12 from the new name", v.Int("satellite.buffer_hours"))
	}

	v, err = Load("", noEnv, map[string]string{"agent.max_problem_characters": "300", "alerts.path_settle_seconds": "90"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Int("satellite.max_problem_characters") != 300 || v.Int("alerts.place_settle_seconds") != 90 {
		t.Errorf("saved values under the former names not read")
	}
}
