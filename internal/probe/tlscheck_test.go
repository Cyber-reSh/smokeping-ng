package probe

import (
	"context"
	"crypto/tls"
	"net"
	"strings"
	"testing"
	"time"
)

func tlsOpts(port int, h TLSHandshake) Options {
	h.Port = port
	return Options{Count: 2, Timeout: 2 * time.Second, TLS: &h}
}

func TestTLSCheckShowsTheHandshakeAndTheEndOfTheCertificate(t *testing.T) {
	port := (&fakeLineServer{proto: "pop3", implicit: true}).start(t)
	res, err := NewTLS().Run(context.Background(), "127.0.0.1", tlsOpts(port, TLSHandshake{}))
	if err != nil || len(res.RTTs) != 2 || res.Note != "" {
		t.Fatalf("tls: %+v, %v", res, err)
	}
	for _, stage := range []string{StageConnect, StageTLS} {
		if _, ok := res.Stages[stage]; !ok {
			t.Errorf("stage %s missing in %v", stage, res.Stages)
		}
	}
	if res.CertExpires.IsZero() || res.CertExpires.Before(time.Now().Add(24*time.Hour)) {
		t.Errorf("the end of the certificate must be reported, got %v", res.CertExpires)
	}
}

func TestTLSCheckStartsTLSWithTheCommandOfTheProtocol(t *testing.T) {
	for proto, mode := range map[string]string{"pop3": StartTLSPOP3, "smtp": StartTLSSMTP, "ftp": StartTLSFTP} {
		t.Run(proto, func(t *testing.T) {
			srv := &fakeLineServer{proto: proto}
			port := srv.start(t)
			res, err := NewTLS().Run(context.Background(), "127.0.0.1", tlsOpts(port, TLSHandshake{StartTLS: mode}))
			if err != nil || len(res.RTTs) != 2 || res.Note != "" {
				t.Fatalf("%s: %+v, %v", proto, res, err)
			}
			for _, stage := range []string{StageGreeting, StageSetup, StageTLS} {
				if _, ok := res.Stages[stage]; !ok {
					t.Errorf("stage %s missing in %v", stage, res.Stages)
				}
			}
			for _, line := range srv.lines() {
				if strings.HasPrefix(strings.ToUpper(line), "USER") || strings.HasPrefix(strings.ToUpper(line), "PASS") || strings.HasPrefix(strings.ToUpper(line), "AUTH PLAIN") {
					t.Errorf("a TLS check never signs in, the server saw %q", line)
				}
			}
		})
	}
	imap := &fakeIMAP{starttls: true, caps: "IMAP4rev1", user: "u", pass: "p"}
	res, err := NewTLS().Run(context.Background(), "127.0.0.1", tlsOpts(imap.start(t), TLSHandshake{StartTLS: StartTLSIMAP}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("imap: %+v, %v", res, err)
	}
}

func TestTLSCheckSaysWhenTheServerRefusesStartTLS(t *testing.T) {
	imap := &fakeIMAP{starttls: true, noStartTLS: true, caps: "IMAP4rev1", user: "u", pass: "p"}
	o := tlsOpts(imap.start(t), TLSHandshake{StartTLS: StartTLSIMAP})
	o.Count = 1
	res, err := NewTLS().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "refused STARTTLS") {
		t.Fatalf("want a note about STARTTLS, got %+v, %v", res, err)
	}
}

func TestTLSCheckVerifiesTheCertificate(t *testing.T) {
	port := (&fakeLineServer{proto: "pop3", implicit: true}).start(t)
	o := tlsOpts(port, TLSHandshake{VerifyCertificate: true})
	o.Count = 1
	res, err := NewTLS().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "certificate") {
		t.Fatalf("a self-signed certificate must be lost with the reason, got %+v, %v", res, err)
	}
}

func TestTLSCheckMinimumVersion(t *testing.T) {
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{selfSignedCert(t, time.Now().Add(48*time.Hour))}, MaxVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) { _ = c.(*tls.Conn).Handshake(); c.Close() }(c)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	o := tlsOpts(port, TLSHandshake{MinVersion: "1.3"})
	o.Count = 1
	res, _ := NewTLS().Run(context.Background(), "127.0.0.1", o)
	if len(res.RTTs) != 0 || res.Note == "" {
		t.Errorf("a server that speaks only TLS 1.2 must fail a check that wants 1.3, got %+v", res)
	}
	o = tlsOpts(port, TLSHandshake{MinVersion: "1.2"})
	o.Count = 1
	if res, _ := NewTLS().Run(context.Background(), "127.0.0.1", o); len(res.RTTs) != 1 {
		t.Errorf("1.2 must pass, got %+v", res)
	}
}

func TestTLSCheckSetupIsChecked(t *testing.T) {
	for name, o := range map[string]Options{
		"nothing":  {Count: 1, Timeout: time.Second},
		"port":     {Count: 1, Timeout: time.Second, TLS: &TLSHandshake{}},
		"version":  {Count: 1, Timeout: time.Second, TLS: &TLSHandshake{Port: 443, MinVersion: "9"}},
		"protocol": {Count: 1, Timeout: time.Second, TLS: &TLSHandshake{Port: 443, StartTLS: "gopher"}},
	} {
		if _, err := NewTLS().Run(context.Background(), "127.0.0.1", o); err == nil {
			t.Errorf("%s: the check must not run", name)
		}
	}
}
