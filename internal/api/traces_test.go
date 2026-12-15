package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/store"
	"github.com/brightcolor/smokeping-ng/internal/trace"
)

func pathFor(addr string) trace.Result {
	return trace.Result{Address: addr, Reached: true, Hops: []trace.Hop{
		{TTL: 1, Address: "10.0.0.1", Sent: 3, Received: 3, AvgMs: 1},
		{TTL: 2, Address: addr, Sent: 3, Received: 3, AvgMs: 4},
	}}
}

// traceHarness wires the trace service with a fake tracer. The service follows setting changes like the real one.
func traceHarness(t *testing.T, fake *trace.Fake) (*harness, *trace.Service) {
	t.Helper()
	var svc *trace.Service
	h := newHarnessWith(t, func(d *Deps) {
		svc = trace.NewService(d.Store, fake, d.Settings.Current(), time.Now)
		d.Settings.OnChange(svc.SetValues)
		t.Cleanup(svc.Close)
		d.Trace = svc
	})
	return h, svc
}

func TestTraceEndpointsNeedASignedInUser(t *testing.T) {
	h, _ := traceHarness(t, &trace.Fake{Result: pathFor("192.0.2.5")})
	h.setup()
	h.call("DELETE", "/api/v1/session", nil)
	for _, c := range [][2]string{{"POST", "/api/v1/targets/1/traces"}, {"GET", "/api/v1/targets/1/traces"}, {"GET", "/api/v1/traces/1"}} {
		if resp, _ := h.call(c[0], c[1], nil); resp.StatusCode != 401 {
			t.Errorf("%s %s signed out = %d, want 401", c[0], c[1], resp.StatusCode)
		}
	}
}

func TestPostMeasuresThePathNowAndReturnsIt(t *testing.T) {
	fake := &trace.Fake{Result: pathFor("192.0.2.5")}
	h, _ := traceHarness(t, fake)
	h.setup()
	tid, _ := h.host("router")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(tid)+"/traces", nil)
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, body %v", resp.StatusCode, out)
	}
	tr := out["trace"].(map[string]any)
	hops := tr["hops"].([]any)
	if tr["id"] == float64(0) || tr["targetId"] != float64(tid) || tr["source"] != "manual" || tr["status"] != "done" || tr["reached"] != true || len(hops) != 2 {
		t.Fatalf("trace = %v", tr)
	}
	if hop := hops[0].(map[string]any); hop["ttl"] != float64(1) || hop["address"] != "10.0.0.1" || hop["avgMs"] != float64(1) {
		t.Errorf("hop 1 = %v", hop)
	}
	if fake.LastAddress() != "192.0.2.5" {
		t.Errorf("the trace goes to the address of the host: %q", fake.LastAddress())
	}
}

func TestPostOnAFolderAndOnAnUnknownHostIsRefused(t *testing.T) {
	h, _ := traceHarness(t, &trace.Fake{Result: pathFor("192.0.2.5")})
	h.setup()
	folder, err := h.st.CreateTarget(context.Background(), store.Target{Kind: store.KindFolder, Name: "Berlin"})
	if err != nil {
		t.Fatal(err)
	}
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(folder.ID)+"/traces", nil)
	if resp.StatusCode != 409 || errCode(out) != "target_not_host" {
		t.Errorf("folder: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/targets/4242/traces", nil)
	if resp.StatusCode != 404 {
		t.Errorf("unknown host: %d %v", resp.StatusCode, out)
	}
}

func TestTraceWithoutTheRightExplainsWhatToDo(t *testing.T) {
	h, _ := traceHarness(t, &trace.Fake{Err: trace.ErrNoPermission})
	h.setup()
	tid, _ := h.host("router")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(tid)+"/traces", nil)
	msg, _ := out["error"].(map[string]any)["hint"].(string)
	if resp.StatusCode != 503 || errCode(out) != "trace_no_permission" || !strings.Contains(msg, "cap_add") {
		t.Fatalf("status %d, body %v", resp.StatusCode, out)
	}
}

func TestTraceIsRefusedWhileAllPlacesAreTaken(t *testing.T) {
	gate := make(chan struct{})
	fake := &trace.Fake{Do: func(ctx context.Context, _ string, _ trace.Options) (trace.Result, error) {
		select {
		case <-gate:
		case <-ctx.Done():
		}
		return pathFor("192.0.2.5"), nil
	}}
	h, svc := traceHarness(t, fake)
	h.setup()
	h.call("PUT", "/api/v1/settings/trace.max_concurrent", map[string]any{"value": "1"})
	tid, _ := h.host("router")
	done := make(chan struct{})
	go func() {
		_, _ = svc.Run(context.Background(), tid)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for fake.CallCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(tid)+"/traces", nil)
	if resp.StatusCode != 429 || errCode(out) != "trace_busy" || !strings.Contains(out["error"].(map[string]any)["hint"].(string), "trace.max_concurrent") {
		t.Fatalf("status %d, body %v", resp.StatusCode, out)
	}
	close(gate)
	<-done
}

func TestSwitchingTheTraceOffAnswersReadably(t *testing.T) {
	h, _ := traceHarness(t, &trace.Fake{Result: pathFor("192.0.2.5")})
	h.setup()
	tid, _ := h.host("router")
	h.call("PUT", "/api/v1/settings/trace.enabled", map[string]any{"value": "off"})
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(tid)+"/traces", nil)
	if resp.StatusCode != 409 || errCode(out) != "trace_disabled" {
		t.Fatalf("status %d, body %v", resp.StatusCode, out)
	}
}

func TestWithoutATraceServiceTheEndpointsAnswerReadably(t *testing.T) {
	h := newHarness(t)
	h.setup()
	for _, c := range [][2]string{{"POST", "/api/v1/targets/1/traces"}, {"GET", "/api/v1/targets/1/traces"}, {"GET", "/api/v1/traces/1"}} {
		resp, out := h.call(c[0], c[1], nil)
		if resp.StatusCode != 409 || errCode(out) != "trace_disabled" {
			t.Errorf("%s %s: %d %v", c[0], c[1], resp.StatusCode, out)
		}
	}
}

func TestListAndReadSavedTraces(t *testing.T) {
	h, _ := traceHarness(t, &trace.Fake{Result: pathFor("192.0.2.5")})
	h.setup()
	tid, _ := h.host("router")
	var ids []float64
	for i := 0; i < 3; i++ {
		_, out := h.call("POST", "/api/v1/targets/"+itoa(tid)+"/traces", nil)
		ids = append(ids, out["trace"].(map[string]any)["id"].(float64))
		time.Sleep(2 * time.Millisecond)
	}
	resp, out := h.call("GET", "/api/v1/targets/"+itoa(tid)+"/traces?limit=2", nil)
	list := out["traces"].([]any)
	if resp.StatusCode != 200 || len(list) != 2 || list[0].(map[string]any)["id"] != ids[2] || list[1].(map[string]any)["id"] != ids[1] {
		t.Fatalf("list: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("GET", "/api/v1/traces/"+itoa(int64(ids[0])), nil)
	if resp.StatusCode != 200 || out["trace"].(map[string]any)["id"] != ids[0] {
		t.Fatalf("single: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("GET", "/api/v1/targets/"+itoa(tid)+"/traces", nil)
	if resp.StatusCode != 200 || len(out["traces"].([]any)) != 3 {
		t.Fatalf("the list without a limit shows all of them: %d %v", resp.StatusCode, out)
	}
}

func TestTraceListLimitFollowsTheSetting(t *testing.T) {
	h, _ := traceHarness(t, &trace.Fake{Result: pathFor("192.0.2.5")})
	h.setup()
	h.call("PUT", "/api/v1/settings/alerts.history_page_size", map[string]any{"value": "2"})
	tid, _ := h.host("router")
	for i := 0; i < 3; i++ {
		h.call("POST", "/api/v1/targets/"+itoa(tid)+"/traces", nil)
		time.Sleep(2 * time.Millisecond)
	}
	_, out := h.call("GET", "/api/v1/targets/"+itoa(tid)+"/traces", nil)
	if n := len(out["traces"].([]any)); n != 2 {
		t.Errorf("the default length is the setting alerts.history_page_size: %d", n)
	}
	for _, q := range []string{"0", "3", "x"} {
		resp, out := h.call("GET", "/api/v1/targets/"+itoa(tid)+"/traces?limit="+q, nil)
		if resp.StatusCode != 422 || errCode(out) != "invalid_limit" || !strings.Contains(out["error"].(map[string]any)["hint"].(string), "alerts.history_page_size") {
			t.Errorf("limit %s: %d %v", q, resp.StatusCode, out)
		}
	}
}

func TestUnknownTraceIsNotFound(t *testing.T) {
	h, _ := traceHarness(t, &trace.Fake{Result: pathFor("192.0.2.5")})
	h.setup()
	for _, p := range []string{"/api/v1/traces/999", "/api/v1/traces/abc", "/api/v1/targets/4242/traces"} {
		resp, out := h.call("GET", p, nil)
		if resp.StatusCode != 404 {
			t.Errorf("GET %s = %d %v, want 404", p, resp.StatusCode, out)
		}
	}
	if resp, out := h.call("GET", "/api/v1/traces/999", nil); errCode(out) != "trace_not_found" {
		t.Errorf("code %v (%d)", out, resp.StatusCode)
	}
}

func TestOtherMethodsOnTraceEndpointsAreRefused(t *testing.T) {
	h, _ := traceHarness(t, &trace.Fake{Result: pathFor("192.0.2.5")})
	h.setup()
	for _, c := range [][2]string{{"DELETE", "/api/v1/traces/1"}, {"PUT", "/api/v1/targets/1/traces"}} {
		if resp, _ := h.call(c[0], c[1], nil); resp.StatusCode != 405 {
			t.Errorf("%s %s = %d, want 405", c[0], c[1], resp.StatusCode)
		}
	}
}

func TestAlarmHistoryLinksToTheTrace(t *testing.T) {
	h, _ := traceHarness(t, &trace.Fake{Result: pathFor("192.0.2.5")})
	h.setup()
	tid, cid := h.host("router")
	ctx := context.Background()
	rule, err := h.st.CreateAlertRule(ctx, store.AlertRule{Name: "Loss", Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 3, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	ev := store.AlertEvent{At: at, Kind: store.EventRaised, RuleID: rule.ID, RuleName: "Loss", TargetID: tid, TargetName: "router", Value: 50, Message: "m"}
	withTrace, err := h.st.RaiseAlert(ctx, store.AlertState{RuleID: rule.ID, CheckID: cid, Since: at, Value: 50, Message: "m"}, ev)
	if err != nil {
		t.Fatal(err)
	}
	ev.Kind, ev.At = store.EventCleared, at.Add(time.Minute)
	without, err := h.st.ClearAlert(ctx, rule.ID, cid, ev)
	if err != nil {
		t.Fatal(err)
	}
	traceID, err := h.st.SaveTrace(ctx, store.Trace{TargetID: tid, AlertEventID: withTrace, At: at, Source: "alarm", Address: "a", Status: "done", Hops: []byte("[]")})
	if err != nil {
		t.Fatal(err)
	}
	_, out := h.call("GET", "/api/v1/alerts", nil)
	got := map[float64]float64{}
	for _, e := range out["events"].([]any) {
		m := e.(map[string]any)
		got[m["id"].(float64)] = m["traceId"].(float64)
	}
	if got[float64(withTrace)] != float64(traceID) || got[float64(without)] != 0 || len(got) != 2 {
		t.Fatalf("trace ids by alarm: %v, want %d for alarm %d and 0 for alarm %d", got, traceID, withTrace, without)
	}
}

func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}
