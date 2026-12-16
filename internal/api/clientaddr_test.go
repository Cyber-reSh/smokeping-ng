package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientAddressTrustsOnlyTheConfiguredProxies(t *testing.T) {
	for _, tc := range []struct {
		name, remote, forwarded string
		trusted                 []string
		want                    string
	}{
		{"no proxy", "198.51.100.7:4000", "", []string{"10.0.0.0/8"}, "198.51.100.7"},
		{"trusted proxy", "10.0.0.5:4000", "198.51.100.7", []string{"10.0.0.0/8"}, "198.51.100.7"},
		{"chain of trusted proxies", "10.0.0.5:4000", "203.0.113.9, 198.51.100.7, 10.0.0.9", []string{"10.0.0.0/8"}, "198.51.100.7"},
		{"untrusted sender ignores the header", "198.51.100.7:4000", "203.0.113.9", []string{"10.0.0.0/8"}, "198.51.100.7"},
		{"empty list trusts nobody", "10.0.0.5:4000", "198.51.100.7", nil, "10.0.0.5"},
		{"other list", "192.168.1.2:4000", "198.51.100.7", []string{"192.168.0.0/16"}, "198.51.100.7"},
		{"garbage in the header", "10.0.0.5:4000", "not-an-ip", []string{"10.0.0.0/8"}, "10.0.0.5"},
		{"IPv6 proxy", "[fd00::1]:4000", "2001:db8::7", []string{"fc00::/7"}, "2001:db8::7"},
	} {
		r := httptest.NewRequest("POST", "/api/v1/session", nil)
		r.RemoteAddr = tc.remote
		if tc.forwarded != "" {
			r.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		if got := clientAddress(r, tc.trusted); got != netip.MustParseAddr(tc.want) {
			t.Errorf("%s: client = %v, want %s", tc.name, got, tc.want)
		}
	}
}

func (h *harness) loginFrom(address, password string) (*http.Response, map[string]any) {
	h.t.Helper()
	b, _ := json.Marshal(map[string]string{"username": "admin", "password": password})
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/session", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", address)
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestTooManyFailedSignInsFromOneAddressArePaused(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.putSetting("auth.max_failures_per_address", "2")
	h.putSetting("auth.max_failed_logins", "50")
	h.call("DELETE", "/api/v1/session", nil)
	for i := 0; i < 2; i++ {
		if resp, _ := h.loginFrom("198.51.100.7", "wrong password!!"); resp.StatusCode != 401 {
			t.Fatalf("attempt %d = %d, want 401", i+1, resp.StatusCode)
		}
	}
	resp, out := h.loginFrom("198.51.100.7", "correct horse battery")
	if resp.StatusCode != 429 || out["error"] == nil {
		t.Fatalf("third attempt = %d %v, want 429 with a reason", resp.StatusCode, out)
	}
	if resp, out := h.loginFrom("198.51.100.8", "correct horse battery"); resp.StatusCode != 200 {
		t.Errorf("another address = %d %v, want 200: the pause must not lock out the administrator", resp.StatusCode, out)
	}
}
