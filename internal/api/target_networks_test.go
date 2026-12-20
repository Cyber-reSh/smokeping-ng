package api

import (
	"strings"
	"testing"
)

// The network lists hold for every way to make a host, the way they hold for the import.
func TestHostsOutsideTheNetworkListsAreNotCreated(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, made := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "10.1.1.1"})
	source := int64(made["target"].(map[string]any)["id"].(float64))
	h.call("PUT", "/api/v1/settings/target.allowed_networks", map[string]any{"value": "10.0.0.0/8"})
	h.call("PUT", "/api/v1/settings/target.denied_networks", map[string]any{"value": "10.9.0.0/16"})

	for address, setting := range map[string]string{"192.0.2.1": "target.allowed_networks", "10.9.0.1": "target.denied_networks"} {
		for name, path := range map[string]string{"create": "/api/v1/targets", "clone": "/api/v1/targets/" + itoa(source) + "/clone"} {
			resp, out := h.call("POST", path, map[string]any{"kind": "host", "name": name + " " + address, "address": address})
			e, _ := out["error"].(map[string]any)
			want := map[string]int{"target.allowed_networks": 403, "target.denied_networks": 422}[setting]
			if resp.StatusCode != want || e == nil || !strings.Contains(e["message"].(string)+e["hint"].(string), setting) {
				t.Errorf("%s %s: %d %v, want %d naming %s", name, address, resp.StatusCode, out, want, setting)
			}
		}
	}
	targets, err := h.st.ListTargets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 {
		t.Errorf("%d targets stored, want only the allowed one", len(targets))
	}
	for name, path := range map[string]string{"create": "/api/v1/targets", "clone": "/api/v1/targets/" + itoa(source) + "/clone"} {
		if resp, out := h.call("POST", path, map[string]any{"kind": "host", "name": name + " allowed", "address": "10.2.2.2"}); resp.StatusCode != 201 {
			t.Errorf("%s of an allowed address: %d %v", name, resp.StatusCode, out)
		}
	}
}
