package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/config"
)

// A client that sends or reads slowly, or keeps an idle connection, must not hold it for ever.
func TestTheHTTPServerLimitsSlowClients(t *testing.T) {
	for _, c := range []struct {
		set                            map[string]string
		header, read, write, idleAfter time.Duration
	}{
		{nil, 10 * time.Second, 60 * time.Second, 300 * time.Second, 120 * time.Second},
		{map[string]string{
			"server.read_header_timeout_seconds": "3", "server.read_timeout_seconds": "7",
			"server.write_timeout_seconds": "11", "server.idle_timeout_seconds": "13",
		}, 3 * time.Second, 7 * time.Second, 11 * time.Second, 13 * time.Second},
	} {
		vals, err := config.Load("", func(string) string { return "" }, c.set)
		if err != nil {
			t.Fatal(err)
		}
		srv := newHTTPServer(http.NotFoundHandler(), vals)
		if srv.ReadHeaderTimeout != c.header || srv.ReadTimeout != c.read || srv.WriteTimeout != c.write || srv.IdleTimeout != c.idleAfter {
			t.Errorf("settings %v: timeouts %s, %s, %s, %s; want %s, %s, %s, %s", c.set,
				srv.ReadHeaderTimeout, srv.ReadTimeout, srv.WriteTimeout, srv.IdleTimeout, c.header, c.read, c.write, c.idleAfter)
		}
	}
}
