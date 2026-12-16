package api

import (
	"context"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// httpCheckWithKey adds an HTTP check with the header X-Key: secret to a host and returns its number.
func (h *harness) httpCheckWithKey(host int64) int64 {
	h.t.Helper()
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(host)+"/checks", map[string]any{
		"kind": "http", "settings": map[string]any{"path": "/health", "headers": []string{"X-Key: secret"}},
	})
	if resp.StatusCode != 201 {
		h.t.Fatalf("add: %d %v", resp.StatusCode, out)
	}
	return num(out["check"].(map[string]any)["id"])
}

func (h *harness) openedHeaders(checkID int64) []string {
	h.t.Helper()
	c, err := h.st.GetCheck(context.Background(), checkID)
	if err != nil {
		h.t.Fatal(err)
	}
	sealed, _ := c.Settings[config.CheckHeadersSealed].(string)
	lines, err := openHeaders(h.sealer, sealed)
	if err != nil {
		h.t.Fatal(err)
	}
	return lines
}

func TestCloneHostOverTheAPI(t *testing.T) {
	h := newHarness(t)
	h.setup()
	folder, err := h.st.CreateTarget(context.Background(), store.Target{Kind: store.KindFolder, Name: "Shops"})
	if err != nil {
		t.Fatal(err)
	}
	src, err := h.st.CreateTarget(context.Background(), store.Target{ParentID: folder.ID, Kind: store.KindHost, Name: "a", Address: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	h.httpCheckWithKey(src.ID)
	before := h.sched.reloads.Load()

	resp, out := h.call("POST", "/api/v1/targets/"+itoa(src.ID)+"/clone", map[string]any{"address": "192.0.2.2"})
	if resp.StatusCode != 201 {
		t.Fatalf("clone: %d %v", resp.StatusCode, out)
	}
	target := out["target"].(map[string]any)
	if target["name"] != "192.0.2.2" || target["address"] != "192.0.2.2" || num(target["parentId"]) != folder.ID {
		t.Errorf("target = %v, want the address as name in the folder of the source", target)
	}
	checks := out["checks"].([]any)
	if len(checks) != 1 {
		t.Fatalf("checks = %v", checks)
	}
	c := checks[0].(map[string]any)
	headers, _ := c["settings"].(map[string]any)["headers"].([]any)
	if len(headers) != 1 || headers[0] != "X-Key: "+MaskedValue {
		t.Errorf("headers = %v, want them masked", headers)
	}
	if got := h.openedHeaders(num(c["id"])); len(got) != 1 || got[0] != "X-Key: secret" {
		t.Errorf("stored headers of the copy = %v", got)
	}
	if h.sched.reloads.Load() <= before {
		t.Error("the scheduler must read the checks again")
	}
	if _, ok := out["rules"].([]any); !ok {
		t.Errorf("rules = %v, want a list", out["rules"])
	}
}

func TestCloneHostReportsADuplicateName(t *testing.T) {
	h := newHarness(t)
	h.setup()
	src := h.hostAt("a", "192.0.2.1")
	h.hostAt("b", "192.0.2.3")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(src)+"/clone", map[string]any{"name": "b", "address": "192.0.2.2"})
	if resp.StatusCode != 409 || !strings.Contains(errMessage(out), "b") {
		t.Errorf("clone = %d %v, want 409 naming the duplicate", resp.StatusCode, out)
	}
}

func TestCloneHostNormalizesTheAddress(t *testing.T) {
	h := newHarness(t)
	h.setup()
	src := h.hostAt("a", "192.0.2.1")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(src)+"/clone", map[string]any{"name": "b", "address": "https://b.example.org/path"})
	if resp.StatusCode != 201 {
		t.Fatalf("clone: %d %v", resp.StatusCode, out)
	}
	if got := out["target"].(map[string]any)["address"]; got != "b.example.org" {
		t.Errorf("address = %v, want b.example.org", got)
	}
}

func TestAddCheckCopiesMaskedHeadersFromTheSource(t *testing.T) {
	h := newHarness(t)
	h.setup()
	a := h.hostAt("a", "192.0.2.1")
	b := h.hostAt("b", "192.0.2.2")
	src := h.httpCheckWithKey(a)
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(b)+"/checks", map[string]any{
		"kind": "http", "copyFrom": src, "settings": map[string]any{"path": "/x", "headers": []string{"X-Key: " + MaskedValue}},
	})
	if resp.StatusCode != 201 {
		t.Fatalf("copy: %d %v", resp.StatusCode, out)
	}
	if got := h.openedHeaders(num(out["check"].(map[string]any)["id"])); len(got) != 1 || got[0] != "X-Key: secret" {
		t.Errorf("stored headers of the copy = %v", got)
	}
}

func TestAddCheckExplainsAMissingSource(t *testing.T) {
	h := newHarness(t)
	h.setup()
	b := h.hostAt("b", "192.0.2.2")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(b)+"/checks", map[string]any{"kind": "http", "copyFrom": 999, "settings": map[string]any{}})
	if resp.StatusCode != 404 || !strings.Contains(errMessage(out), "The check to copy from no longer exists.") {
		t.Errorf("copy = %d %v", resp.StatusCode, out)
	}
}

func TestAddCheckKeepsTheKindOfTheSource(t *testing.T) {
	h := newHarness(t)
	h.setup()
	a := h.hostAt("a", "192.0.2.1")
	c, err := h.st.CreateCheck(context.Background(), store.Check{TargetID: a, Kind: "icmp", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(a)+"/checks", map[string]any{"kind": "http", "copyFrom": c.ID, "settings": map[string]any{}})
	if resp.StatusCode != 400 || !strings.Contains(errMessage(out), "A copy keeps the kind of its check.") {
		t.Errorf("copy = %d %v", resp.StatusCode, out)
	}
}

func TestAddCheckWithoutCopyFromRefusesMaskedHeaders(t *testing.T) {
	h := newHarness(t)
	h.setup()
	a := h.hostAt("a", "192.0.2.1")
	h.httpCheckWithKey(a)
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(a)+"/checks", map[string]any{
		"kind": "http", "settings": map[string]any{"headers": []string{"X-Key: " + MaskedValue}},
	})
	if resp.StatusCode != 400 || !strings.Contains(errMessage(out), "no saved value") {
		t.Errorf("add = %d %v, want header_value_missing", resp.StatusCode, out)
	}
}
