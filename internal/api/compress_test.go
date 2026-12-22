package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/brightcolor/spng/internal/store"
)

// raw sends a GET without the transparent decompression of the Go client.
func (h *harness) raw(path string, header map[string]string) (*http.Response, []byte) {
	h.t.Helper()
	req, err := http.NewRequest("GET", h.srv.URL+path, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "identity")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatal(err)
	}
	return resp, body
}

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

var bigScript = strings.Repeat("console.log('smoke');\n", 500)

func withAssets(d *Deps) {
	d.Web = fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><title>spng</title>")},
		"assets/app-1a2b.js":   {Data: []byte(bigScript)},
		"assets/f-1a2b.woff2":  {Data: []byte("wOF2" + strings.Repeat("font", 1000))},
		"assets/deeper/x-1.js": {Data: []byte("x")},
	}
}

func TestAssetsAreCompressedAndKeptByTheBrowser(t *testing.T) {
	h := newHarnessWith(t, withAssets)
	resp, body := h.raw("/assets/app-1a2b.js", map[string]string{"Accept-Encoding": "br, gzip"})
	if resp.Header.Get("Content-Encoding") != "gzip" || gunzip(t, body) != bigScript || len(body) >= len(bigScript)/2 {
		t.Errorf("%d bytes with encoding %q for %d", len(body), resp.Header.Get("Content-Encoding"), len(bigScript))
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") || !strings.Contains(cc, "max-age=31536000") {
		t.Errorf("Cache-Control = %q, want a year", cc)
	}
	if !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") {
		t.Errorf("headers = %v", resp.Header)
	}
	resp, body = h.raw("/assets/app-1a2b.js", nil)
	if resp.Header.Get("Content-Encoding") != "" || string(body) != bigScript {
		t.Errorf("a client without gzip gets %q", resp.Header.Get("Content-Encoding"))
	}
	resp, _ = h.raw("/assets/app-1a2b.js", map[string]string{"Accept-Encoding": "gzip;q=0"})
	if resp.Header.Get("Content-Encoding") != "" {
		t.Error("gzip;q=0 refuses gzip")
	}
	resp, _ = h.raw("/assets/f-1a2b.woff2", map[string]string{"Accept-Encoding": "gzip"})
	if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Cache-Control") == "" {
		t.Errorf("a font is compressed already: %v", resp.Header)
	}
}

func TestMissingAssetsAndFoldersAreNotKept(t *testing.T) {
	h := newHarnessWith(t, withAssets)
	for _, path := range []string{"/assets/app-old.js", "/assets/", "/assets/deeper/", "/assets/deeper"} {
		resp, _ := h.raw(path, nil)
		if resp.StatusCode != http.StatusNotFound || strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
			t.Errorf("%s = %d %q, want 404 that no browser keeps", path, resp.StatusCode, resp.Header.Get("Cache-Control"))
		}
	}
}

func TestLongAnswersOfTheAPIAreCompressed(t *testing.T) {
	h := newHarness(t)
	h.setup()
	gz := map[string]string{"Accept-Encoding": "gzip"}
	resp, body := h.raw("/api/v1/settings", gz)
	if resp.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(gunzip(t, body), "check.step_seconds") {
		t.Errorf("settings come with encoding %q", resp.Header.Get("Content-Encoding"))
	}
	if resp, _ = h.raw("/api/v1/status", gz); resp.Header.Get("Content-Encoding") != "" {
		t.Error("a short answer grows by compression")
	}
	h.putSetting("server.compress_min_bytes", "0")
	if resp, _ = h.raw("/api/v1/settings", gz); resp.Header.Get("Content-Encoding") != "" {
		t.Error("0 switches the compression off")
	}
}

func TestSeriesValuesAreRounded(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id, check := h.host("Router")
	at := time.Now().Add(-time.Minute)
	if err := h.st.AppendRounds(t.Context(), []store.Round{{CheckID: check, At: at, Sent: 3, RTTs: []float64{1.23456789, 2.3456789}}}); err != nil {
		t.Fatal(err)
	}
	_, body := h.raw("/api/v1/targets/"+itoa(id)+"/series", nil)
	for _, want := range []string{`"ranks":[1.235,2.346]`, `"median":1.79`, `"loss":0.33333,`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("answer lacks %s: %s", want, body)
		}
	}
}

func TestAssetsComeAsBrotliWhenTheBuildMadeIt(t *testing.T) {
	h := newHarnessWith(t, func(d *Deps) {
		withAssets(d)
		d.Web.(fstest.MapFS)["assets/app-1a2b.js.br"] = &fstest.MapFile{Data: []byte("made by the build")}
		d.Web.(fstest.MapFS)["assets/plain-1a2b.js"] = &fstest.MapFile{Data: []byte(bigScript)}
	})
	for _, tc := range []struct{ path, accept, want string }{
		{"/assets/app-1a2b.js", "gzip, deflate, br, zstd", "br"},
		{"/assets/app-1a2b.js", "br", "br"},
		{"/assets/app-1a2b.js", "gzip", "gzip"},
		{"/assets/app-1a2b.js", "br;q=0, gzip", "gzip"},
		{"/assets/app-1a2b.js", "br;q=0.5, gzip;q=0.9", "gzip"},
		{"/assets/plain-1a2b.js", "br, gzip", "gzip"}, // a build without brotli files
		{"/assets/plain-1a2b.js", "br", ""},
	} {
		resp, body := h.raw(tc.path, map[string]string{"Accept-Encoding": tc.accept})
		if got := resp.Header.Get("Content-Encoding"); got != tc.want {
			t.Errorf("%s with %q came as %q, want %q", tc.path, tc.accept, got, tc.want)
		}
		if tc.want == "br" && string(body) != "made by the build" {
			t.Errorf("body = %q, want the file of the build", body)
		}
		if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") || !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
			t.Errorf("%s with %q: headers = %v", tc.path, tc.accept, resp.Header)
		}
	}
	h.setup()
	h.putSetting("server.compress_min_bytes", "0")
	if resp, _ := h.raw("/assets/app-1a2b.js", map[string]string{"Accept-Encoding": "br"}); resp.Header.Get("Content-Encoding") != "" {
		t.Error("0 switches brotli off too")
	}
}
