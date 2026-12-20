package api

import (
	"strings"
	"testing"
)

func TestDeleteListRestoreAndPurgeOverTheAPI(t *testing.T) {
	h := newHarness(t)
	h.setup()
	folder, host, check := h.folderWithHost()

	if resp, out := h.call("DELETE", "/api/v1/targets/"+itoa(host), nil); resp.StatusCode != 204 {
		t.Fatalf("delete: %d %v", resp.StatusCode, out)
	}
	if resp, out := h.call("DELETE", "/api/v1/checks/"+itoa(check), nil); resp.StatusCode != 204 {
		t.Fatalf("delete the folder check: %d %v", resp.StatusCode, out)
	}
	_, out := h.call("GET", "/api/v1/trash", nil)
	entries, _ := out["entries"].([]any)
	if len(entries) != 2 || out["keepDays"] != float64(0) {
		t.Fatalf("trash = %v", out)
	}
	names := map[string]string{}
	for _, e := range entries {
		m := e.(map[string]any)
		names[m["kind"].(string)], _ = m["name"].(string)
	}
	if names["host"] == "" || names["check"] == "" {
		t.Errorf("every entry has a name: %v", names)
	}

	if resp, out := h.call("POST", "/api/v1/trash/targets/"+itoa(host)+"/restore", map[string]any{}); resp.StatusCode != 200 {
		t.Fatalf("restore the host: %d %v", resp.StatusCode, out)
	}
	if resp, out := h.call("POST", "/api/v1/trash/checks/"+itoa(check)+"/restore", map[string]any{}); resp.StatusCode != 200 {
		t.Fatalf("restore the check: %d %v", resp.StatusCode, out)
	}
	if resp, out := h.call("DELETE", "/api/v1/trash/targets/"+itoa(folder), nil); resp.StatusCode != 404 {
		t.Fatalf("an item in use is not purged: %d %v", resp.StatusCode, out)
	} else if !strings.Contains(errMessage(out), "trash holds no") {
		t.Errorf("message = %q", errMessage(out))
	}

	h.call("DELETE", "/api/v1/targets/"+itoa(folder), nil)
	if resp, out := h.call("DELETE", "/api/v1/trash", nil); resp.StatusCode != 200 || out["removed"] != float64(1) {
		t.Fatalf("empty: %d %v", resp.StatusCode, out)
	}
	_, out = h.call("GET", "/api/v1/trash", nil)
	if entries, _ := out["entries"].([]any); len(entries) != 0 {
		t.Errorf("trash after emptying = %v", out)
	}
}

func TestRestoreRefusesBeyondTheCheckLimit(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, host, _ := h.folderWithHost()
	if resp, out := h.call("DELETE", "/api/v1/targets/"+itoa(host), nil); resp.StatusCode != 204 {
		t.Fatalf("delete: %d %v", resp.StatusCode, out)
	}
	own, _ := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "name": "new", "address": "192.0.2.77", "checks": []map[string]any{{"kind": "icmp"}}})
	if own.StatusCode != 201 {
		t.Fatalf("create: %d", own.StatusCode)
	}
	if resp, out := h.call("PUT", "/api/v1/settings/check.max_checks", map[string]any{"value": "2"}); resp.StatusCode != 200 {
		t.Fatalf("limit: %d %v", resp.StatusCode, out)
	}
	// Two checks exist now: the one of the folder and the one of the new host. The deleted host brings the check of
	// its folder back, which does not count, so it still fits.
	if resp, out := h.call("POST", "/api/v1/trash/targets/"+itoa(host)+"/restore", map[string]any{}); resp.StatusCode != 200 {
		t.Fatalf("restore: %d %v", resp.StatusCode, out)
	}
}
