package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/brightcolor/spng/internal/scheduler"
)

// The address stays at 200 while the server has a problem, so that a proxy keeps handing out the interface that
// explains it. The text is open to everybody and names no detail.
func TestHealthzTellsAMonitorAboutProblems(t *testing.T) {
	h := newHarness(t)
	h.sched.health = scheduler.Health{Problems: []string{"Finished rounds cannot be saved: /secret/path is full."}}
	resp, out := h.call("GET", "/healthz", nil)
	if resp.StatusCode != 200 || out["status"] != "degraded" {
		t.Errorf("healthz = %d %v, want 200 and degraded", resp.StatusCode, out)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "secret") {
		t.Errorf("the open answer gives away details: %s", raw)
	}
}
