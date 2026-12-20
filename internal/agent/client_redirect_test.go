package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/agenthub"
)

// The token of the agent must not follow a redirect that leaves the configured server, above all not one from
// HTTPS to plain HTTP.
func TestTheTokenDoesNotFollowARedirectAway(t *testing.T) {
	var got atomic.Value
	got.Store("")
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer secure.Close()

	c := NewClient(Config{Server: secure.URL, Token: "synthetic-token"}, "1.0.0", 5*time.Second)
	c.http.Transport = secure.Client().Transport

	calls := map[string]func() error{
		"jobs":  func() error { _, err := c.Jobs(context.Background()); return err },
		"push":  func() error { _, err := c.Push(context.Background(), agenthub.Batch{}); return err },
		"trace": func() error { return c.Trace(context.Background(), agenthub.TraceResult{}) },
	}
	for name, call := range calls {
		err := call()
		if err == nil || !strings.Contains(err.Error(), "redirect") || !strings.Contains(err.Error(), plain.URL) {
			t.Errorf("%s: error = %v, want a refused redirect that names the address", name, err)
		}
		if got.Load() != "" {
			t.Fatalf("%s: the token reached the plain server: %q", name, got.Load())
		}
	}
}

func TestARedirectInsideTheServerIsFollowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/moved/") {
			http.Redirect(w, r, "/moved"+r.URL.Path, http.StatusTemporaryRedirect)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := NewClient(Config{Server: srv.URL, Token: "t"}, "1.0.0", 5*time.Second)
	if _, err := c.Jobs(context.Background()); err != nil {
		t.Errorf("a redirect within the same server must work: %v", err)
	}
}
