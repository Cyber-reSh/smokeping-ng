package api

import (
	"context"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/store"
)

func TestStagesOfACheckShowWhereTheTimeWent(t *testing.T) {
	h := newHarness(t)
	h.setup()
	host, _, tcp := twoChecks(t, h)
	_ = host
	at := time.Now().UTC().Add(-2 * time.Minute)
	if err := h.st.AppendRounds(context.Background(), []store.Round{
		{CheckID: tcp, At: at, Sent: 1, RTTs: []float64{40}, Stages: map[string]float64{"lookup": 30, "connect": 10}},
		{CheckID: tcp, At: at.Add(time.Minute), Sent: 1, RTTs: []float64{60}, Stages: map[string]float64{"lookup": 50, "connect": 10}},
	}); err != nil {
		t.Fatal(err)
	}
	resp, out := h.call("GET", "/api/v1/checks/"+itoa(tcp)+"/stages?from=-1h", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("stages: %d %v", resp.StatusCode, out)
	}
	stages := out["stages"].([]any)
	if len(stages) != 2 || stages[0] != "lookup" || stages[1] != "connect" {
		t.Errorf("stages = %v, want lookup and connect in the order they happen", stages)
	}
	median := out["median"].(map[string]any)
	if median["lookup"] != float64(40) || median["connect"] != float64(10) {
		t.Errorf("median = %v, want lookup 40 and connect 10", median)
	}
	if num(out["rounds"]) != 2 || len(out["points"].([]any)) != 2 {
		t.Errorf("answer = %v, want two rounds and two points", out)
	}
	if num(out["keepDays"]) != 30 {
		t.Errorf("keepDays = %v, want the default of retention.stage_days", out["keepDays"])
	}
}

func TestStagesOfAPingAreEmpty(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, ping, _ := twoChecks(t, h)
	resp, out := h.call("GET", "/api/v1/checks/"+itoa(ping)+"/stages?from=-1h", nil)
	if resp.StatusCode != 200 || len(out["stages"].([]any)) != 0 || len(out["points"].([]any)) != 0 {
		t.Errorf("stages of a ping: %d %v, want an empty answer", resp.StatusCode, out)
	}
}

func TestStagesNameTheProblemOfABadRequest(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, _, tcp := twoChecks(t, h)
	if resp, out := h.call("GET", "/api/v1/checks/99999/stages", nil); resp.StatusCode != 404 {
		t.Errorf("unknown check: %d %v, want 404", resp.StatusCode, out)
	}
	resp, out := h.call("GET", "/api/v1/checks/"+itoa(tcp)+"/stages?max_points=zero", nil)
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 422 || e["code"] != "invalid_max_points" {
		t.Errorf("bad max_points: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("GET", "/api/v1/checks/"+itoa(tcp)+"/stages?from=-1m&to=-1h", nil)
	e, _ = out["error"].(map[string]any)
	if resp.StatusCode != 422 || e["code"] != "invalid_range" {
		t.Errorf("reversed range: %d %v", resp.StatusCode, out)
	}
}

func TestTheTestAnswerCarriesTheStages(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Web", "192.0.2.30")
	h.sched.testResult = scheduler.TestResult{Sent: 1, RTTs: []float64{44}, Stages: map[string]float64{"lookup": 20, "connect": 24}}
	resp, out := h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "kind": "tcp", "settings": map[string]any{"port": 22}})
	if resp.StatusCode != 200 {
		t.Fatalf("test: %d %v", resp.StatusCode, out)
	}
	st, _ := out["result"].(map[string]any)["stages"].(map[string]any)
	if st["lookup"] != float64(20) || st["connect"] != float64(24) {
		t.Errorf("stages = %v, want the stages of the round", st)
	}
	h.sched.testResult = scheduler.TestResult{Sent: 1, RTTs: []float64{1}}
	_, out = h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "kind": "icmp"})
	if _, has := out["result"].(map[string]any)["stages"]; has {
		t.Error("a ping has no stages and the answer must not carry the key")
	}
}
