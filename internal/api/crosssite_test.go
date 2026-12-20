package api

import (
	"io"
	"net/http"
	"testing"
)

// A form on a neighbouring subdomain can post without a body, and the session cookie goes along. Every request
// that changes something therefore has to carry a content type that a form cannot send.
func TestAPostWithoutABodyNeedsTheJSONContentType(t *testing.T) {
	h := newAgentHarness(t)
	old, path, _ := h.agentWithCheck()
	post := func(contentType string) int {
		req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/paths/"+itoa(path)+"/token", nil)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := h.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data"} {
		if got := post(contentType); got != http.StatusUnsupportedMediaType {
			t.Errorf("content type %q: status %d, want 415", contentType, got)
		}
	}
	if resp, _ := h.agentCall("GET", "/api/v1/agent/jobs", old, nil); resp.StatusCode != 200 {
		t.Errorf("a refused request replaced the token: status %d", resp.StatusCode)
	}
	if got := post("application/json"); got != http.StatusOK {
		t.Errorf("as JSON: status %d, want 200", got)
	}
}
