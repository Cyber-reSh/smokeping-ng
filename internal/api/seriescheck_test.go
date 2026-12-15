package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/store"
)

// twoChecks gives a host a ping check and a TCP check (port 22) with one round each; the TCP round is slower.
func twoChecks(t *testing.T, h *harness) (host, ping, tcp int64) {
	t.Helper()
	host, ping = h.host("Router")
	c, err := h.st.CreateCheck(context.Background(), store.Check{TargetID: host, Kind: "tcp", Enabled: true, Settings: map[string]any{"port": 22}})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Minute)
	if err := h.st.AppendRounds(context.Background(), []store.Round{
		{CheckID: ping, At: at, Sent: 5, RTTs: []float64{1, 1, 1}},
		{CheckID: c.ID, At: at, Sent: 5, RTTs: []float64{50, 50, 50}},
	}); err != nil {
		t.Fatal(err)
	}
	return host, ping, c.ID
}

func TestSeriesOfASpecificCheck(t *testing.T) {
	h := newHarness(t)
	h.setup()
	host, _, tcp := twoChecks(t, h)
	resp, out := h.call("GET", "/api/v1/targets/"+itoa(host)+"/series?from=-1h&check="+itoa(tcp), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("series: %d %v", resp.StatusCode, out)
	}
	if num(out["checkId"]) != tcp {
		t.Errorf("checkId = %v, want %d", out["checkId"], tcp)
	}
	pts := out["points"].([]any)
	if len(pts) != 1 || pts[0].(map[string]any)["median"] != float64(50) {
		t.Errorf("points = %v, want the one round of the TCP check", pts)
	}
	p := out["probe"].(map[string]any)
	if p["kind"] != "tcp" || p["label"] != "TCP 22" || num(p["count"]) != 5 {
		t.Errorf("probe = %v, want kind tcp, label TCP 22 and the count of the setting", p)
	}
	if _, has := p["packetSize"]; has {
		t.Errorf("a TCP check has no packet size: %v", p)
	}
}

func TestSeriesWithoutCheckStaysTheFirstActiveCheck(t *testing.T) {
	h := newHarness(t)
	h.setup()
	host, ping, _ := twoChecks(t, h)
	_, out := h.call("GET", "/api/v1/targets/"+itoa(host)+"/series?from=-1h", nil)
	if num(out["checkId"]) != ping || out["probe"].(map[string]any)["kind"] != "icmp" {
		t.Errorf("series = %v, want the ping check as before", out)
	}
}

func TestSeriesRejectsACheckOfAnotherHost(t *testing.T) {
	h := newHarness(t)
	h.setup()
	host, _, _ := twoChecks(t, h)
	_, other := h.host("Other")
	resp, out := h.call("GET", "/api/v1/targets/"+itoa(host)+"/series?check="+itoa(other), nil)
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 404 || e["code"] != "check_not_found" {
		t.Errorf("%d %v, want 404 check_not_found", resp.StatusCode, out)
	}
}

func TestSeriesRejectsANonNumber(t *testing.T) {
	h := newHarness(t)
	h.setup()
	host, _, _ := twoChecks(t, h)
	resp, out := h.call("GET", "/api/v1/targets/"+itoa(host)+"/series?check=abc", nil)
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 400 || e["code"] != "invalid_check" || !strings.Contains(errMessage(out), "Pass the number of a check of this host.") {
		t.Errorf("%d %v, want 400 invalid_check with its hint", resp.StatusCode, out)
	}
}

func TestPingProbeViewIsUnchanged(t *testing.T) {
	h := newHarness(t)
	h.setup()
	host, ping, _ := twoChecks(t, h)
	h.call("PATCH", "/api/v1/checks/"+itoa(ping), map[string]any{"settings": map[string]any{"count": 8, "ipVersion": "6", "sourceAddress": "2001:db8::2"}})
	_, out := h.call("GET", "/api/v1/targets/"+itoa(host)+"/series?from=-1h&check="+itoa(ping), nil)
	p := out["probe"].(map[string]any)
	for _, key := range []string{"kind", "count", "stepSeconds", "packetSize", "ipVersion", "sourceAddress"} {
		if _, has := p[key]; !has {
			t.Errorf("the ping view lost the key %s: %v", key, p)
		}
	}
	if p["kind"] != "icmp" || num(p["count"]) != 8 || num(p["packetSize"]) != 56 || p["ipVersion"] != "6" || p["sourceAddress"] != "2001:db8::2" {
		t.Errorf("probe = %v", p)
	}
}
