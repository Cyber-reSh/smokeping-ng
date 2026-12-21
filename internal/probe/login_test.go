package probe

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeLineServer is a small server for the sign-in checks that talk in lines: POP3, SMTP and FTP. serve is the
// protocol; the server records every line a client sent.
type fakeLineServer struct {
	proto    string // "pop3", "smtp" or "ftp"
	implicit bool   // TLS from the first byte
	plain    bool   // never offers TLS
	user     string
	pass     string
	open     bool // accepts every credential, to show how a check notices a server that does not refuse
	mu       sync.Mutex
	seen     []string
	conns    int
}

func (f *fakeLineServer) lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.seen...)
}

func (f *fakeLineServer) connections() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.conns
}

func (f *fakeLineServer) start(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cfg := &tls.Config{Certificates: []tls.Certificate{selfSignedCert(t, time.Now().Add(48*time.Hour))}}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns++
			f.mu.Unlock()
			go f.serve(conn, cfg)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func (f *fakeLineServer) serve(raw net.Conn, cfg *tls.Config) {
	defer raw.Close()
	var conn net.Conn = raw
	if f.implicit {
		tc := tls.Server(raw, cfg)
		if tc.Handshake() != nil {
			return
		}
		conn = tc
	}
	r := bufio.NewReader(conn)
	say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
	switch f.proto {
	case "pop3":
		say("+OK POP3 ready")
	case "smtp":
		say("220 mail.example.org ESMTP")
	case "ftp":
		say("220-Welcome")
		say("220 ready")
	}
	var pendingUser string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		f.mu.Lock()
		f.seen = append(f.seen, line)
		f.mu.Unlock()
		verb, args, _ := strings.Cut(line, " ")
		verb = strings.ToUpper(verb)
		upgrade := func() bool {
			tc := tls.Server(conn, cfg)
			if tc.Handshake() != nil {
				return false
			}
			conn, r = tc, bufio.NewReader(tc)
			return true
		}
		ok := func(user, pass string) bool { return f.open || (user == f.user && pass == f.pass) }
		switch f.proto + " " + verb {
		case "pop3 STLS":
			if f.plain {
				say("-ERR no TLS here")
				continue
			}
			say("+OK go ahead")
			if !upgrade() {
				return
			}
		case "pop3 USER":
			pendingUser = args
			if !f.open && args != f.user {
				say("-ERR [AUTH] no such user")
				continue
			}
			say("+OK")
		case "pop3 PASS":
			if ok(pendingUser, args) {
				say("+OK welcome")
			} else {
				say("-ERR [AUTH] wrong password")
			}
		case "pop3 STAT":
			say("+OK 3 120")
		case "pop3 QUIT", "smtp QUIT", "ftp QUIT":
			return

		case "smtp EHLO":
			say("250-mail.example.org")
			if !f.plain && !f.implicit && !tlsActive(conn) {
				say("250-STARTTLS")
			}
			if f.implicit || tlsActive(conn) || f.plain {
				say("250-AUTH PLAIN LOGIN")
			}
			say("250 SIZE 1000")
		case "smtp STARTTLS":
			say("220 go ahead")
			if !upgrade() {
				return
			}
		case "smtp AUTH":
			mech, ir, _ := strings.Cut(args, " ")
			if strings.EqualFold(mech, "LOGIN") {
				say("334 VXNlcm5hbWU6")
				u, _ := r.ReadString('\n')
				say("334 UGFzc3dvcmQ6")
				p, _ := r.ReadString('\n')
				du, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(u))
				dp, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(p))
				if ok(string(du), string(dp)) {
					say("235 2.7.0 accepted")
				} else {
					say("535 5.7.8 credentials invalid")
				}
				continue
			}
			plain, _ := base64.StdEncoding.DecodeString(ir)
			parts := strings.Split(string(plain), "\x00")
			if len(parts) == 3 && ok(parts[1], parts[2]) {
				say("235 2.7.0 accepted")
			} else {
				say("535 5.7.8 credentials invalid")
			}

		case "ftp AUTH":
			if f.plain {
				say("502 no TLS")
				continue
			}
			say("234 AUTH TLS ok")
			if !upgrade() {
				return
			}
		case "ftp USER":
			pendingUser = args
			say("331 password please")
		case "ftp PASS":
			if ok(pendingUser, args) {
				say("230 logged in")
			} else {
				say("530 Login incorrect")
			}
		case "ftp PWD":
			say(`257 "/" is the current folder`)
		default:
			say("500 unknown command")
		}
	}
}

func tlsActive(c net.Conn) bool { _, ok := c.(*tls.Conn); return ok }

func lineOpts(port int, m MailLogin) Options {
	m.Port = port
	if m.TLS == "" {
		m.TLS = TLSImplicit
	}
	return Options{Count: 2, Timeout: 2 * time.Second, Mail: &m}
}

type loginKind struct {
	name  string
	probe func(func() time.Time) Probe
}

var loginKinds = []loginKind{
	{"pop3", func(now func() time.Time) Probe { return newPOP3(now) }},
	{"smtp", func(now func() time.Time) Probe { return newSMTP(now) }},
	{"ftp", func(now func() time.Time) Probe { return newFTP(now) }},
}

func TestLineProtocolsSignInWithImplicitTLSAndStartTLS(t *testing.T) {
	for _, k := range loginKinds {
		for _, mode := range []string{TLSImplicit, TLSStart} {
			t.Run(k.name+" "+mode, func(t *testing.T) {
				f := &fakeLineServer{proto: k.name, implicit: mode == TLSImplicit, user: "probe", pass: "s3cret"}
				o := lineOpts(f.start(t), MailLogin{TLS: mode, Username: "probe", Password: "s3cret"})
				res, err := k.probe(time.Now).Run(context.Background(), "127.0.0.1", o)
				if err != nil {
					t.Fatal(err)
				}
				if res.Sent != 2 || len(res.RTTs) != 2 || res.Note != "" {
					t.Fatalf("result = %+v, want 2 sign-ins", res)
				}
				if res.CertExpires.IsZero() {
					t.Error("the end of the certificate is missing")
				}
				for _, stage := range []string{StageTLS, StageGreeting, StageLogin} {
					if _, ok := res.Stages[stage]; !ok {
						t.Errorf("stages = %v, want %q", res.Stages, stage)
					}
				}
			})
		}
	}
}

func TestLineProtocolsRefuseAWrongPasswordAndPause(t *testing.T) {
	for _, k := range loginKinds {
		t.Run(k.name, func(t *testing.T) {
			f := &fakeLineServer{proto: k.name, implicit: true, user: "probe", pass: "right"}
			o := lineOpts(f.start(t), MailLogin{Username: "probe", Password: "wrong-pw", PauseAfterRefusal: 5 * time.Minute})
			now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
			p := k.probe(func() time.Time { return now })
			res, err := p.Run(context.Background(), "127.0.0.1", o)
			if err != nil || res.Sent != 1 || len(res.RTTs) != 0 {
				t.Fatalf("result = %+v, err = %v, want one refused sign-in", res, err)
			}
			if !strings.Contains(res.Note, "refused the sign-in for probe") || strings.Contains(res.Note, "wrong-pw") {
				t.Errorf("note = %q, want the refusal without the password", res.Note)
			}
			now = now.Add(time.Minute)
			if _, err := p.Run(context.Background(), "127.0.0.1", o); err == nil || !strings.Contains(err.Error(), "paused until") {
				t.Errorf("err = %v, want the pause", err)
			}
			if f.connections() != 1 {
				t.Errorf("connections = %d, the paused round must not connect", f.connections())
			}
		})
	}
}

func TestLineProtocolsMeasureTheRefusalOfWrongCredentials(t *testing.T) {
	for _, k := range loginKinds {
		for _, with := range []string{RejectUnknownUser, RejectWrongPassword} {
			t.Run(k.name+" "+with, func(t *testing.T) {
				f := &fakeLineServer{proto: k.name, implicit: true, user: "probe", pass: "s3cret"}
				o := lineOpts(f.start(t), MailLogin{Depth: DepthReject, RejectWith: with, Username: "probe", Password: "s3cret", InvalidUsername: "nobody-here"})
				res, err := k.probe(time.Now).Run(context.Background(), "127.0.0.1", o)
				if err != nil {
					t.Fatal(err)
				}
				if len(res.RTTs) != 2 || res.Note != "" {
					t.Fatalf("result = %+v, want the two refusals as measurements", res)
				}
				if _, ok := res.Stages[StageLogin]; !ok {
					t.Errorf("stages = %v, want a login stage for the time until the refusal", res.Stages)
				}
				all := strings.Join(f.lines(), "\n")
				if strings.Contains(all, "s3cret") || strings.Contains(all, base64.StdEncoding.EncodeToString([]byte("\x00probe\x00s3cret"))) {
					t.Errorf("the real password went to the server:\n%s", all)
				}
				if with == RejectUnknownUser && strings.Contains(all, "probe") {
					t.Errorf("the real user name went to the server although the check signs in as an unknown user:\n%s", all)
				}
			})
		}
	}
}

func TestLineProtocolsNoticeAServerThatAcceptsWrongCredentials(t *testing.T) {
	for _, k := range loginKinds {
		t.Run(k.name, func(t *testing.T) {
			f := &fakeLineServer{proto: k.name, implicit: true, open: true}
			o := lineOpts(f.start(t), MailLogin{Depth: DepthReject, Username: "probe", Password: "x"})
			o.Count = 1
			res, err := k.probe(time.Now).Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "accepted the sign-in") {
				t.Fatalf("result = %+v, err = %v, want a lost round that says the server accepted wrong credentials", res, err)
			}
		})
	}
}

func TestLineProtocolsReadyDepthSendsNoCredentials(t *testing.T) {
	for _, k := range loginKinds {
		for _, mode := range []string{TLSImplicit, TLSStart, TLSNone} {
			t.Run(k.name+" "+mode, func(t *testing.T) {
				f := &fakeLineServer{proto: k.name, implicit: mode == TLSImplicit, plain: mode == TLSNone, user: "probe", pass: "s3cret"}
				o := lineOpts(f.start(t), MailLogin{Depth: DepthReady, TLS: mode, Username: "probe", Password: "s3cret"})
				res, err := k.probe(time.Now).Run(context.Background(), "127.0.0.1", o)
				if err != nil || len(res.RTTs) != 2 || res.Note != "" {
					t.Fatalf("result = %+v, err = %v, want two ready measurements", res, err)
				}
				if _, ok := res.Stages[StageLogin]; ok {
					t.Errorf("stages = %v, a check that stops at ready has no login stage", res.Stages)
				}
				for _, line := range f.lines() {
					v := strings.ToUpper(strings.Fields(line + " x")[0])
					if v == "USER" || v == "PASS" || (v == "AUTH" && !strings.HasPrefix(strings.ToUpper(line), "AUTH TLS")) {
						t.Errorf("a ready check sent %q", line)
					}
				}
			})
		}
	}
}

func TestLineProtocolsSendNoSecretWithoutEncryption(t *testing.T) {
	for _, k := range loginKinds {
		t.Run(k.name+" none with login", func(t *testing.T) {
			f := &fakeLineServer{proto: k.name, plain: true, user: "u", pass: "p"}
			o := lineOpts(f.start(t), MailLogin{TLS: TLSNone, Username: "u", Password: "p"})
			_, err := k.probe(time.Now).Run(context.Background(), "127.0.0.1", o)
			if err == nil || !strings.Contains(err.Error(), "without encryption") {
				t.Fatalf("err = %v, want a refusal to send a password without encryption", err)
			}
			if f.connections() != 0 {
				t.Errorf("connections = %d, the check must not even connect", f.connections())
			}
		})
		t.Run(k.name+" starttls refused", func(t *testing.T) {
			f := &fakeLineServer{proto: k.name, plain: true, user: "u", pass: "p"}
			o := lineOpts(f.start(t), MailLogin{TLS: TLSStart, Username: "u", Password: "p"})
			o.Count = 1
			res, err := k.probe(time.Now).Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "no password was sent") {
				t.Fatalf("result = %+v, err = %v, want a note that no password was sent", res, err)
			}
			for _, line := range f.lines() {
				if strings.HasPrefix(strings.ToUpper(line), "PASS") || strings.HasPrefix(strings.ToUpper(line), "AUTH PLAIN") {
					t.Errorf("a password went over a plain connection: %q", line)
				}
			}
		})
	}
}

func TestLineProtocolsOpenTheMailboxAfterTheSignIn(t *testing.T) {
	for _, k := range []loginKind{loginKinds[0], loginKinds[2]} {
		t.Run(k.name, func(t *testing.T) {
			f := &fakeLineServer{proto: k.name, implicit: true, user: "u", pass: "p"}
			o := lineOpts(f.start(t), MailLogin{Username: "u", Password: "p", OpenMailbox: true})
			o.Count = 1
			res, err := k.probe(time.Now).Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 1 {
				t.Fatalf("result = %+v, err = %v", res, err)
			}
			if _, ok := res.Stages[StageWork]; !ok {
				t.Errorf("stages = %v, want a work stage", res.Stages)
			}
		})
	}
}

func TestLineProtocolsGreetingOfAnotherProtocolIsLost(t *testing.T) {
	f := &fakeLineServer{proto: "smtp", implicit: true}
	o := lineOpts(f.start(t), MailLogin{Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewPOP3().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "did not greet like a POP3 server") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestSMTPSignsInWithAuthLoginWhenPlainIsMissing(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := &tls.Config{Certificates: []tls.Certificate{selfSignedCert(t, time.Now().Add(time.Hour))}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				tc := tls.Server(c, cfg)
				if tc.Handshake() != nil {
					return
				}
				defer tc.Close()
				r := bufio.NewReader(tc)
				say := func(s string) { _, _ = tc.Write([]byte(s + "\r\n")) }
				say("220 hi")
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO"):
						say("250-hi")
						say("250 AUTH LOGIN")
					case strings.HasPrefix(line, "AUTH LOGIN"):
						say("334 VXNlcm5hbWU6")
						r.ReadString('\n')
						say("334 UGFzc3dvcmQ6")
						r.ReadString('\n')
						say("235 ok")
					default:
						return
					}
				}
			}()
		}
	}()
	o := lineOpts(ln.Addr().(*net.TCPAddr).Port, MailLogin{Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewSMTP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 1 {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestRejectingChecksAreLimitedInHowOftenTheySignIn(t *testing.T) {
	f := &fakeLineServer{proto: "pop3", implicit: true, user: "probe", pass: "s3cret"}
	o := lineOpts(f.start(t), MailLogin{Depth: DepthReject, RejectMinInterval: 5 * time.Minute})
	o.Count = 1
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	p := newPOP3(func() time.Time { return now })
	if res, err := p.Run(context.Background(), "127.0.0.1", o); err != nil || len(res.RTTs) != 1 {
		t.Fatalf("first round: %+v, %v", res, err)
	}
	now = now.Add(time.Minute)
	_, err := p.Run(context.Background(), "127.0.0.1", o)
	if err == nil || !strings.Contains(err.Error(), "at most every") || !strings.Contains(err.Error(), "12:05:00 UTC") {
		t.Fatalf("err = %v, want the limit with the time of the next round", err)
	}
	now = now.Add(5 * time.Minute)
	if res, err := p.Run(context.Background(), "127.0.0.1", o); err != nil || len(res.RTTs) != 1 {
		t.Fatalf("after the limit: %+v, %v", res, err)
	}
	if f.connections() != 2 {
		t.Errorf("connections = %d, the limited round must not connect", f.connections())
	}
	// Another interval moves the limit, and zero removes it.
	o.Mail.RejectMinInterval = 0
	if res, err := p.Run(context.Background(), "127.0.0.1", o); err != nil || len(res.RTTs) != 1 {
		t.Fatalf("without a limit: %+v, %v", res, err)
	}
}

func TestWrongCredentialsAreNewEveryTimeAndPlainAscii(t *testing.T) {
	m := &MailLogin{Depth: DepthReject, Username: "real", Password: "real-pw"}
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		user, pass, expect := m.credentials()
		if user == "real" || pass == "real-pw" || !expect {
			t.Fatalf("credentials = %q %q %v, want an unknown user with a random password", user, pass, expect)
		}
		if seen[pass] {
			t.Fatalf("password %q came twice", pass)
		}
		seen[pass] = true
		for _, r := range pass {
			if r < 0x21 || r > 0x7e || r == '"' || r == '\\' {
				t.Fatalf("password %q holds %q, which LOGIN cannot carry", pass, r)
			}
		}
	}
	m.InvalidUsername = "somebody"
	if user, _, _ := m.credentials(); user != "somebody" {
		t.Errorf("user = %q, want the configured name", user)
	}
	m.RejectWith = RejectWrongPassword
	if user, pass, _ := m.credentials(); user != "real" || pass == "real-pw" {
		t.Errorf("credentials = %q %q, want the real user with a wrong password", user, pass)
	}
	m.Depth = ""
	if user, pass, expect := m.credentials(); user != "real" || pass != "real-pw" || expect {
		t.Errorf("a check without a depth signs in with its own credentials, got %q %q %v", user, pass, expect)
	}
}

func TestIMAPDepthsReadyAndReject(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "u", pass: "p"}
	port := f.start(t)
	ready := imapOpts(port, MailLogin{Depth: DepthReady, Username: "u", Password: "p"})
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", ready)
	if err != nil || len(res.RTTs) != 3 {
		t.Fatalf("ready: %+v, %v", res, err)
	}
	for _, c := range f.commands() {
		if strings.HasPrefix(c, "AUTHENTICATE") || strings.HasPrefix(c, "LOGIN") {
			t.Errorf("a ready check signed in: %q", c)
		}
	}
	reject := imapOpts(port, MailLogin{Depth: DepthReject, Username: "u", Password: "p"})
	res, err = NewIMAP().Run(context.Background(), "127.0.0.1", reject)
	if err != nil || len(res.RTTs) != 3 || res.Note != "" {
		t.Fatalf("reject: %+v, %v", res, err)
	}
	if _, ok := res.Stages[StageLogin]; !ok {
		t.Errorf("stages = %v, want the login stage", res.Stages)
	}
}

func TestJMAPDepthsReadyAndReject(t *testing.T) {
	var withAuth atomic.Int32
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			withAuth.Add(1)
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="mail"`)
		w.WriteHeader(http.StatusUnauthorized)
	})
	ready := jmapOpts(port, MailLogin{Depth: DepthReady, Username: "u", Password: "p"})
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", ready)
	if err != nil || len(res.RTTs) != 3 || res.Note != "" {
		t.Fatalf("ready: %+v, %v", res, err)
	}
	if withAuth.Load() != 0 {
		t.Errorf("a ready check sent credentials %d times", withAuth.Load())
	}
	reject := jmapOpts(port, MailLogin{Depth: DepthReject, Username: "u", Password: "p"})
	res, err = NewJMAP().Run(context.Background(), "127.0.0.1", reject)
	if err != nil || len(res.RTTs) != 3 || res.Note != "" {
		t.Fatalf("reject: %+v, %v", res, err)
	}
	if withAuth.Load() != 3 {
		t.Errorf("credentials sent %d times, want 3", withAuth.Load())
	}
	// A server that lets the wrong credentials in is noticed.
	openPort := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"accounts":{"a":{}},"primaryAccounts":{},"apiUrl":"/api"}`))
	})
	o := jmapOpts(openPort, MailLogin{Depth: DepthReject, Username: "u", Password: "p"})
	o.Count = 1
	res, err = NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "accepted the sign-in") {
		t.Fatalf("open server: %+v, %v", res, err)
	}
}

func TestATestRoundHasItsOwnLimitAndPause(t *testing.T) {
	f := &fakeLineServer{proto: "pop3", implicit: true, user: "probe", pass: "right"}
	port := f.start(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	p := newPOP3(func() time.Time { return now })
	check := lineOpts(port, MailLogin{Depth: DepthReject, RejectMinInterval: 5 * time.Minute})
	check.Count = 1
	trial := lineOpts(port, MailLogin{Depth: DepthReject, RejectMinInterval: 5 * time.Minute, Trial: true})
	trial.Count = 1
	if res, err := p.Run(context.Background(), "127.0.0.1", trial); err != nil || len(res.RTTs) != 1 {
		t.Fatalf("test round: %+v, %v", res, err)
	}
	if _, err := p.Run(context.Background(), "127.0.0.1", trial); err == nil {
		t.Error("a second test round at once must wait for the limit")
	}
	if res, err := p.Run(context.Background(), "127.0.0.1", check); err != nil || len(res.RTTs) != 1 {
		t.Errorf("the first round of the saved check must not wait for a test: %+v, %v", res, err)
	}
}
