package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/store"
)

// sampleRRD is a file RRDtool wrote with the sources of SmokePing; its rounds start at 2025-12-06 06:10 UTC.
func sampleRRD(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../rrd/testdata/smokeping-sample.rrd")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// upload sends an RRD file the way the web page does.
func (h *harness) upload(target int64, file string, body []byte) (*http.Response, map[string]any) {
	h.t.Helper()
	q := url.Values{"file": {file}}
	if target > 0 {
		q.Set("target", itoa(target))
	}
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/imports/rrd?"+q.Encode(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		h.t.Fatalf("answer %q: %v", raw, err)
	}
	return resp, out
}

func (h *harness) putSetting(key, value string) {
	h.t.Helper()
	if resp, out := h.call("PUT", "/api/v1/settings/"+key, map[string]string{"value": value}); resp.StatusCode != 200 {
		h.t.Fatalf("setting %s=%s: %d %v", key, value, resp.StatusCode, out)
	}
}

func levelsOf(out map[string]any) map[int64]map[string]any {
	res := map[int64]map[string]any{}
	for _, l := range out["levels"].([]any) {
		m := l.(map[string]any)
		res[num(m["bucketSeconds"])] = m
	}
	return res
}

func TestRRDImportNeedsSignInAndTheRightContentType(t *testing.T) {
	h := newHarness(t)
	h.setup()
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/imports/rrd?target=1", strings.NewReader("data"))
	req.Header.Set("Content-Type", "text/plain")
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 415 {
		t.Errorf("a body of another type than JSON or an octet stream: %d, want 415", resp.StatusCode)
	}
	h.client.Jar = nil
	for _, p := range []string{"/api/v1/imports/rrd?target=1", "/api/v1/imports/rrd/match"} {
		req, _ := http.NewRequest("POST", h.srv.URL+p, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		resp, err := h.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("%s without sign-in: %d, want 401", p, resp.StatusCode)
		}
	}
}

func TestRRDMatchFindsHostsByPath(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, f := h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": "Berlin Office"})
	folder := num(f["target"].(map[string]any)["id"])
	_, r := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "name": "Router 1", "address": "10.0.0.1", "parentId": folder})
	router := num(r["target"].(map[string]any)["id"])

	resp, out := h.call("POST", "/api/v1/imports/rrd/match", map[string]any{"paths": []string{"Berlin_Office/Router_1.rrd", "Berlin_Office/Gone.rrd"}})
	if resp.StatusCode != 200 {
		t.Fatalf("match: %d %v", resp.StatusCode, out)
	}
	ms := out["matches"].([]any)
	first, second := ms[0].(map[string]any), ms[1].(map[string]any)
	if num(first["targetId"]) != router || first["hostPath"] != "Berlin Office / Router 1" {
		t.Errorf("first = %v", first)
	}
	if num(second["targetId"]) != 0 {
		t.Errorf("second = %v, want no host", second)
	}

	if resp, out := h.call("POST", "/api/v1/imports/rrd/match", map[string]any{"paths": []string{}}); resp.StatusCode != 422 || !strings.Contains(errMessage(out), "Choose the folder") {
		t.Errorf("empty list: %d %s", resp.StatusCode, errMessage(out))
	}
	h.putSetting("import.max_entries", "1")
	if resp, out := h.call("POST", "/api/v1/imports/rrd/match", map[string]any{"paths": []string{"a.rrd", "b.rrd"}}); resp.StatusCode != 422 || !strings.Contains(errMessage(out), "at most 1") {
		t.Errorf("too many files: %d %s", resp.StatusCode, errMessage(out))
	}
}

func TestRRDImportStoresLevelsAndRunsTwiceWithoutChange(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.putSetting("retention.rollups", "300:3650,3600:3650") // the sample is older than the 90 days of the default
	id := seedRounds(t, h, "a.example.de")

	resp, out := h.upload(id, "Customers/a.rrd", sampleRRD(t))
	if resp.StatusCode != 200 {
		t.Fatalf("upload: %d %v", resp.StatusCode, out)
	}
	if num(out["pings"]) != 5 || out["ownSince"] != nil {
		t.Errorf("answer = %v", out)
	}
	levels := levelsOf(out)
	fine, coarse := levels[300], levels[1800]
	if fine == nil || coarse == nil {
		t.Fatalf("levels = %v", levels)
	}
	if num(fine["found"]) != 23 || num(fine["added"]) != 23 {
		t.Errorf("fine level = %v, want 23 found and 23 added", fine)
	}
	from, _ := time.Parse(time.RFC3339, fine["from"].(string))
	if from.Unix() != 1765000200+300*16 {
		t.Errorf("fine level starts at %v", from)
	}

	// The graph reads the imported data like its own: over the range of the fine level it shows that level.
	_, series := h.call("GET", "/api/v1/targets/"+itoa(id)+"/series?from="+fine["from"].(string)+"&to=2025-12-07T00:00:00Z&max_points=500", nil)
	points := series["points"].([]any)
	if len(points) != 23 || num(series["bucketSeconds"]) != 300 {
		t.Errorf("series: %d points of %v seconds, want 23 of 300", len(points), series["bucketSeconds"])
	}

	// Running it again changes nothing.
	_, again := h.upload(id, "Customers/a.rrd", sampleRRD(t))
	if a := levelsOf(again)[300]; num(a["added"]) != 0 || num(a["found"]) != 23 {
		t.Errorf("second run = %v, want nothing added", a)
	}
}

func TestRRDImportStopsBeforeOwnMeasurements(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.putSetting("retention.rollups", "300:3650")
	// The host was measured by Smokeping-ng from round 30 of the file on.
	own := time.Unix(1765000200+300*30, 0).UTC()
	id := seedRounds(t, h, "a.example.de", store.Round{At: own, Sent: 3, RTTs: []float64{10, 11, 12}})
	_, out := h.upload(id, "a.rrd", sampleRRD(t))
	fine := levelsOf(out)[300]
	if num(fine["found"]) != 23 || num(fine["added"]) != 14 { // rounds 16 to 29 end before the own data
		t.Errorf("fine level = %v", fine)
	}
	to, _ := time.Parse(time.RFC3339, fine["to"].(string))
	if to.After(own) {
		t.Errorf("the import reaches until %v, past the first own round at %v", to, own)
	}
	if out["ownSince"] == nil {
		t.Error("the answer should say since when Smokeping-ng measures the host itself")
	}
}

func TestRRDImportRefusesWithReadableMessages(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.putSetting("retention.rollups", "300:3650")
	id := seedRounds(t, h, "a.example.de")
	_, folder := h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": "F"})
	folderID := num(folder["target"].(map[string]any)["id"])

	cases := []struct {
		name   string
		target int64
		body   []byte
		status int
		text   string
	}{
		{"no host chosen", 0, sampleRRD(t), 422, "which host"},
		{"unknown host", 9999, sampleRRD(t), 404, "does not exist"},
		{"folder as host", folderID, sampleRRD(t), 409, "is a folder"},
		{"not an RRD file", id, []byte(strings.Repeat("text ", 30)), 422, "RRDtool file"},
		{"cut off", id, sampleRRD(t)[:5000], 422, "Copy it again"},
	}
	for _, c := range cases {
		resp, out := h.upload(c.target, "x/y.rrd", c.body)
		msg := errMessage(out)
		if resp.StatusCode != c.status || !strings.Contains(msg, c.text) {
			t.Errorf("%s: %d %q, want %d with %q", c.name, resp.StatusCode, msg, c.status, c.text)
		}
	}
	// The message names the file.
	if _, out := h.upload(id, "Customers/y.rrd", []byte(strings.Repeat("text ", 30))); !strings.Contains(errMessage(out), "Customers/y.rrd") {
		t.Errorf("the message should name the file: %s", errMessage(out))
	}
}

func TestRRDImportSizeLimitAndNamesAreSettings(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.putSetting("retention.rollups", "300:3650")
	id := seedRounds(t, h, "a.example.de")

	// The smallest allowed limit of 1 MB refuses a body of 2 MB and names the setting.
	h.putSetting("import.rrd_max_file_mb", "1")
	resp, out := h.upload(id, "big.rrd", make([]byte, 2<<20))
	if resp.StatusCode != 413 || !strings.Contains(errMessage(out), "import.rrd_max_file_mb") || !strings.Contains(errMessage(out), "1 MB") {
		t.Errorf("too large: %d %s", resp.StatusCode, errMessage(out))
	}
	if resp, _ := h.upload(id, "ok.rrd", sampleRRD(t)); resp.StatusCode != 200 {
		t.Errorf("the sample is far below 1 MB: %d", resp.StatusCode)
	}

	h.putSetting("import.rrd_ping_prefix", "echo")
	resp, out = h.upload(id, "a.rrd", sampleRRD(t))
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "import.rrd_ping_prefix") {
		t.Errorf("another prefix: %d %s", resp.StatusCode, errMessage(out))
	}
	if resp, out := h.call("PUT", "/api/v1/settings/import.rrd_ping_prefix", map[string]string{"value": "ping 1"}); resp.StatusCode != 422 || !strings.Contains(errMessage(out), "1 to 19") {
		t.Errorf("a prefix with a space: %d %s", resp.StatusCode, errMessage(out))
	}
	h.putSetting("import.rrd_ping_prefix", "ping")
	h.putSetting("import.rrd_function", "MAX")
	_, out = h.upload(id, "a.rrd", sampleRRD(t))
	if levels := levelsOf(out); levels[300] != nil || levels[1800] == nil {
		t.Errorf("MAX archives exist only for 6 rounds: %v", levels)
	}
}

func TestConsolidationKeepsImportedBuckets(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.putSetting("retention.rollups", "300:3650")
	id := seedRounds(t, h, "a.example.de")
	_, out := h.upload(id, "a.rrd", sampleRRD(t))
	if num(levelsOf(out)[300]["added"]) != 23 {
		t.Fatalf("import: %v", out)
	}
	// The housekeeping runs with the retention of the levels and must not take imported buckets for its own.
	levels, _ := store.ParseLevels([]string{"300:3650"})
	if err := h.st.Consolidate(context.Background(), time.Now(), levels, 14, time.Hour); err != nil {
		t.Fatal(err)
	}
	from := levelsOf(out)[300]["from"].(string)
	_, series := h.call("GET", "/api/v1/targets/"+itoa(id)+"/series?from="+from+"&to=2025-12-07T00:00:00Z&max_points=500", nil)
	if n := len(series["points"].([]any)); n != 23 {
		t.Errorf("after the housekeeping %d points remain, want 23", n)
	}
}
