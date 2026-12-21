package probe

import (
	"context"
	"crypto/tls"
	"net"
	"strings"
	"testing"
	"time"
)

// pgTLSServer upgrades an accepted connection to TLS with a certificate made for the test, as a server does after it
// has agreed to a request for TLS. It returns nil when the handshake fails.
func pgTLSServer(t *testing.T, conn net.Conn) net.Conn {
	t.Helper()
	tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{selfSignedCert(t, time.Now().Add(48*time.Hour))}})
	if tc.Handshake() != nil {
		return nil
	}
	return tc
}

func TestTheDatabaseDirectoryAndTimeChecksStayInsideTheAllowedNetworks(t *testing.T) {
	guard, err := NetworkGuard([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	// Every check runs against a server on 127.0.0.1, which the guard does not allow; no server needs to listen.
	for name, run := range map[string]func() (Result, error){
		"redis": func() (Result, error) {
			o := redisOpts(6379, MailLogin{Depth: DepthReady})
			o.Guard = guard
			return NewRedis().Run(context.Background(), "127.0.0.1", o)
		},
		"postgres": func() (Result, error) {
			o := pgOpts(5432, MailLogin{Depth: DepthReady})
			o.Guard = guard
			return NewPostgres().Run(context.Background(), "127.0.0.1", o)
		},
		"mysql": func() (Result, error) {
			o := myOpts(3306, MailLogin{Depth: DepthReject})
			o.Guard = guard
			return NewMySQL().Run(context.Background(), "127.0.0.1", o)
		},
		"ldap": func() (Result, error) {
			o := ldapOpts(389, MailLogin{Depth: DepthReady})
			o.Guard = guard
			return NewLDAP().Run(context.Background(), "127.0.0.1", o)
		},
		"ntp": func() (Result, error) {
			o := ntpOpts(123)
			o.Guard = guard
			return NewNTP().Run(context.Background(), "127.0.0.1", o)
		},
	} {
		res, err := run()
		if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "outside the networks") {
			t.Errorf("%s: want a lost round that names the networks, got %+v, %v", name, res, err)
		}
	}
}
