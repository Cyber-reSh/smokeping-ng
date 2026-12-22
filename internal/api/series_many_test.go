package api

import (
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/store"
)

// checkOf is the first check of a host.
func checkOf(t *testing.T, h *harness, target int64) int64 {
	t.Helper()
	_, list := h.call("GET", "/api/v1/targets", nil)
	for _, c := range list["checks"].([]any) {
		if m := c.(map[string]any); num(m["targetId"]) == target {
			return num(m["id"])
		}
	}
	t.Fatalf("the host %d has no check", target)
	return 0
}

func TestSeriesOfSeveralChecksComeInOneAnswer(t *testing.T) {
	h := newHarness(t)
	h.setup()
	now := time.Now().UTC()
	a := seedRounds(t, h, "a.example.de",
		store.Round{At: now.Add(-2 * time.Minute), Sent: 3, RTTs: []float64{10, 11, 12}},
		store.Round{At: now.Add(-1 * time.Minute), Sent: 3, RTTs: []float64{10, 11, 12}})
	b := seedRounds(t, h, "b.example.de",
		store.Round{At: now.Add(-1 * time.Minute), Sent: 3})
	ca, cb := checkOf(t, h, a), checkOf(t, h, b)

	resp, out := h.call("GET", "/api/v1/series?checks="+itoa(cb)+","+itoa(ca)+"&from=-1h&max_points=50", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("series = %d %v", resp.StatusCode, out)
	}
	list, _ := out["series"].([]any)
	if len(list) != 2 {
		t.Fatalf("series = %v, want one entry per check", out["series"])
	}
	// In the order asked for.
	first, second := list[0].(map[string]any), list[1].(map[string]any)
	if num(first["checkId"]) != cb || num(first["targetId"]) != b || len(first["points"].([]any)) != 1 {
		t.Errorf("first = %v, want the one round of check %d of host %d", first, cb, b)
	}
	if num(second["checkId"]) != ca || num(second["targetId"]) != a || len(second["points"].([]any)) != 2 {
		t.Errorf("second = %v, want the two rounds of check %d of host %d", second, ca, a)
	}
	if _, ok := second["bucketSeconds"]; !ok {
		t.Errorf("second = %v, want bucketSeconds as in the answer for one check", second)
	}
	if out["from"] == nil || out["to"] == nil {
		t.Errorf("the answer has to name its range, got from=%v to=%v", out["from"], out["to"])
	}
}

func TestSeriesOfSeveralChecksLeaveOutAnUnknownCheck(t *testing.T) {
	h := newHarness(t)
	h.setup()
	a := seedRounds(t, h, "a.example.de", store.Round{At: time.Now().UTC().Add(-time.Minute), Sent: 3, RTTs: []float64{10}})
	ca := checkOf(t, h, a)
	// A check that was deleted between the list and this request must not cost the other graphs.
	resp, out := h.call("GET", "/api/v1/series?checks=9999,"+itoa(ca), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("series = %d %v", resp.StatusCode, out)
	}
	list, _ := out["series"].([]any)
	if len(list) != 1 || num(list[0].(map[string]any)["checkId"]) != ca {
		t.Errorf("series = %v, want only check %d", out["series"], ca)
	}
}

func TestSeriesOfSeveralChecksValidateTheirInput(t *testing.T) {
	h := newHarness(t)
	h.setup()
	for query, want := range map[string]string{
		"":                       "checks",
		"?checks=":               "checks",
		"?checks=1,abc":          "abc",
		"?checks=1,-2":           "-2",
		"?checks=1&from=garbage": "from",
		"?checks=1&max_points=0": "max_points",
		"?checks=1&from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z": "before",
	} {
		resp, out := h.call("GET", "/api/v1/series"+query, nil)
		if resp.StatusCode != 422 || !strings.Contains(errMessage(out), want) {
			t.Errorf("%q = %d %q, want 422 mentioning %q", query, resp.StatusCode, errMessage(out), want)
		}
	}
}

func TestTheNumberOfChecksInOneSeriesRequestIsASetting(t *testing.T) {
	h := newHarness(t)
	h.setup()
	if resp, out := h.call("GET", "/api/v1/series?checks=1,2,3", nil); resp.StatusCode != 200 {
		t.Fatalf("three checks with the default limit = %d %v", resp.StatusCode, out)
	}
	if resp, out := h.call("PUT", "/api/v1/settings/api.max_series_checks", map[string]string{"value": "2"}); resp.StatusCode != 200 {
		t.Fatalf("setting the limit: %d %v", resp.StatusCode, out)
	}
	resp, out := h.call("GET", "/api/v1/series?checks=1,2,3", nil)
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "api.max_series_checks") || !strings.Contains(errMessage(out), "3") {
		t.Errorf("three checks with a limit of 2 = %d %q, want 422 naming the setting and the number", resp.StatusCode, errMessage(out))
	}
	// The same check twice counts once.
	if resp, out := h.call("GET", "/api/v1/series?checks=1,1,2", nil); resp.StatusCode != 200 {
		t.Errorf("a repeated check = %d %v, want it counted once", resp.StatusCode, out)
	}
}

func TestSeriesOfSeveralChecksNeedASignIn(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("DELETE", "/api/v1/session", nil)
	if resp, _ := h.call("GET", "/api/v1/series?checks=1", nil); resp.StatusCode != 401 {
		t.Errorf("without a sign-in = %d, want 401", resp.StatusCode)
	}
}
