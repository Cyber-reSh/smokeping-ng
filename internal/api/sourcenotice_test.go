package api

import (
	"strings"
	"testing"
)

// foreign is an address of the documentation range, so no machine has it; own is on every machine.
const (
	foreign = "192.0.2.10"
	own     = "127.0.0.1"
)

// warned returns the message of the warning of an answered object, empty without one.
func warned(t *testing.T, obj any) string {
	t.Helper()
	m, ok := obj.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %v", obj)
	}
	w, ok := m["warning"].(map[string]any)
	if !ok {
		return ""
	}
	if w["hint"] == "" || w["hint"] == nil {
		t.Errorf("a warning says what to do: %v", w)
	}
	msg, _ := w["message"].(string)
	return msg
}

func saysForeign(msg string) bool {
	return strings.Contains(msg, foreign) && strings.Contains(msg, "does not belong to this machine")
}

func TestSavingAForeignSourceAddressOfAPathSaysSo(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, out := h.call("POST", "/api/v1/paths", map[string]any{"name": "Uplink B", "sourceAddress": foreign})
	if resp.StatusCode != 201 || !saysForeign(warned(t, out["path"])) {
		t.Fatalf("create: %d %v", resp.StatusCode, out)
	}
	id := itoa(num(out["path"].(map[string]any)["id"]))
	_, out = h.call("GET", "/api/v1/paths", nil)
	list := out["paths"].([]any)
	if got := warned(t, list[0]); got != "" {
		t.Errorf("the path Server has no source address, got %q", got)
	}
	if !saysForeign(warned(t, list[1])) {
		t.Errorf("the list keeps saying it: %v", list[1])
	}
	resp, out = h.call("PATCH", "/api/v1/paths/"+id, map[string]any{"sourceAddress": own})
	if resp.StatusCode != 200 || warned(t, out["path"]) != "" {
		t.Errorf("an address of this machine: %d %v", resp.StatusCode, out)
	}
	_, out = h.call("PATCH", "/api/v1/paths/1", map[string]any{"sourceAddress": foreign})
	if !saysForeign(warned(t, out["path"])) {
		t.Errorf("patching the path Server: %v", out)
	}
}

func TestSavingAForeignSourceAddressSettingSaysSo(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, out := h.call("PUT", "/api/v1/settings/probe.icmp.source_address", map[string]any{"value": foreign})
	if resp.StatusCode != 200 || !saysForeign(warned(t, out)) || out["value"] != foreign {
		t.Fatalf("put: %d %v", resp.StatusCode, out)
	}
	_, out = h.call("GET", "/api/v1/settings", nil)
	found := false
	for _, x := range out["settings"].([]any) {
		item := x.(map[string]any)
		switch item["key"] {
		case "probe.icmp.source_address":
			found = saysForeign(warned(t, item))
		default:
			if got := warned(t, item); got != "" {
				t.Errorf("%v warns: %q", item["key"], got)
			}
		}
	}
	if !found {
		t.Error("the list of settings keeps saying it")
	}
	_, out = h.call("PUT", "/api/v1/settings/probe.icmp.source_address", map[string]any{"value": own})
	if warned(t, out) != "" {
		t.Errorf("an address of this machine: %v", out)
	}
	_, out = h.call("DELETE", "/api/v1/settings/probe.icmp.source_address", nil)
	if warned(t, out) != "" || out["value"] != "" {
		t.Errorf("reset: %v", out)
	}
}

func TestSavingAForeignSourceAddressOfACheckSaysSo(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, check := h.pingAt("Router", "192.0.2.1")
	resp, out := h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"settings": map[string]any{"sourceAddress": foreign}})
	if resp.StatusCode != 200 || !saysForeign(warned(t, out["check"])) {
		t.Fatalf("patch: %d %v", resp.StatusCode, out)
	}
	_, out = h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"settings": map[string]any{"sourceAddress": own}})
	if warned(t, out["check"]) != "" {
		t.Errorf("an address of this machine: %v", out)
	}
}
