package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/agenthub"
	"github.com/brightcolor/spng/internal/probe"
)

type plainOptions struct{}

func (plainOptions) JobOptions(kind, address string, settings map[string]any) (probe.Options, error) {
	return probe.Options{Count: 3, Timeout: time.Second}, nil
}

func newAgentHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarnessWith(t, func(d *Deps) {
		d.Agents = agenthub.New(d.Store, plainOptions{}, d.Settings.Current(), time.Now)
	})
	h.setup()
	return h
}

// agentCall sends a request as an agent with a bearer token.
func (h *harness) agentCall(method, path, token string, body any) (*http.Response, map[string]any) {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Spng-Agent-Version", "0.16.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

// agentWithCheck adds an agent path and a host whose ping measures over it. It returns the token, the path and the
// row of the agent.
func (h *harness) agentWithCheck() (string, int64, int64) {
	h.t.Helper()
	resp, out := h.call("POST", "/api/v1/paths", map[string]any{"name": "Office", "kind": "agent"})
	if resp.StatusCode != 201 {
		h.t.Fatalf("create agent: %d %v", resp.StatusCode, out)
	}
	token, _ := out["token"].(string)
	path := num(out["path"].(map[string]any)["id"])
	_, made := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "192.0.2.1", "checks": []map[string]any{{"kind": "icmp"}}})
	check := num(made["checks"].([]any)[0].(map[string]any)["id"])
	if resp, out := h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"selection": map[string]any{"paths": []int64{1, path}, "groups": []int64{}}}); resp.StatusCode != 200 {
		h.t.Fatalf("choose the satellite: %d %v", resp.StatusCode, out)
	}
	var row int64
	for _, c := range h.rawChecks() {
		if c.PathID == path {
			row = c.ID
		}
	}
	if row == 0 {
		h.t.Fatalf("no row of the satellite: %v", made)
	}
	return token, path, row
}

func TestCreatingAnAgentPathShowsTheTokenOnce(t *testing.T) {
	h := newAgentHarness(t)
	resp, out := h.call("POST", "/api/v1/paths", map[string]any{"name": "Office", "kind": "agent"})
	token, _ := out["token"].(string)
	setup, _ := out["setup"].(map[string]any)
	install, _ := setup["install"].(string)
	docker, _ := setup["docker"].(string)
	if resp.StatusCode != 201 || !strings.HasPrefix(token, "spng_") {
		t.Fatalf("create: %d %v", resp.StatusCode, out)
	}
	if !strings.Contains(install, "spng satellite install --server "+h.srv.URL+" --token "+token) || !strings.Contains(docker, "SPNG_SATELLITE_TOKEN="+token) || !strings.Contains(docker, "satellite run") {
		t.Errorf("setup = %v, want the commands with server and token", setup)
	}
	_, list := h.call("GET", "/api/v1/paths", nil)
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), token) || strings.Contains(string(raw), token[5:]) {
		t.Error("the list of places shows the token again")
	}
	if !strings.Contains(string(raw), `"hasToken":true`) {
		t.Errorf("list = %s, want hasToken", raw)
	}
}

func TestAnAgentPathTakesNoSourceAddress(t *testing.T) {
	h := newAgentHarness(t)
	resp, out := h.call("POST", "/api/v1/paths", map[string]any{"name": "Office", "kind": "agent", "sourceAddress": "192.0.2.10"})
	if resp.StatusCode != 400 || !strings.Contains(errMessage(out), "satellite") {
		t.Errorf("create = %d %v, want a readable refusal", resp.StatusCode, out)
	}
}

func TestAgentEndpointsRefuseAWrongToken(t *testing.T) {
	h := newAgentHarness(t)
	for _, token := range []string{"", "spng_wrong", "nonsense"} {
		resp, out := h.agentCall("GET", "/api/v1/agent/jobs", token, nil)
		if resp.StatusCode != 401 || !strings.Contains(errMessage(out), "token") {
			t.Errorf("token %q: %d %v, want 401 naming the token", token, resp.StatusCode, out)
		}
	}
}

func TestAnAgentGetsItsJobsAndDeliversRounds(t *testing.T) {
	h := newAgentHarness(t)
	token, _, row := h.agentWithCheck()
	resp, jobs := h.agentCall("GET", "/api/v1/agent/jobs", token, nil)
	list, _ := jobs["jobs"].([]any)
	if resp.StatusCode != 200 || len(list) != 1 || num(list[0].(map[string]any)["id"]) != row {
		t.Fatalf("jobs = %d %v", resp.StatusCode, jobs)
	}
	now := time.Now().UTC()
	resp, out := h.agentCall("POST", "/api/v1/agent/results", token, agenthub.Batch{Version: "0.16.0", SentAt: now,
		Rounds: []agenthub.Round{{CheckID: row, At: now.Add(-time.Second), Sent: 3, RTTs: []float64{1, 2, 3}}}})
	if resp.StatusCode != 200 || num(out["accepted"]) != 1 {
		t.Fatalf("results = %d %v", resp.StatusCode, out)
	}
	stored, _ := h.st.Rounds(context.Background(), row, now.Add(-time.Hour), now.Add(time.Hour))
	if len(stored) != 1 {
		t.Errorf("stored %d rounds, want 1", len(stored))
	}
	resp, out = h.agentCall("POST", "/api/v1/agent/results", token, agenthub.Batch{SentAt: now.Add(-time.Hour)})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "clock") {
		t.Errorf("skewed batch = %d %v, want 422 naming the clock", resp.StatusCode, out)
	}
}

func TestStatesShowWhatTheAgentIsDoing(t *testing.T) {
	h := newAgentHarness(t)
	token, path, row := h.agentWithCheck()
	note := func() string {
		for _, v := range h.viewsOf(1) {
			for _, p := range v["paths"].([]any) {
				st := p.(map[string]any)
				if num(st["pathId"]) == path {
					s, _ := st["note"].(string)
					return s
				}
			}
		}
		return "no state"
	}
	if got := note(); !strings.Contains(got, "Waiting for the satellite") {
		t.Errorf("before contact: %q", got)
	}
	now := time.Now().UTC()
	h.agentCall("POST", "/api/v1/agent/results", token, agenthub.Batch{SentAt: now, Rounds: []agenthub.Round{{CheckID: row, At: now, Problem: "The satellite may not send pings."}}})
	if got := note(); got != "The satellite may not send pings." {
		t.Errorf("after a problem: %q", got)
	}
}

func TestANewTokenReplacesTheOldAndRevokingStopsIt(t *testing.T) {
	h := newAgentHarness(t)
	old, path, _ := h.agentWithCheck()
	resp, out := h.call("POST", "/api/v1/paths/"+itoa(path)+"/token", nil)
	fresh, _ := out["token"].(string)
	if resp.StatusCode != 200 || fresh == "" || fresh == old {
		t.Fatalf("new token = %d %v", resp.StatusCode, out)
	}
	if resp, _ := h.agentCall("GET", "/api/v1/agent/jobs", old, nil); resp.StatusCode != 401 {
		t.Errorf("old token = %d, want 401", resp.StatusCode)
	}
	if resp, _ := h.call("DELETE", "/api/v1/paths/"+itoa(path)+"/token", nil); resp.StatusCode != 204 {
		t.Errorf("revoke = %d", resp.StatusCode)
	}
	if resp, _ := h.agentCall("GET", "/api/v1/agent/jobs", fresh, nil); resp.StatusCode != 401 {
		t.Errorf("revoked token = %d, want 401", resp.StatusCode)
	}
	if resp, out := h.call("POST", "/api/v1/paths/1/token", nil); resp.StatusCode != 409 {
		t.Errorf("token for the place Server = %d %v, want 409", resp.StatusCode, out)
	}
}

func TestTheCredentialSwitchIsSavedAtThePath(t *testing.T) {
	h := newAgentHarness(t)
	_, path, _ := h.agentWithCheck()
	resp, out := h.call("PATCH", "/api/v1/paths/"+itoa(path), map[string]any{"allowCredentials": true})
	if resp.StatusCode != 200 || out["path"].(map[string]any)["allowCredentials"] != true {
		t.Errorf("patch = %d %v", resp.StatusCode, out)
	}
}

func TestTheLargestDeliveryOfAnAgentFitsARequest(t *testing.T) {
	if agenthub.DefaultMaxBatchBytes > maxBodyBytes {
		t.Errorf("satellites deliver up to %d bytes, the API reads %d", agenthub.DefaultMaxBatchBytes, maxBodyBytes)
	}
}
