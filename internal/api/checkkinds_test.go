package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/store"
)

// hostAt creates a host with the given address and returns its number.
func (h *harness) hostAt(name, addr string) int64 {
	h.t.Helper()
	tg, err := h.st.CreateTarget(context.Background(), store.Target{Kind: store.KindHost, Name: name, Address: addr})
	if err != nil {
		h.t.Fatal(err)
	}
	return tg.ID
}

func (h *harness) rawChecks() []store.Check {
	h.t.Helper()
	cs, err := h.st.ListChecks(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return cs
}

// answerText sends a request and returns the whole answer as text, to search it for secrets.
func (h *harness) answerText(method, path string, body any) string {
	h.t.Helper()
	_, out := h.call(method, path, body)
	b, _ := json.Marshal(out)
	return string(b)
}

func TestAddAnHTTPCheckToAHost(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Shop", "192.0.2.10")
	before := h.sched.reloads.Load()
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": "http", "settings": map[string]any{"path": "/health"}})
	if resp.StatusCode != 201 {
		t.Fatalf("add: %d %v", resp.StatusCode, out)
	}
	c := out["check"].(map[string]any)
	if c["kind"] != "http" || c["label"] != "HTTPS /health" || c["enabled"] != true {
		t.Errorf("check = %v, want an enabled http check labelled HTTPS /health", c)
	}
	if h.sched.reloads.Load() <= before {
		t.Error("the scheduler must read the checks again")
	}
	_, list := h.call("GET", "/api/v1/targets", nil)
	found := false
	for _, x := range list["checks"].([]any) {
		if x.(map[string]any)["label"] == "HTTPS /health" {
			found = true
		}
	}
	if !found {
		t.Errorf("the list of targets must show the new check: %v", list["checks"])
	}
}

func TestAddCheckRejectsBadSettingsReadably(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Shop", "192.0.2.10")
	url := "/api/v1/targets/" + itoa(id) + "/checks"

	resp, out := h.call("POST", url, map[string]any{"kind": "tcp", "settings": map[string]any{}})
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 400 || e["code"] != "invalid_port" {
		t.Errorf("tcp without a port: %d %v, want 400 invalid_port", resp.StatusCode, out)
	}
	resp, out = h.call("POST", url, map[string]any{"kind": "gopher"})
	if resp.StatusCode != 400 || !strings.Contains(errMessage(out), "icmp, tcp, http, dns") {
		t.Errorf("unknown kind: %d %q, want the list of kinds", resp.StatusCode, errMessage(out))
	}
	if resp, _ := h.call("POST", "/api/v1/targets/9999/checks", map[string]any{"kind": "icmp"}); resp.StatusCode != 404 {
		t.Errorf("unknown host: %d, want 404", resp.StatusCode)
	}
	if n := len(h.rawChecks()); n != 0 {
		t.Errorf("%d checks were created by refused requests", n)
	}
}

func TestDNSCheckOnAnIPAddressNeedsAName(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Resolver", "10.0.0.53")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": "dns"})
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 400 || e["code"] != "invalid_dns_name" || !strings.Contains(errMessage(out), "A DNS check on an IP address needs the name to ask for. Enter the name in the field name.") {
		t.Errorf("%d %v, want 400 invalid_dns_name with its hint", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": "dns", "settings": map[string]any{"name": "example.org"}})
	if resp.StatusCode != 201 || out["check"].(map[string]any)["label"] != "DNS A example.org" {
		t.Errorf("with a name: %d %v", resp.StatusCode, out)
	}
}

func TestDeleteACheck(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, check := h.host("Router")
	before := h.sched.reloads.Load()
	if resp, _ := h.call("DELETE", "/api/v1/checks/"+itoa(check), nil); resp.StatusCode != 204 {
		t.Fatalf("delete: %d, want 204", resp.StatusCode)
	}
	if h.sched.reloads.Load() <= before {
		t.Error("the scheduler must read the checks again")
	}
	if n := len(h.rawChecks()); n != 0 {
		t.Errorf("%d checks are left", n)
	}
	resp, out := h.call("DELETE", "/api/v1/checks/"+itoa(check), nil)
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 404 || e["code"] != "check_not_found" {
		t.Errorf("second delete: %d %v, want 404 check_not_found", resp.StatusCode, out)
	}
}

func TestHeadersAreSealedAndNeverShown(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Api", "192.0.2.20")
	body := map[string]any{"kind": "http", "settings": map[string]any{"headers": []string{"Authorization: Bearer SECRET123"}}}
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", body)
	if resp.StatusCode != 201 {
		t.Fatalf("add: %d %v", resp.StatusCode, out)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "SECRET123") || !strings.Contains(string(raw), "Authorization: ••••••") || strings.Contains(string(raw), "headersSealed") {
		t.Errorf("answer = %s, want the masked header only", raw)
	}
	if list := h.answerText("GET", "/api/v1/targets", nil); strings.Contains(list, "SECRET123") || !strings.Contains(list, "Authorization: ••••••") || strings.Contains(list, "headersSealed") {
		t.Errorf("list = %s, want the masked header only", list)
	}
	stored := h.rawChecks()[0]
	if strings.Contains(fmt.Sprint(stored.Settings), "SECRET123") {
		t.Errorf("the database holds the plain header: %v", stored.Settings)
	}
	sealed, _ := stored.Settings["headersSealed"].(string)
	plain, err := h.sealer.Open(sealed)
	if err != nil || !strings.Contains(plain, "Authorization: Bearer SECRET123") {
		t.Errorf("sealed = %q opens to %q (%v), want the header line", sealed, plain, err)
	}
	if _, has := stored.Settings["headers"]; has {
		t.Errorf("the plain list must not be stored: %v", stored.Settings)
	}
}

func TestKeepingAMaskedHeaderKeepsTheStoredValue(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Api", "192.0.2.20")
	_, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": "http", "settings": map[string]any{"headers": []string{"Authorization: Bearer SECRET123"}}})
	check := num(out["check"].(map[string]any)["id"])
	url := "/api/v1/checks/" + itoa(check)

	resp, out := h.call("PATCH", url, map[string]any{"settings": map[string]any{"headers": []string{"Authorization: ••••••", "X-New: 1"}}})
	if resp.StatusCode != 200 {
		t.Fatalf("patch: %d %v", resp.StatusCode, out)
	}
	sealed, _ := h.rawChecks()[0].Settings["headersSealed"].(string)
	plain, err := h.sealer.Open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	if err := json.Unmarshal([]byte(plain), &lines); err != nil || len(lines) != 2 || lines[0] != "Authorization: Bearer SECRET123" || lines[1] != "X-New: 1" {
		t.Errorf("stored headers = %v (%v), want the kept value and the new header", lines, err)
	}

	resp, out = h.call("PATCH", url, map[string]any{"settings": map[string]any{"headers": []string{"X-Other: ••••••"}}})
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 400 || e["code"] != "header_value_missing" || !strings.Contains(errMessage(out), "The header X-Other has no saved value to keep. Enter the value again.") {
		t.Errorf("unknown masked header: %d %v, want 400 header_value_missing", resp.StatusCode, out)
	}
}

func TestHeaderValuesNeverAppearInErrorMessages(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Api", "192.0.2.20")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": "http", "settings": map[string]any{"headers": []string{"X-Ok: 1", "Authorization Bearer SECRET123"}}})
	if resp.StatusCode == 201 || strings.Contains(errMessage(out), "SECRET123") || !strings.Contains(errMessage(out), "Header 2") {
		t.Errorf("%d %q, want a refusal that names line 2 and keeps the value out", resp.StatusCode, errMessage(out))
	}
}

func TestUnreadableHeadersAreExplainedAndNotShown(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Api", "192.0.2.20")
	_, err := h.st.CreateCheck(context.Background(), store.Check{TargetID: id, Kind: "http", Enabled: true, Settings: map[string]any{"headersSealed": "not-a-sealed-value"}})
	if err != nil {
		t.Fatal(err)
	}
	_, list := h.call("GET", "/api/v1/targets", nil)
	c := list["checks"].([]any)[0].(map[string]any)
	headers, _ := c["settings"].(map[string]any)["headers"].([]any)
	if len(headers) != 0 || !strings.Contains(fmt.Sprint(c["note"]), "The saved headers of this check cannot be read with the current key file.") {
		t.Errorf("check = %v, want empty headers and the explanation in note", c)
	}
}

func TestChecksShowTheProblemAndTheCertificate(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Shop", "192.0.2.10")
	_, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": "http"})
	check := num(out["check"].(map[string]any)["id"])
	end := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	h.sched.mu.Lock()
	h.sched.lastErrors = map[int64]string{check: "The answer had status 503, which is not in 200-399."}
	h.sched.hints = map[int64]scheduler.Hints{check: {CertExpires: end}}
	h.sched.mu.Unlock()
	_, list := h.call("GET", "/api/v1/targets", nil)
	c := list["checks"].([]any)[0].(map[string]any)
	if c["note"] != "The answer had status 503, which is not in 200-399." || c["certExpires"] != "2027-03-01T12:00:00Z" {
		t.Errorf("check = %v, want the note and the end of the certificate", c)
	}
}

func TestTestEndpointShowsTheAnswerOfAnHTTPCheck(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Api", "192.0.2.21")
	h.sched.testResult = scheduler.TestResult{Sent: 1, RTTs: []float64{20}, Answer: &probe.Answer{
		Proto: "HTTP/2.0", Status: 200, ContentType: "application/json", Size: 21, Snippet: `{"status":"ok"}`,
	}}
	resp, out := h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "kind": "http", "settings": map[string]any{"method": "PUT", "body": "{}", "bodyType": "json"}})
	if resp.StatusCode != 200 {
		t.Fatalf("test: %d %v", resp.StatusCode, out)
	}
	a, _ := out["result"].(map[string]any)["answer"].(map[string]any)
	if a["protocol"] != "HTTP/2.0" || num(a["status"]) != 200 || a["contentType"] != "application/json" || a["snippet"] != `{"status":"ok"}` || num(a["size"]) != 21 {
		t.Errorf("answer = %v", a)
	}
	resp, out = h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "kind": "http", "settings": map[string]any{"method": "GET", "body": "{}"}})
	if resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(out), "POST, PUT, PATCH, DELETE") {
		t.Errorf("a body with GET must be refused with the methods that take one: %d %v", resp.StatusCode, out)
	}
}

func TestTestEndpointMeasuresOneRoundWithoutSaving(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Api", "192.0.2.20")
	h.sched.testResult = scheduler.TestResult{Sent: 3, RTTs: []float64{10, 12}, LossPercent: 100.0 / 3, Note: "Connection refused on port 22."}
	resp, out := h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "kind": "http", "settings": map[string]any{"headers": []string{"Authorization: Bearer SECRET123"}}})
	if resp.StatusCode != 200 {
		t.Fatalf("test: %d %v", resp.StatusCode, out)
	}
	r := out["result"].(map[string]any)
	if num(r["sent"]) != 3 || len(r["rtts"].([]any)) != 2 || r["lossPercent"] != 33.3 || r["note"] != "Connection refused on port 22." {
		t.Errorf("result = %v", r)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "SECRET123") {
		t.Errorf("the answer repeats a header value: %s", raw)
	}
	if n := len(h.rawChecks()); n != 0 {
		t.Errorf("a test must not save anything, found %d checks", n)
	}
	if len(h.sched.tests) != 1 || h.sched.tests[0].Kind != "http" || h.sched.tests[0].Address != "192.0.2.20" {
		t.Fatalf("scheduler tests = %v", h.sched.tests)
	}
	if hs, _ := h.sched.tests[0].Settings["headers"].([]string); len(hs) != 1 || hs[0] != "Authorization: Bearer SECRET123" {
		t.Errorf("the test must use the header in plain form, got %v", h.sched.tests[0].Settings)
	}
	if _, has := h.sched.tests[0].Settings["headersSealed"]; has {
		t.Error("a test run must not seal the headers")
	}
}

func TestTestEndpointUsesTheStoredValueOfAMaskedHeader(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Api", "192.0.2.20")
	_, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": "http", "settings": map[string]any{"headers": []string{"Authorization: Bearer SECRET123"}}})
	check := num(out["check"].(map[string]any)["id"])
	resp, out := h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "checkId": check, "kind": "http", "settings": map[string]any{"headers": []string{"Authorization: ••••••"}}})
	if resp.StatusCode != 200 {
		t.Fatalf("test: %d %v", resp.StatusCode, out)
	}
	if hs, _ := h.sched.tests[0].Settings["headers"].([]string); len(hs) != 1 || hs[0] != "Authorization: Bearer SECRET123" {
		t.Errorf("headers = %v, want the stored value", hs)
	}
	resp, out = h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "kind": "http", "settings": map[string]any{"headers": []string{"Authorization: ••••••"}}})
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 400 || e["code"] != "header_value_missing" {
		t.Errorf("a masked value without a saved check: %d %v, want header_value_missing", resp.StatusCode, out)
	}
}

func TestTestEndpointRefusesAFolderAndBadKinds(t *testing.T) {
	h := newHarness(t)
	h.setup()
	folder, _ := h.st.CreateTarget(context.Background(), store.Target{Kind: store.KindFolder, Name: "F"})
	resp, out := h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": folder.ID, "kind": "icmp"})
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 409 || e["code"] != "target_not_host" {
		t.Errorf("folder: %d %v", resp.StatusCode, out)
	}
	id := h.hostAt("H", "192.0.2.1")
	resp, out = h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "kind": "gopher"})
	if resp.StatusCode != 400 || !strings.Contains(errMessage(out), "icmp, tcp, http, dns") {
		t.Errorf("kind: %d %q", resp.StatusCode, errMessage(out))
	}
	resp, out = h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "kind": "tcp", "settings": map[string]any{}})
	e, _ = out["error"].(map[string]any)
	if resp.StatusCode != 400 || e["code"] != "invalid_port" {
		t.Errorf("settings: %d %v", resp.StatusCode, out)
	}
	if len(h.sched.tests) != 0 {
		t.Errorf("a refused test must not run, got %v", h.sched.tests)
	}
}

func TestChecksNeedLogin(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id, check := h.host("Router")
	h.client.Jar = nil
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/targets/" + itoa(id) + "/checks"},
		{"DELETE", "/api/v1/checks/" + itoa(check)},
		{"POST", "/api/v1/checks/test"},
	} {
		if resp, _ := h.call(c.method, c.path, map[string]any{"kind": "icmp"}); resp.StatusCode != 401 {
			t.Errorf("%s %s without sign-in: %d, want 401", c.method, c.path, resp.StatusCode)
		}
	}
}

func TestCreateHostAcceptsProposalsWithSettings(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, out := h.call("POST", "/api/v1/targets", map[string]any{
		"kind": "host", "name": "Box", "address": "192.0.2.30",
		"checks": []map[string]any{{"kind": "icmp"}, {"kind": "tcp", "settings": map[string]any{"port": 22}}},
	})
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %v", resp.StatusCode, out)
	}
	cs := h.rawChecks()
	if len(cs) != 2 || cs[0].Kind != "icmp" || cs[1].Kind != "tcp" || num(cs[1].Settings["port"]) != 22 {
		t.Errorf("checks = %+v, want an icmp and a tcp check on port 22", cs)
	}
	resp, out = h.call("POST", "/api/v1/targets", map[string]any{
		"kind": "host", "name": "Bad", "address": "192.0.2.31",
		"checks": []map[string]any{{"kind": "tcp", "settings": map[string]any{}}},
	})
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 400 || e["code"] != "invalid_port" {
		t.Errorf("a proposal without a port: %d %v, want 400 invalid_port", resp.StatusCode, out)
	}
	_, list := h.call("GET", "/api/v1/targets", nil)
	for _, tg := range list["targets"].([]any) {
		if tg.(map[string]any)["name"] == "Bad" {
			t.Error("a refused proposal must not leave the host behind")
		}
	}
}

func TestDetectProposesTheOpenPortsAsChecks(t *testing.T) {
	h := newHarnessWith(t, func(d *Deps) { d.Ports = openPorts{22: true, 443: true} })
	h.setup()
	resp, out := h.call("POST", "/api/v1/detect", map[string]any{"input": "known.example.de"})
	if resp.StatusCode != 200 {
		t.Fatalf("detect: %d %v", resp.StatusCode, out)
	}
	checks := out["checks"].([]any)
	if len(checks) != 3 {
		t.Fatalf("checks = %v, want ping, TCP 22 and HTTPS 443", checks)
	}
	labels := []string{}
	for _, c := range checks {
		labels = append(labels, c.(map[string]any)["label"].(string))
	}
	if strings.Join(labels, "|") != "Ping|TCP 22|HTTPS /" {
		t.Errorf("labels = %v", labels)
	}
	// the proposals can be sent back to create the host as they are
	resp, out = h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "known.example.de", "checks": checks})
	if resp.StatusCode != 201 {
		t.Fatalf("create from the proposals: %d %v", resp.StatusCode, out)
	}
	if n := len(h.rawChecks()); n != 3 {
		t.Errorf("%d checks were created, want 3", n)
	}
}

func TestTheNoticeOfACheckIsShownBesideItsState(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id, check := h.host("Router")
	h.sched.mu.Lock()
	h.sched.hints = map[int64]scheduler.Hints{check: {Notice: "The name server gives no answer."}}
	h.sched.mu.Unlock()
	for _, path := range []string{"/api/v1/targets", "/api/v1/targets/" + itoa(id) + "/series"} {
		_, body := h.raw(path, nil)
		if !strings.Contains(string(body), `"notice":"The name server gives no answer."`) {
			t.Errorf("%s lacks the notice: %s", path, body)
		}
	}
}
