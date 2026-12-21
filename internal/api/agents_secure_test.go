package api

import (
	"context"
	"crypto/tls"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/brightcolor/spng/internal/settings"
	"github.com/brightcolor/spng/internal/store"
)

func TestARequestCountsAsSecureThroughTLSOrATrustedProxyOnly(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	mgr, err := settings.New(context.Background(), st, "", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Set(context.Background(), "server.trusted_proxies", "10.0.0.0/8"); err != nil {
		t.Fatal(err)
	}
	s := &server{Deps: Deps{Settings: mgr}}
	for _, tc := range []struct {
		name, remote, proto string
		tls                 bool
		want                bool
	}{
		{"TLS ended here", "198.51.100.7:4000", "", true, true},
		{"trusted proxy says https", "10.0.0.5:4000", "https", false, true},
		{"trusted proxy says https in capitals", "10.0.0.5:4000", " HTTPS ", false, true},
		{"trusted proxy says http", "10.0.0.5:4000", "http", false, false},
		{"trusted proxy says nothing", "10.0.0.5:4000", "", false, false},
		{"untrusted sender claims https", "198.51.100.7:4000", "https", false, false},
		{"plain request", "198.51.100.7:4000", "", false, false},
	} {
		r := httptest.NewRequest("GET", "/api/v1/agent/jobs", nil)
		r.RemoteAddr = tc.remote
		if tc.proto != "" {
			r.Header.Set("X-Forwarded-Proto", tc.proto)
		}
		if tc.tls {
			r.TLS = &tls.ConnectionState{}
		}
		if got := s.secureRequest(r); got != tc.want {
			t.Errorf("%s: secure = %v, want %v", tc.name, got, tc.want)
		}
	}
}
