package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/brightcolor/spng/internal/auth"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/secret"
	"github.com/brightcolor/spng/internal/settings"
	"github.com/brightcolor/spng/internal/store"
)

type fakeScheduler struct {
	reloads atomic.Int32
	health  scheduler.Health

	mu         sync.Mutex
	hints      map[int64]scheduler.Hints
	lastErrors map[int64]string
	testResult scheduler.TestResult
	testErr    error
	tests      []testCall
}

// testCall is what the API asked the scheduler to test.
type testCall struct {
	Kind, Address string
	Settings      map[string]any
	Source        string
}

func (f *fakeScheduler) Hints(id int64) scheduler.Hints {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hints[id]
}

func (f *fakeScheduler) Test(ctx context.Context, kind, address string, settings map[string]any) (scheduler.TestResult, error) {
	return f.TestFrom(ctx, kind, address, settings, "")
}

func (f *fakeScheduler) TestFrom(_ context.Context, kind, address string, settings map[string]any, source string) (scheduler.TestResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tests = append(f.tests, testCall{kind, address, settings, source})
	return f.testResult, f.testErr
}

func (f *fakeScheduler) Reload(context.Context) error { f.reloads.Add(1); return nil }
func (f *fakeScheduler) LastError(id int64) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.lastErrors[id]
	return m, ok
}
func (f *fakeScheduler) Health() scheduler.Health { return f.health }

// openPorts is a detect.PortProber that finds exactly the listed ports open; the zero value finds none.
type openPorts map[int]bool

func (o openPorts) Open(_ context.Context, _ netip.Addr, port int, _ time.Duration) bool {
	return o[port]
}

type fakeAlerts struct{ reloads atomic.Int32 }

func (f *fakeAlerts) Reload(context.Context) error { f.reloads.Add(1); return nil }

type fakeResolver map[string][]netip.Addr

func (f fakeResolver) LookupNetIP(_ context.Context, _ string, host string) ([]netip.Addr, error) {
	if a, ok := f[host]; ok {
		return a, nil
	}
	return nil, io.EOF
}

type harness struct {
	t      *testing.T
	srv    *httptest.Server
	client *http.Client
	st     *store.Store
	auth   *auth.Service
	sched  *fakeScheduler
	alerts *fakeAlerts
	probe  *probe.Fake
	sealer *secret.Cipher
}

func newHarness(t *testing.T) *harness { return newHarnessWith(t, nil) }

// newHarnessWith builds the harness; adjust may change the dependencies before the server is created.
func newHarnessWith(t *testing.T, adjust func(*Deps)) *harness {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	mgr, err := settings.New(context.Background(), st, "", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, st: st, sched: &fakeScheduler{}, alerts: &fakeAlerts{}, probe: &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond}}}}}
	h.sealer, err = secret.LoadOrCreateKey("spng.key", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.auth = auth.New(st, mgr.Current(), time.Now)
	h.auth.SetSealer(h.sealer)
	mgr.OnChange(h.auth.SetValues)
	web := fstest.MapFS{
		"index.html":  {Data: []byte("<!doctype html><title>spng</title>")},
		"assets/x.js": {Data: []byte("console.log(1)")},
	}
	deps := Deps{
		Store: st, Auth: h.auth, Settings: mgr, Scheduler: h.sched, Alerts: h.alerts, Probe: h.probe,
		Sealer: h.sealer, Ports: openPorts{}, Resolver: fakeResolver{"known.example.de": {netip.MustParseAddr("192.0.2.1")}},
		Web: web, Version: "test", Now: time.Now,
	}
	if adjust != nil {
		adjust(&deps)
	}
	handler := NewServer(deps)
	h.srv = httptest.NewServer(handler)
	t.Cleanup(h.srv.Close)
	jar, _ := cookiejar.New(nil)
	h.client = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return h
}

// call sends a request and decodes a JSON object answer (nil when the body is not a JSON object).
func (h *harness) call(method, path string, body any) (*http.Response, map[string]any) {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	if body != nil || method == "POST" || method == "PUT" || method == "PATCH" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

func (h *harness) setup() {
	h.t.Helper()
	code, err := h.auth.SetupCode(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	resp, out := h.call("POST", "/api/v1/setup", map[string]string{"code": code, "username": "admin", "password": "correct horse battery"})
	if resp.StatusCode != 200 {
		h.t.Fatalf("setup: %d %v", resp.StatusCode, out)
	}
}

func errMessage(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	m, _ := e["message"].(string)
	h, _ := e["hint"].(string)
	return m + " " + h
}

func num(v any) int64 { f, _ := v.(float64); return int64(f) }

func TestSetupRedirectUntilAdminExists(t *testing.T) {
	h := newHarness(t)
	resp, _ := h.call("GET", "/", nil)
	if resp.StatusCode != 302 || resp.Header.Get("Location") != "/setup" {
		t.Fatalf("GET / = %d to %q, want 302 to /setup", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = h.call("GET", "/targets/5", nil)
	if resp.StatusCode != 302 {
		t.Errorf("any page must lead to the setup, got %d", resp.StatusCode)
	}
	for _, path := range []string{"/healthz", "/api/v1/status", "/assets/x.js"} {
		if resp, _ := h.call("GET", path, nil); resp.StatusCode != 200 {
			t.Errorf("%s must stay reachable during setup, got %d", path, resp.StatusCode)
		}
	}
	if resp, _ := h.call("GET", "/setup", nil); resp.StatusCode != 200 {
		t.Errorf("/setup must show the setup page, got %d", resp.StatusCode)
	}
	_, out := h.call("GET", "/api/v1/status", nil)
	if out["setupRequired"] != true {
		t.Errorf("status = %v", out)
	}
}

func TestSetupReturns404AfterAdmin(t *testing.T) {
	h := newHarness(t)
	h.setup()
	if resp, _ := h.call("GET", "/setup", nil); resp.StatusCode != 404 {
		t.Errorf("GET /setup after setup = %d, want 404", resp.StatusCode)
	}
	resp, out := h.call("POST", "/api/v1/setup", map[string]string{"code": "x", "username": "second", "password": "another long password"})
	if resp.StatusCode != 404 || !strings.Contains(errMessage(out), "already complete") {
		t.Errorf("second setup = %d %v", resp.StatusCode, out)
	}
	if resp, _ := h.call("GET", "/", nil); resp.StatusCode != 200 {
		t.Errorf("the page must open normally after setup, got %d", resp.StatusCode)
	}
}

func TestSetupWithWrongCodeExplainsWhereToFindIt(t *testing.T) {
	h := newHarness(t)
	_, _ = h.auth.SetupCode(context.Background())
	resp, out := h.call("POST", "/api/v1/setup", map[string]string{"code": "AAAA-AAAA-AAAA-AAAA", "username": "admin", "password": "correct horse battery"})
	if resp.StatusCode != 403 || !strings.Contains(errMessage(out), "spng setup-code") {
		t.Errorf("= %d %q", resp.StatusCode, errMessage(out))
	}
}

func TestLoginLogoutAndSessionCookieFlags(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("DELETE", "/api/v1/session", nil)
	if resp, _ := h.call("GET", "/api/v1/session", nil); resp.StatusCode != 401 {
		t.Fatalf("after logout GET /session = %d, want 401", resp.StatusCode)
	}
	resp, out := h.call("POST", "/api/v1/session", map[string]string{"username": "admin", "password": "wrong password!!"})
	if resp.StatusCode != 401 || !strings.Contains(errMessage(out), "wrong") {
		t.Errorf("wrong password = %d %v", resp.StatusCode, out)
	}
	resp, _ = h.call("POST", "/api/v1/session", map[string]string{"username": "admin", "password": "correct horse battery"})
	if resp.StatusCode != 200 {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	var c *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == "spng_session" {
			c = ck
		}
	}
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge <= 0 {
		t.Errorf("session cookie = %+v", c)
	}
	if resp, out := h.call("GET", "/api/v1/session", nil); resp.StatusCode != 200 || out["user"] == nil {
		t.Errorf("GET /session = %d %v", resp.StatusCode, out)
	}
}

func TestTargetsRequireLogin(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("DELETE", "/api/v1/session", nil)
	for _, p := range []string{"/api/v1/targets", "/api/v1/settings", "/api/v1/targets/1/series"} {
		resp, out := h.call("GET", p, nil)
		if resp.StatusCode != 401 || !strings.Contains(errMessage(out), "sign in") {
			t.Errorf("%s = %d %q, want 401 with a sign-in hint", p, resp.StatusCode, errMessage(out))
		}
	}
}

func TestHealthShowsWhetherMeasuringKeepsUp(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.sched.health = scheduler.Health{Checks: 3, MaxParallel: 100, Late: 2, Utilization: 0.9,
		Problems: []string{"2 of 3 checks started late. Raise check.max_parallel."}}
	resp, out := h.call("GET", "/api/v1/health", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/v1/health = %d %v", resp.StatusCode, out)
	}
	got, _ := out["health"].(map[string]any)
	if num(got["checks"]) != 3 || num(got["late"]) != 2 || got["utilization"] != 0.9 {
		t.Errorf("health numbers wrong: %v", got)
	}
	problems, _ := got["problems"].([]any)
	if len(problems) != 1 || !strings.Contains(problems[0].(string), "check.max_parallel") {
		t.Errorf("problems = %v, want the readable text", problems)
	}

	h.call("DELETE", "/api/v1/session", nil)
	if resp, out := h.call("GET", "/api/v1/health", nil); resp.StatusCode != 401 {
		t.Errorf("health without a session = %d %v, want 401", resp.StatusCode, out)
	}
}

func TestMutatingRequestsNeedJSON(t *testing.T) {
	h := newHarness(t)
	h.setup()
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/targets", strings.NewReader("name=x&kind=folder"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 415 {
		t.Errorf("a form post must be refused with 415, got %d", resp.StatusCode)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if !strings.Contains(errMessage(out), "application/json") {
		t.Errorf("message = %q", errMessage(out))
	}
}

func TestCreateHostCreatesIcmpCheckAndReloadsScheduler(t *testing.T) {
	h := newHarness(t)
	h.setup()
	before := h.sched.reloads.Load()
	resp, out := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "https://Known.example.de/health"})
	if resp.StatusCode != 201 {
		t.Fatalf("create = %d %v", resp.StatusCode, out)
	}
	tg, _ := out["target"].(map[string]any)
	if tg["name"] != "known.example.de" || tg["address"] != "known.example.de" {
		t.Errorf("the host must be extracted from the URL and used as the default name: %v", tg)
	}
	if h.sched.reloads.Load() != before+1 {
		t.Error("the scheduler must be reloaded")
	}
	_, list := h.call("GET", "/api/v1/targets", nil)
	checks, _ := list["checks"].([]any)
	if len(checks) != 1 {
		t.Fatalf("checks = %v", list["checks"])
	}
	c := checks[0].(map[string]any)
	if c["kind"] != "icmp" || num(c["targetId"]) != num(tg["id"]) || c["enabled"] != true {
		t.Errorf("check = %v", c)
	}
}

func TestCreateHostStoresStepOnlyWhenItDiffersFromTheSetting(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, a := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "a.example.de", "checks": []map[string]any{{"kind": "icmp", "stepSeconds": 30}}})
	_, b := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "b.example.de", "checks": []map[string]any{{"kind": "icmp", "stepSeconds": 90}}})
	_, list := h.call("GET", "/api/v1/targets", nil)
	steps := map[int64]int64{}
	for _, c := range list["checks"].([]any) {
		m := c.(map[string]any)
		steps[num(m["targetId"])] = num(m["stepSeconds"])
	}
	idA := num(a["target"].(map[string]any)["id"])
	idB := num(b["target"].(map[string]any)["id"])
	if steps[idA] != 0 || steps[idB] != 90 {
		t.Errorf("steps = %v; want 0 (follows the setting) for the default and 90 for the custom step", steps)
	}
	resp, out := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "c.example.de", "checks": []map[string]any{{"kind": "icmp", "stepSeconds": 2}}})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "between 5 and 3600") {
		t.Errorf("an invalid step must be explained: %d %q", resp.StatusCode, errMessage(out))
	}
	resp, out = h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "d.example.de", "checks": []map[string]any{{"kind": "gopher"}}})
	if resp.StatusCode != 400 || !strings.Contains(errMessage(out), "gopher") {
		t.Errorf("an unknown check kind must be explained: %d %q", resp.StatusCode, errMessage(out))
	}
	_, list = h.call("GET", "/api/v1/targets", nil)
	for _, tg := range list["targets"].([]any) {
		if n := tg.(map[string]any)["name"]; n == "c.example.de" || n == "d.example.de" {
			t.Errorf("a failed creation must not leave the host %v behind", n)
		}
	}
}

func TestCreateRejectsUnreadableAddressWithExample(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, out := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "exa mple"})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "api.example.de") {
		t.Errorf("= %d %q", resp.StatusCode, errMessage(out))
	}
}

func TestFoldersMoveRenameDelete(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, a := h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": "A"})
	aid := num(a["target"].(map[string]any)["id"])
	_, b := h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": "B", "parentId": aid})
	bid := num(b["target"].(map[string]any)["id"])

	// Moving A into its own subfolder B is refused with a readable message and changes nothing.
	resp, out := h.call("PATCH", "/api/v1/targets/"+itoa(aid), map[string]any{"parentId": bid})
	if resp.StatusCode != 409 || !strings.Contains(errMessage(out), "itself or one of its subfolders") {
		t.Errorf("cycle = %d %q", resp.StatusCode, errMessage(out))
	}
	resp, out = h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": "b", "parentId": aid})
	if resp.StatusCode != 409 || !strings.Contains(errMessage(out), "already exists") {
		t.Errorf("duplicate = %d %q", resp.StatusCode, errMessage(out))
	}
	resp, _ = h.call("PATCH", "/api/v1/targets/"+itoa(bid), map[string]any{"parentId": 0, "name": "B2"})
	if resp.StatusCode != 200 {
		t.Fatalf("move and rename = %d", resp.StatusCode)
	}
	_, list := h.call("GET", "/api/v1/targets", nil)
	for _, tg := range list["targets"].([]any) {
		m := tg.(map[string]any)
		if num(m["id"]) == bid && (m["name"] != "B2" || num(m["parentId"]) != 0) {
			t.Errorf("target after patch: %v", m)
		}
	}
	if resp, _ := h.call("DELETE", "/api/v1/targets/"+itoa(aid), nil); resp.StatusCode != 204 {
		t.Errorf("delete = %d", resp.StatusCode)
	}
	resp, out = h.call("DELETE", "/api/v1/targets/"+itoa(aid), nil)
	if resp.StatusCode != 404 || !strings.Contains(errMessage(out), "does not exist") {
		t.Errorf("second delete = %d %q", resp.StatusCode, errMessage(out))
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestDetectEndpoint(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, out := h.call("POST", "/api/v1/detect", map[string]string{"input": "https://known.example.de/x"})
	if resp.StatusCode != 200 || out["host"] != "known.example.de" || out["reachable"] != true {
		t.Fatalf("detect = %d %v", resp.StatusCode, out)
	}
	// Ping and, from the pasted address, HTTPS with its path.
	if checks, _ := out["checks"].([]any); len(checks) != 2 {
		t.Errorf("checks = %v", out["checks"])
	}
	resp, out = h.call("POST", "/api/v1/detect", map[string]string{"input": "unknown.example.de"})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "could not be resolved") {
		t.Errorf("unresolvable = %d %q", resp.StatusCode, errMessage(out))
	}
}

func seedRounds(t *testing.T, h *harness, hostAddr string, rounds ...store.Round) int64 {
	t.Helper()
	_, out := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": hostAddr})
	id := num(out["target"].(map[string]any)["id"])
	_, list := h.call("GET", "/api/v1/targets", nil)
	var checkID int64
	for _, c := range list["checks"].([]any) {
		if m := c.(map[string]any); num(m["targetId"]) == id {
			checkID = num(m["id"])
		}
	}
	for _, r := range rounds {
		r.CheckID = checkID
		if err := h.st.AppendRound(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func TestSeriesJSONHasNullMedianForAllLost(t *testing.T) {
	h := newHarness(t)
	h.setup()
	now := time.Now().UTC()
	id := seedRounds(t, h, "a.example.de",
		store.Round{At: now.Add(-2 * time.Minute), Sent: 20},
		store.Round{At: now.Add(-1 * time.Minute), Sent: 20, RTTs: []float64{10, 11, 12}})
	req, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/targets/"+itoa(id)+"/series?from=-1h", nil)
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("series = %d %s", resp.StatusCode, raw)
	}
	text := string(raw)
	if strings.Contains(text, "NaN") || !strings.Contains(text, `"median":null`) || !strings.Contains(text, `"loss":1`) {
		t.Errorf("the all-lost round must be a null median with loss 1: %s", text)
	}
	var out struct {
		Points []map[string]any `json:"points"`
	}
	_ = json.Unmarshal(raw, &out)
	if len(out.Points) != 2 {
		t.Errorf("points = %d, want 2", len(out.Points))
	}
}

func TestSeriesValidatesRangeAndPoints(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := seedRounds(t, h, "a.example.de")
	base := "/api/v1/targets/" + itoa(id) + "/series"
	for query, want := range map[string]string{
		"?from=garbage": "from",
		"?from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z": "before",
		"?max_points=0":   "max_points",
		"?max_points=abc": "max_points",
	} {
		resp, out := h.call("GET", base+query, nil)
		if resp.StatusCode != 422 || !strings.Contains(errMessage(out), want) {
			t.Errorf("%s = %d %q, want 422 mentioning %q", query, resp.StatusCode, errMessage(out), want)
		}
	}
	resp, out := h.call("GET", "/api/v1/targets/9999/series", nil)
	if resp.StatusCode != 404 {
		t.Errorf("unknown target = %d %v", resp.StatusCode, out)
	}
	_, folder := h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": "F"})
	resp, out = h.call("GET", "/api/v1/targets/"+itoa(num(folder["target"].(map[string]any)["id"]))+"/series", nil)
	if resp.StatusCode != 409 || !strings.Contains(errMessage(out), "folder") {
		t.Errorf("series of a folder = %d %q", resp.StatusCode, errMessage(out))
	}
}

func TestSeriesPointLimitIsASetting(t *testing.T) {
	h := newHarness(t)
	h.setup()
	now := time.Now().UTC()
	var rounds []store.Round
	for i := 0; i < 300; i++ {
		rounds = append(rounds, store.Round{At: now.Add(-time.Duration(i+1) * time.Minute), Sent: 3, RTTs: []float64{10, 11, 12}})
	}
	id := seedRounds(t, h, "a.example.de", rounds...)
	count := func() int {
		_, out := h.call("GET", "/api/v1/targets/"+itoa(id)+"/series?from=-12h&max_points=5000", nil)
		return len(out["points"].([]any))
	}
	if n := count(); n != 300 {
		t.Fatalf("default limit: %d points, want 300", n)
	}
	if resp, out := h.call("PUT", "/api/v1/settings/api.max_series_points", map[string]string{"value": "100"}); resp.StatusCode != 200 {
		t.Fatalf("setting limit: %d %v", resp.StatusCode, out)
	}
	if n := count(); n > 100 {
		t.Errorf("with api.max_series_points=100 the series has %d points", n)
	}
}

func TestSettingsListAndPutValidatesBounds(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, out := h.call("GET", "/api/v1/settings", nil)
	items, _ := out["settings"].([]any)
	if len(items) < 10 {
		t.Fatalf("settings = %d items", len(items))
	}
	resp, out := h.call("PUT", "/api/v1/settings/check.step_seconds", map[string]string{"value": "2"})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "between 5 and 3600") {
		t.Errorf("out of range = %d %q", resp.StatusCode, errMessage(out))
	}
	before := h.sched.reloads.Load()
	resp, out = h.call("PUT", "/api/v1/settings/check.step_seconds", map[string]string{"value": "45"})
	if resp.StatusCode != 200 || out["value"] != "45" || out["saved"] != true {
		t.Errorf("valid put = %d %v", resp.StatusCode, out)
	}
	if h.sched.reloads.Load() != before+1 {
		t.Error("a settings change must reload the scheduler")
	}
	resp, out = h.call("DELETE", "/api/v1/settings/check.step_seconds", nil)
	if resp.StatusCode != 200 || out["value"] != "30" || out["saved"] != false {
		t.Errorf("reset = %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("PUT", "/api/v1/settings/no.such.key", map[string]string{"value": "1"})
	if resp.StatusCode != 404 || !strings.Contains(errMessage(out), "no.such.key") {
		t.Errorf("unknown key = %d %q", resp.StatusCode, errMessage(out))
	}
}

func TestEveryErrorIsJSONWithReadableMessage(t *testing.T) {
	h := newHarness(t)
	h.setup()
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/v1/nothing", 404},
		{"PUT", "/api/v1/targets", 405},
		{"GET", "/api/v1/targets/abc/series", 404},
	} {
		resp, out := h.call(tc.method, tc.path, nil)
		if resp.StatusCode != tc.status || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") || errMessage(out) == " " {
			t.Errorf("%s %s = %d %s %v", tc.method, tc.path, resp.StatusCode, resp.Header.Get("Content-Type"), out)
		}
	}
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/targets", strings.NewReader("{not json"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 400 || !strings.Contains(errMessage(out), "JSON") {
		t.Errorf("broken JSON = %d %q", resp.StatusCode, errMessage(out))
	}
}

func TestInternalErrorsShowNoTechnicalDetails(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.st.Close() // every database call fails from now on
	resp, out := h.call("GET", "/api/v1/targets", nil)
	if resp.StatusCode != 500 && resp.StatusCode != 401 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	msg := strings.ToLower(errMessage(out))
	for _, bad := range []string{"sql", "closed", "database is", ".go", "goroutine"} {
		if strings.Contains(msg, bad) {
			t.Errorf("message leaks %q: %q", bad, msg)
		}
	}
	if msg == " " {
		t.Error("an error without a readable message")
	}
}

func TestHealthz(t *testing.T) {
	h := newHarness(t)
	resp, out := h.call("GET", "/healthz", nil)
	if resp.StatusCode != 200 || out["status"] != "ok" {
		t.Errorf("healthz = %d %v", resp.StatusCode, out)
	}
}

func TestSPAFallbackServesIndexForUnknownPages(t *testing.T) {
	h := newHarness(t)
	h.setup()
	req, _ := http.NewRequest("GET", h.srv.URL+"/targets/12", nil)
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "<title>spng</title>") {
		t.Errorf("= %d %q", resp.StatusCode, body)
	}
}

func TestSeriesDescribesTheProbeFromTheSettings(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("PUT", "/api/v1/settings/probe.icmp.count", map[string]any{"value": "7"})
	h.call("PUT", "/api/v1/settings/check.step_seconds", map[string]any{"value": "45"})
	id := seedRounds(t, h, "a.example.de", store.Round{At: time.Now().UTC().Add(-time.Minute), Sent: 7, RTTs: []float64{10}})
	resp, out := h.call("GET", "/api/v1/targets/"+itoa(id)+"/series", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("series = %d %v", resp.StatusCode, out)
	}
	probe, _ := out["probe"].(map[string]any)
	if probe["kind"] != "icmp" || probe["count"] != float64(7) || probe["stepSeconds"] != float64(45) {
		t.Errorf("probe = %v, want icmp with the count and step from the settings", probe)
	}
}
