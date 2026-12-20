package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/brightcolor/spng/internal/config"
)

func defaultProxies(t *testing.T) []string {
	t.Helper()
	s, ok := config.Lookup("server.trusted_proxies")
	if !ok {
		t.Fatal("server.trusted_proxies is no setting")
	}
	return strings.Split(s.Default, ", ")
}

// A neighbour in the own network is no proxy: without configuration its header must not decide under which
// address its failed sign-ins count.
func TestByDefaultOnlyAProxyOnTheSameMachineIsBelieved(t *testing.T) {
	trusted := defaultProxies(t)
	for remote, want := range map[string]string{
		"192.168.1.50:4000": "192.168.1.50",
		"10.0.0.5:4000":     "10.0.0.5",
		"172.18.0.1:4000":   "172.18.0.1",
		"[fd00::5]:4000":    "fd00::5",
		"127.0.0.1:4000":    "203.0.113.9",
		"[::1]:4000":        "203.0.113.9",
	} {
		r := &http.Request{RemoteAddr: remote, Header: http.Header{}}
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		if got := clientAddress(r, trusted); got != netip.MustParseAddr(want) {
			t.Errorf("request from %s: client %s, want %s", remote, got, want)
		}
	}
}

// A proxy in another container or on another machine has to be entered. The log says so, once.
func TestAnIgnoredProxyHeaderIsSaidOnce(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)

	s := &server{}
	forwarded := func(remote string) *http.Request {
		r := &http.Request{RemoteAddr: remote, Header: http.Header{}}
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		return r
	}
	s.noteIgnoredProxy(forwarded("127.0.0.1:4000"), defaultProxies(t))
	s.noteIgnoredProxy(&http.Request{RemoteAddr: "172.18.0.2:4000", Header: http.Header{}}, defaultProxies(t))
	if log.Len() != 0 {
		t.Fatalf("log = %q, want nothing for a trusted proxy and for a request without the header", log.String())
	}
	s.noteIgnoredProxy(forwarded("172.18.0.2:4000"), defaultProxies(t))
	s.noteIgnoredProxy(forwarded("172.18.0.3:4000"), defaultProxies(t))
	if got := log.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "172.18.0.2") || !strings.Contains(got, "server.trusted_proxies") {
		t.Errorf("log = %q, want one line that names the sender and the setting", got)
	}
}
