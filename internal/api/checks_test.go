package api

import (
	"strings"
	"testing"
)

func TestPatchCheckStoresOwnPingSettingsAndReloadsTheScheduler(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, check := h.host("Router")
	before := h.sched.reloads.Load()
	resp, out := h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{
		"settings": map[string]any{"count": 10, "packetSize": 1200, "ipVersion": "4", "sourceAddress": "192.0.2.10"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("patch: %d %v", resp.StatusCode, out)
	}
	got := out["check"].(map[string]any)["settings"].(map[string]any)
	if num(got["count"]) != 10 || num(got["packetSize"]) != 1200 || got["ipVersion"] != "4" || got["sourceAddress"] != "192.0.2.10" {
		t.Errorf("settings = %v", got)
	}
	if h.sched.reloads.Load() != before+1 {
		t.Error("the scheduler must read the checks again")
	}
	_, list := h.call("GET", "/api/v1/targets", nil)
	saved := list["checks"].([]any)[0].(map[string]any)["settings"].(map[string]any)
	if num(saved["packetSize"]) != 1200 {
		t.Errorf("the list shows %v", saved)
	}

	// an empty object makes the check follow the settings again
	_, cleared := h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"settings": map[string]any{}})
	if _, has := cleared["check"].(map[string]any)["settings"]; has {
		t.Errorf("cleared check still has settings: %v", cleared)
	}
}

func TestPatchCheckExplainsMistakes(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, check := h.host("Router")
	url := "/api/v1/checks/" + itoa(check)
	cases := []struct {
		body map[string]any
		code int
		want string
	}{
		{map[string]any{"settings": map[string]any{"count": 1}}, 422, "The number of pings must be between 3 and 100"},
		{map[string]any{"settings": map[string]any{"sourceAddress": "lan"}}, 422, `"lan" is not an IP address`},
		{map[string]any{"settings": map[string]any{"mtu": 1}}, 422, `A check has no setting named "mtu"`},
		{map[string]any{"stepSeconds": 2}, 422, "check.step_seconds must be between 5 and 3600"},
	}
	for _, c := range cases {
		resp, out := h.call("PATCH", url, c.body)
		if resp.StatusCode != c.code || !strings.Contains(errMessage(out), c.want) {
			t.Errorf("%v: %d %q, want %d containing %q", c.body, resp.StatusCode, errMessage(out), c.code, c.want)
		}
	}
	if resp, out := h.call("PATCH", "/api/v1/checks/9999", map[string]any{"enabled": false}); resp.StatusCode != 404 || !strings.Contains(errMessage(out), "no check with the number 9999") {
		t.Errorf("unknown check: %d %v", resp.StatusCode, out)
	}
}

func TestPatchCheckSwitchesAndSetsTheStep(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, check := h.host("Router")
	url := "/api/v1/checks/" + itoa(check)
	_, out := h.call("PATCH", url, map[string]any{"enabled": false, "stepSeconds": 90})
	c := out["check"].(map[string]any)
	if c["enabled"] != false || num(c["stepSeconds"]) != 90 {
		t.Errorf("check = %v", c)
	}
	// the step equal to the setting means: follow the setting
	_, out = h.call("PATCH", url, map[string]any{"stepSeconds": 30})
	if num(out["check"].(map[string]any)["stepSeconds"]) != 0 {
		t.Errorf("step = %v, want 0 for the default", out["check"])
	}
}

func TestSeriesDescribesTheProbeOfTheCheck(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id, check := h.host("Router")
	h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"settings": map[string]any{"count": 8, "ipVersion": "6", "sourceAddress": "2001:db8::2"}})
	_, out := h.call("GET", "/api/v1/targets/"+itoa(id)+"/series?from=-1h", nil)
	p := out["probe"].(map[string]any)
	if num(p["count"]) != 8 || num(p["packetSize"]) != 56 || p["ipVersion"] != "6" || p["sourceAddress"] != "2001:db8::2" {
		t.Errorf("probe = %v, want own count, source and version with the setting's packet size", p)
	}
}

func TestPatchCheckNeedsSignIn(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, check := h.host("Router")
	h.client.Jar = nil
	if resp, _ := h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"enabled": false}); resp.StatusCode != 401 {
		t.Errorf("without sign-in: %d, want 401", resp.StatusCode)
	}
	if resp, _ := h.call("GET", "/api/v1/checks/"+itoa(check), nil); resp.StatusCode != 405 {
		t.Errorf("wrong method: %d, want 405", resp.StatusCode)
	}
}
