package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func noEnv(string) string { return "" }

func TestAllDefaultsAreValid(t *testing.T) {
	for _, s := range Registry() {
		if err := Validate(s.Key, s.Default); err != nil {
			t.Errorf("default of %s is invalid: %v", s.Key, err)
		}
	}
}

func TestRegistryHasHelpAndDefaultForEverySetting(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range Registry() {
		if s.Key == "" || strings.TrimSpace(s.Help) == "" {
			t.Errorf("setting %q needs a key and a help text", s.Key)
		}
		if seen[s.Key] {
			t.Errorf("duplicate key %s", s.Key)
		}
		seen[s.Key] = true
		if s.Default == "" && !s.AllowEmpty {
			t.Errorf("setting %s has no default and does not allow empty values", s.Key)
		}
	}
}

func TestValidateRejectsOutOfRange(t *testing.T) {
	err := Validate("check.step_seconds", "2")
	if err == nil {
		t.Fatal("expected an error for 2")
	}
	msg := err.Error()
	for _, want := range []string{"check.step_seconds", "5", "3600"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q does not mention %q", msg, want)
		}
	}
	if err := Validate("check.step_seconds", "5"); err != nil {
		t.Errorf("lower bound must be valid: %v", err)
	}
	if err := Validate("check.step_seconds", "3600"); err != nil {
		t.Errorf("upper bound must be valid: %v", err)
	}
	if err := Validate("check.step_seconds", "3601"); err == nil {
		t.Error("3601 must be rejected")
	}
}

func TestValidateRejectsNonNumbers(t *testing.T) {
	err := Validate("probe.icmp.count", "twenty")
	if err == nil || !strings.Contains(err.Error(), "whole number") {
		t.Fatalf("want a whole-number message, got %v", err)
	}
}

func TestValidateUnknownKey(t *testing.T) {
	err := Validate("no.such.key", "1")
	if err == nil || !strings.Contains(err.Error(), "no.such.key") {
		t.Fatalf("want an unknown-setting message naming the key, got %v", err)
	}
}

func TestRollupsListParsing(t *testing.T) {
	if err := Validate("retention.rollups", "300:90,3600:730"); err != nil {
		t.Fatalf("valid list rejected: %v", err)
	}
	for _, bad := range []string{"300", "300:", ":90", "a:b", "300:0", "0:90", "300:90,"} {
		if err := Validate("retention.rollups", bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestAllowedNetworksValidation(t *testing.T) {
	if err := Validate("target.allowed_networks", ""); err != nil {
		t.Errorf("empty list means all networks: %v", err)
	}
	if err := Validate("target.allowed_networks", "10.0.0.0/8, 2001:db8::/32"); err != nil {
		t.Errorf("valid CIDR list rejected: %v", err)
	}
	if err := Validate("target.allowed_networks", "10.0.0.0/33"); err == nil {
		t.Error("invalid CIDR must be rejected")
	}
}

func TestLossColorStepsValidation(t *testing.T) {
	if err := Validate("graph.loss_color_steps", "0:#00ff00,1:#ff0000"); err != nil {
		t.Errorf("valid steps rejected: %v", err)
	}
	for _, bad := range []string{"0:green", "1.5:#ff0000", "0:#ff0000,0:#00ff00", "#ff0000"} {
		if err := Validate("graph.loss_color_steps", bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestListenValidation(t *testing.T) {
	for _, ok := range []string{":8080", "127.0.0.1:9000", "[::1]:8080"} {
		if err := Validate("server.listen", ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"8080", "host", ":99999", ":x"} {
		if err := Validate("server.listen", bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestEnvKeyMapping(t *testing.T) {
	env := func(k string) string {
		if k == "SPNG_PROBE_ICMP_COUNT" {
			return "7"
		}
		return ""
	}
	v, err := Load("", env, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Int("probe.icmp.count"); got != 7 {
		t.Fatalf("probe.icmp.count = %d, want 7", got)
	}
}

func TestLoadPrecedence(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "spng.conf")
	content := "# comment\ncheck.step_seconds = 60\n\nprobe.icmp.count=11\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(k string) string {
		if k == "SPNG_CHECK_STEP_SECONDS" {
			return "90"
		}
		return ""
	}

	v, err := Load(file, env, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Int("check.step_seconds"); got != 90 {
		t.Errorf("env must beat file: got %d, want 90", got)
	}
	if got := v.Int("probe.icmp.count"); got != 11 {
		t.Errorf("file must beat default: got %d, want 11", got)
	}

	v, err = Load(file, env, map[string]string{"check.step_seconds": "120"})
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Int("check.step_seconds"); got != 120 {
		t.Errorf("database must beat env: got %d, want 120", got)
	}
	if got := v.Int("probe.icmp.timeout_ms"); got != 1000 {
		t.Errorf("default expected: got %d, want 1000", got)
	}
}

func TestLoadRejectsInvalidValueNamingTheSource(t *testing.T) {
	env := func(k string) string {
		if k == "SPNG_CHECK_STEP_SECONDS" {
			return "2"
		}
		return ""
	}
	_, err := Load("", env, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"SPNG_CHECK_STEP_SECONDS", "check.step_seconds"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q must mention %q", err.Error(), want)
		}
	}
}

func TestLoadRejectsUnknownKeyInFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "spng.conf")
	if err := os.WriteFile(file, []byte("check.step_secs = 5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(file, noEnv, nil)
	if err == nil || !strings.Contains(err.Error(), "check.step_secs") {
		t.Fatalf("want an error naming the unknown key, got %v", err)
	}
}

func TestLoadMissingFileIsReadable(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "absent.conf"), noEnv, nil)
	if err == nil || !strings.Contains(err.Error(), "absent.conf") {
		t.Fatalf("want an error naming the file, got %v", err)
	}
}

func TestDurationUsesSettingUnit(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{
		"check.step_seconds":            "45",
		"probe.icmp.packet_interval_ms": "250",
		"auth.session_ttl_hours":        "2",
		"retention.raw_days":            "3",
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]time.Duration{
		"check.step_seconds":            45 * time.Second,
		"probe.icmp.packet_interval_ms": 250 * time.Millisecond,
		"auth.session_ttl_hours":        2 * time.Hour,
		"retention.raw_days":            72 * time.Hour,
	}
	for key, want := range cases {
		if got := v.Duration(key); got != want {
			t.Errorf("Duration(%s) = %v, want %v", key, got, want)
		}
	}
}

func TestListTrimsAndDropsEmpty(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{"target.allowed_networks": " 10.0.0.0/8 , 192.168.0.0/16 "})
	if err != nil {
		t.Fatal(err)
	}
	got := v.List("target.allowed_networks")
	if len(got) != 2 || got[0] != "10.0.0.0/8" || got[1] != "192.168.0.0/16" {
		t.Fatalf("List = %q", got)
	}
	v, _ = Load("", noEnv, nil)
	if got := v.List("target.allowed_networks"); len(got) != 0 {
		t.Fatalf("empty setting must give an empty list, got %q", got)
	}
}

func TestImportSettingsValidation(t *testing.T) {
	for _, ok := range []string{"1", "1000", "100000"} {
		if err := Validate("import.max_entries", ok); err != nil {
			t.Errorf("import.max_entries %s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"0", "100001", "many"} {
		if err := Validate("import.max_entries", bad); err == nil {
			t.Errorf("import.max_entries %s must be rejected", bad)
		}
	}
	if err := Validate("import.smokeping_ping_probes", "FPing, FPing6, Custom_Ping"); err != nil {
		t.Errorf("valid probe list rejected: %v", err)
	}
	for _, bad := range []string{"", "FPing,,x", "9Ping", "F Ping", "FPing;DNS"} {
		if err := Validate("import.smokeping_ping_probes", bad); err == nil {
			t.Errorf("probe list %q must be rejected", bad)
		}
	}
}

func TestTraceSettingsRegistered(t *testing.T) {
	ints := []struct {
		key      string
		def      string
		min, max int
		unit     string
	}{
		{"trace.max_hops", "30", 1, 64, ""},
		{"trace.probes_per_hop", "3", 1, 10, ""},
		{"trace.timeout_ms", "1000", 100, 10000, "ms"},
		{"trace.give_up_after_silent_hops", "5", 1, 30, ""},
		{"trace.min_interval_seconds", "300", 0, 86400, "s"},
		{"trace.max_concurrent", "2", 1, 16, ""},
		{"trace.keep_days", "30", 1, 3650, "d"},
		{"trace.notification_wait_seconds", "10", 0, 120, "s"},
		{"trace.highlight_loss_percent", "30", 1, 100, ""},
		{"trace.highlight_jump_ms", "50", 1, 5000, "ms"},
	}
	for _, c := range ints {
		s, ok := byKey[c.key]
		if !ok {
			t.Errorf("%s is not registered", c.key)
			continue
		}
		if s.Default != c.def || s.Unit != c.unit {
			t.Errorf("%s: default %q unit %q, want %q %q", c.key, s.Default, s.Unit, c.def, c.unit)
		}
		if s.Min == nil || s.Max == nil || int(*s.Min) != c.min || int(*s.Max) != c.max {
			t.Errorf("%s: bounds are not %d to %d", c.key, c.min, c.max)
		}
		if err := Validate(c.key, strconv.Itoa(c.min)); err != nil {
			t.Errorf("%s: lower bound must be valid: %v", c.key, err)
		}
		if err := Validate(c.key, strconv.Itoa(c.max)); err != nil {
			t.Errorf("%s: upper bound must be valid: %v", c.key, err)
		}
		for _, bad := range []int{c.min - 1, c.max + 1} {
			err := Validate(c.key, strconv.Itoa(bad))
			if err == nil || !strings.Contains(err.Error(), c.key) {
				t.Errorf("%s: %d must be rejected with a message that names the setting, got %v", c.key, bad, err)
			}
		}
	}
	for _, key := range []string{"trace.enabled", "trace.on_alarm", "trace.resolve_names"} {
		s, ok := byKey[key]
		if !ok {
			t.Errorf("%s is not registered", key)
			continue
		}
		if s.Default != "on" || len(s.Options) != 2 {
			t.Errorf("%s: want default on with the options on and off, got %q %v", key, s.Default, s.Options)
		}
		if err := Validate(key, "off"); err != nil {
			t.Errorf("%s: off must be valid: %v", key, err)
		}
		if err := Validate(key, "maybe"); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: maybe must be rejected with a message that names the setting, got %v", key, err)
		}
	}
}
