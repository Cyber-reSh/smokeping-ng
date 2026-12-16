package api

import (
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/store"
)

// statusOf reads the status of the first check of the target from the list of targets.
func statusOf(t *testing.T, h *harness, targetID int64) (map[string]any, map[string]any) {
	t.Helper()
	_, list := h.call("GET", "/api/v1/targets", nil)
	for _, c := range list["checks"].([]any) {
		m := c.(map[string]any)
		if num(m["targetId"]) != targetID {
			continue
		}
		st, _ := m["status"].(map[string]any)
		var path map[string]any
		if paths, _ := m["paths"].([]any); len(paths) > 0 {
			path, _ = paths[0].(map[string]any)["status"].(map[string]any)
		}
		return st, path
	}
	t.Fatalf("no check for target %d", targetID)
	return nil, nil
}

func TestTheListOfTargetsSaysWhetherAHostAnswers(t *testing.T) {
	h := newHarness(t)
	h.setup()
	now := time.Now().UTC()
	silent := seedRounds(t, h, "192.0.2.10",
		store.Round{At: now.Add(-40 * time.Second), Sent: 20},
		store.Round{At: now.Add(-10 * time.Second), Sent: 20})
	fine := seedRounds(t, h, "192.0.2.11",
		store.Round{At: now.Add(-10 * time.Second), Sent: 20, RTTs: []float64{10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29}})
	empty := seedRounds(t, h, "192.0.2.12")

	st, path := statusOf(t, h, silent)
	if st["state"] != "down" || st["loss"] != 100.0 {
		t.Errorf("silent host = %v, want down at 100 %% loss", st)
	}
	if path == nil || path["state"] != "down" {
		t.Errorf("path Server of the silent host = %v, want down", path)
	}
	if st, _ := statusOf(t, h, fine); st["state"] != "ok" || st["medianMs"] == nil {
		t.Errorf("answering host = %v, want ok with a median", st)
	}
	if st, _ := statusOf(t, h, empty); st["state"] != "nodata" {
		t.Errorf("host without rounds = %v, want nodata", st)
	}
}

func TestTheLimitsOfTheStateAreSettings(t *testing.T) {
	h := newHarness(t)
	h.setup()
	now := time.Now().UTC()
	id := seedRounds(t, h, "192.0.2.10", store.Round{At: now.Add(-10 * time.Second), Sent: 10, RTTs: []float64{5, 6, 7, 8, 9}})
	if st, _ := statusOf(t, h, id); st["state"] != "degraded" {
		t.Fatalf("50 %% loss with the defaults = %v, want degraded", st)
	}
	if resp, out := h.call("PUT", "/api/v1/settings/status.down_loss_percent", map[string]string{"value": "50"}); resp.StatusCode != 200 {
		t.Fatalf("setting: %d %v", resp.StatusCode, out)
	}
	if st, _ := statusOf(t, h, id); st["state"] != "down" {
		t.Errorf("50 %% loss with a down limit of 50 = %v, want down", st)
	}
}

func TestTheSetupPageLearnsThePasswordRuleBeforehand(t *testing.T) {
	h := newHarness(t)
	_, out := h.call("GET", "/api/v1/status", nil)
	if num(out["passwordMinLength"]) < 1 {
		t.Fatalf("status = %v, want the minimum length of a password", out)
	}
	if resp, _ := h.call("PUT", "/api/v1/settings/auth.password_min_length", map[string]string{"value": "14"}); resp.StatusCode != 401 {
		t.Fatalf("changing a setting before the setup = %d, want 401", resp.StatusCode)
	}
	h.setup()
	h.call("PUT", "/api/v1/settings/auth.password_min_length", map[string]string{"value": "14"})
	if _, out := h.call("GET", "/api/v1/status", nil); num(out["passwordMinLength"]) != 14 {
		t.Errorf("status = %v, want 14 after the change", out)
	}
}
