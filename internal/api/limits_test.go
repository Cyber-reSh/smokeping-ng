package api

import (
	"fmt"
	"strings"
	"testing"
)

func codeAndMessage(out map[string]any) (string, string) {
	e, _ := out["error"].(map[string]any)
	code, _ := e["code"].(string)
	msg, _ := e["message"].(string)
	hint, _ := e["hint"].(string)
	return code, msg + " " + hint
}

func TestChecksPerAddressStopAtTheSetting(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.putSetting("check.max_checks_per_address", "2")
	a := h.hostAt("A", "192.0.2.40")
	b := h.hostAt("B", "192.0.2.40") // the same address under another name counts together
	for i, host := range []int64{a, b} {
		resp, out := h.call("POST", "/api/v1/targets/"+itoa(host)+"/checks", map[string]any{"kind": "tcp", "settings": map[string]any{"port": 22 + i}})
		if resp.StatusCode != 201 {
			t.Fatalf("check %d: %d %v", i, resp.StatusCode, out)
		}
	}
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(a)+"/checks", map[string]any{"kind": "tcp", "settings": map[string]any{"port": 80}})
	code, text := codeAndMessage(out)
	if resp.StatusCode != 409 || code != "too_many_checks" || !strings.Contains(text, "192.0.2.40") || !strings.Contains(text, "check.max_checks_per_address") {
		t.Errorf("third check: %d %v, want 409 too_many_checks naming the address and the setting", resp.StatusCode, out)
	}
	other := h.hostAt("C", "192.0.2.41")
	if resp, out := h.call("POST", "/api/v1/targets/"+itoa(other)+"/checks", map[string]any{"kind": "tcp", "settings": map[string]any{"port": 80}}); resp.StatusCode != 201 {
		t.Errorf("another address has room: %d %v", resp.StatusCode, out)
	}
}

func TestAllChecksStopAtTheSetting(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.putSetting("check.max_checks", "3")
	resp, out := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "192.0.2.50", "checks": []map[string]any{{"kind": "icmp"}, {"kind": "tcp", "settings": map[string]any{"port": 22}}}})
	if resp.StatusCode != 201 {
		t.Fatalf("a host with two checks fits into 3: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "192.0.2.51", "checks": []map[string]any{{"kind": "icmp"}, {"kind": "tcp", "settings": map[string]any{"port": 22}}}})
	code, text := codeAndMessage(out)
	if resp.StatusCode != 409 || code != "too_many_checks" || !strings.Contains(text, "check.max_checks") {
		t.Fatalf("two more checks: %d %v, want 409 too_many_checks", resp.StatusCode, out)
	}
	if strings.Contains(h.answerText("GET", "/api/v1/targets", nil), "192.0.2.51") {
		t.Error("a refused host must not be created")
	}
	_, made := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "192.0.2.52", "checks": []map[string]any{{"kind": "icmp"}}})
	src := num(made["target"].(map[string]any)["id"])
	resp, out = h.call("POST", "/api/v1/targets/"+itoa(src)+"/clone", map[string]any{"address": "192.0.2.53"})
	if code, _ := codeAndMessage(out); resp.StatusCode != 409 || code != "too_many_checks" {
		t.Errorf("a clone beyond the limit: %d %v, want 409 too_many_checks", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/imports", map[string]any{"entries": []map[string]any{{"name": "gw", "address": "192.0.2.54"}}})
	if !strings.Contains(fmt.Sprint(out), "check.max_checks") || strings.Contains(h.answerText("GET", "/api/v1/targets", nil), "192.0.2.54") {
		t.Errorf("an import beyond the limit names the setting: %d %v", resp.StatusCode, out)
	}
	h.putSetting("check.max_checks", "0")
	if resp, out := h.call("POST", "/api/v1/targets/"+itoa(src)+"/clone", map[string]any{"address": "192.0.2.53"}); resp.StatusCode != 201 {
		t.Errorf("0 switches the limit off: %d %v", resp.StatusCode, out)
	}
}
