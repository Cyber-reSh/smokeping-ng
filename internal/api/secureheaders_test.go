package api

import (
	"strings"
	"testing"
)

func TestEveryAnswerCarriesTheProtectiveHeaders(t *testing.T) {
	h := newHarnessWith(t, withAssets)
	for _, path := range []string{"/", "/setup", "/assets/app-1a2b.js", "/api/v1/status", "/healthz", "/api/v1/unknown"} {
		resp, _ := h.raw(path, nil)
		csp := resp.Header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'self'", "form-action 'self'", "img-src 'self' data:"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: Content-Security-Policy = %q, want it to hold %q", path, csp, want)
			}
		}
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", path, got)
		}
		if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options = %q", path, got)
		}
		if got := resp.Header.Get("Referrer-Policy"); got != "same-origin" {
			t.Errorf("%s: Referrer-Policy = %q", path, got)
		}
	}
}

func TestTheProtectiveHeadersFollowTheSettings(t *testing.T) {
	h := newHarnessWith(t, withAssets)
	h.setup()
	h.putSetting("server.content_security_policy", "default-src 'self' https://cdn.example")
	h.putSetting("server.frame_options", "SAMEORIGIN")
	h.putSetting("server.referrer_policy", "no-referrer")
	resp, _ := h.raw("/", nil)
	if got := resp.Header.Get("Content-Security-Policy"); got != "default-src 'self' https://cdn.example" {
		t.Errorf("Content-Security-Policy = %q", got)
	}
	if resp.Header.Get("X-Frame-Options") != "SAMEORIGIN" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("headers = %v", resp.Header)
	}
	h.putSetting("server.content_security_policy", "")
	h.putSetting("server.frame_options", "")
	h.putSetting("server.referrer_policy", "")
	resp, _ = h.raw("/", nil)
	for _, name := range []string{"Content-Security-Policy", "X-Frame-Options", "Referrer-Policy"} {
		if _, ok := resp.Header[name]; ok {
			t.Errorf("an empty setting must leave %s to the proxy, got %q", name, resp.Header.Get(name))
		}
	}
}

func TestAPolicyWithALineBreakIsRefused(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, body := h.call("PUT", "/api/v1/settings/server.content_security_policy", map[string]any{"value": "default-src 'self'\r\nX-Evil: 1"})
	if resp.StatusCode != 422 {
		t.Fatalf("status = %d %v, want 422", resp.StatusCode, body)
	}
}
