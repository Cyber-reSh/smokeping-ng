package probe

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

// A check over HTTPS must not send its headers and body on over plain HTTP, and a redirect to another port of the
// same host leads to another service.
func TestHTTPCredentialsStayBehindWhenTheRedirectLeavesTheOrigin(t *testing.T) {
	var header, body atomic.Value
	record := func(w http.ResponseWriter, r *http.Request) {
		got, _ := io.ReadAll(r.Body)
		header.Store(r.Header.Get("X-Api-Key"))
		body.Store(string(got))
	}
	plain := httptest.NewServer(http.HandlerFunc(record))
	defer plain.Close()

	check := func(t *testing.T, srv *httptest.Server) {
		t.Helper()
		header.Store("not reached")
		body.Store("not reached")
		host, o := target(t, srv, func(r *HTTPRequest) {
			r.Method, r.Body, r.Headers = http.MethodPost, "password=synthetic", []string{"X-Api-Key: synthetic"}
			r.VerifyCertificate = false
			r.Scheme = "http"
			if u, _ := url.Parse(srv.URL); u.Scheme == "https" {
				r.Scheme = "https"
			}
		})
		if res := run(t, host, o); len(res.RTTs) != 1 {
			t.Fatalf("result = %+v, want the redirect followed", res)
		}
		if header.Load() != "" || body.Load() != "" {
			t.Errorf("header %q and body %q arrived, want neither", header.Load(), body.Load())
		}
	}

	t.Run("from HTTPS to HTTP", func(t *testing.T) {
		secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, plain.URL+"/", http.StatusTemporaryRedirect)
		}))
		defer secure.Close()
		check(t, secure)
	})
	t.Run("to another port", func(t *testing.T) {
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, plain.URL+"/", http.StatusTemporaryRedirect)
		}))
		defer first.Close()
		check(t, first)
	})
}

func TestSameOriginOrUpgrade(t *testing.T) {
	for _, c := range []struct {
		from, to string
		keep     bool
	}{
		{"https://host.example/a", "https://host.example/b", true},
		{"https://host.example/a", "https://HOST.example:443/b", true},
		{"http://host.example/a", "http://host.example:80/b", true},
		{"http://host.example/a", "https://host.example/b", true},
		{"http://host.example:80/a", "https://host.example:443/b", true},
		{"https://host.example/a", "http://host.example/b", false},
		{"https://host.example/a", "https://host.example:8443/b", false},
		{"http://host.example:8080/a", "https://host.example/b", false},
		{"http://host.example/a", "https://host.example:8443/b", false},
		{"https://host.example/a", "https://other.example/b", false},
	} {
		from, _ := url.Parse(c.from)
		to, _ := url.Parse(c.to)
		if got := keepsCredentials(from, to); got != c.keep {
			t.Errorf("%s to %s: keep = %v, want %v", c.from, c.to, got, c.keep)
		}
	}
}
