package probe

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeIMAP is a small IMAP server for the tests. It accepts user and pass, offers caps after TLS and records the
// commands it received.
type fakeIMAP struct {
	starttls    bool   // plain greeting, then STARTTLS
	caps        string // capabilities after TLS
	user, pass  string
	refuseWith  string // the tagged answer to a wrong sign-in, default NO [AUTHENTICATIONFAILED]
	greeting    string // instead of the normal greeting
	silent      bool   // never says a word
	overlong    bool   // greets with a line longer than the limit
	noStartTLS  bool   // answers STARTTLS with BAD
	mu          sync.Mutex
	seen        []string
	connections int
}

func (f *fakeIMAP) connectionCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connections
}

func (f *fakeIMAP) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.seen...)
}

func (f *fakeIMAP) start(t *testing.T) int {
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
			f.connections++
			f.mu.Unlock()
			go f.serve(conn, cfg)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func (f *fakeIMAP) serve(raw net.Conn, cfg *tls.Config) {
	defer raw.Close()
	var conn net.Conn = raw
	if !f.starttls {
		tc := tls.Server(raw, cfg)
		if tc.Handshake() != nil {
			return
		}
		conn = tc
	}
	if f.silent {
		_, _ = conn.Read(make([]byte, 1))
		return
	}
	r := bufio.NewReader(conn)
	say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
	switch {
	case f.overlong:
		say("* OK " + strings.Repeat("x", 70*1024))
		return
	case f.greeting != "":
		say(f.greeting)
	case f.starttls:
		say("* OK [CAPABILITY IMAP4rev1 STARTTLS LOGINDISABLED] ready")
	default:
		say("* OK [CAPABILITY " + f.caps + "] ready")
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		tag, rest, _ := strings.Cut(line, " ")
		verb, args, _ := strings.Cut(rest, " ")
		f.mu.Lock()
		f.seen = append(f.seen, rest)
		f.mu.Unlock()
		switch strings.ToUpper(verb) {
		case "CAPABILITY":
			say("* CAPABILITY " + f.caps)
			say(tag + " OK done")
		case "STARTTLS":
			if f.noStartTLS {
				say(tag + " BAD unknown command")
				continue
			}
			say(tag + " OK begin TLS")
			tc := tls.Server(raw, cfg)
			if tc.Handshake() != nil {
				return
			}
			conn, r = tc, bufio.NewReader(tc)
		case "AUTHENTICATE":
			mech, ir, _ := strings.Cut(args, " ")
			if !strings.EqualFold(mech, "PLAIN") {
				say(tag + " NO unknown mechanism")
				continue
			}
			if ir == "" {
				say("+ ")
				next, err := r.ReadString('\n')
				if err != nil {
					return
				}
				ir = strings.TrimRight(next, "\r\n")
			}
			plain, _ := base64.StdEncoding.DecodeString(ir)
			f.answerSignIn(say, tag, string(plain) == "\x00"+f.user+"\x00"+f.pass)
		case "LOGIN":
			user, pass := parseTwoQuoted(args)
			f.answerSignIn(say, tag, user == f.user && pass == f.pass)
		case "EXAMINE":
			say("* 3 EXISTS")
			say(`* FLAGS (\Seen)`)
			say(tag + " OK [READ-ONLY] done")
		case "LOGOUT":
			say("* BYE bye")
			say(tag + " OK done")
			return
		default:
			say(tag + " BAD unknown command")
		}
	}
}

func (f *fakeIMAP) answerSignIn(say func(string), tag string, ok bool) {
	switch {
	case ok:
		say(tag + " OK [CAPABILITY IMAP4rev1] signed in")
	case f.refuseWith != "":
		say(tag + " " + f.refuseWith)
	default:
		say(tag + " NO [AUTHENTICATIONFAILED] Invalid credentials")
	}
}

// parseTwoQuoted reads `"a" "b"` with backslash escapes.
func parseTwoQuoted(s string) (string, string) {
	var out []string
	var cur strings.Builder
	in, esc := false, false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case in && r == '\\':
			esc = true
		case r == '"' && in:
			out = append(out, cur.String())
			cur.Reset()
			in = false
		case r == '"':
			in = true
		case in:
			cur.WriteRune(r)
		}
	}
	for len(out) < 2 {
		out = append(out, "")
	}
	return out[0], out[1]
}

func imapOpts(port int, m MailLogin) Options {
	m.Port = port
	if m.TLS == "" {
		m.TLS = "implicit"
	}
	return Options{Count: 3, Timeout: 2 * time.Second, Mail: &m}
}

func TestIMAPSignsInWithImplicitTLS(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "probe@example.org", pass: "s3cret"}
	o := imapOpts(f.start(t), MailLogin{Username: "probe@example.org", Password: "s3cret"})
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 3 || len(res.RTTs) != 3 || res.Note != "" {
		t.Fatalf("result = %+v, want 3 sign-ins", res)
	}
	if res.CertExpires.IsZero() {
		t.Error("the end of the certificate is missing")
	}
	want := "AUTHENTICATE PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00probe@example.org\x00s3cret"))
	if got := f.commands(); !contains(got, want) {
		t.Errorf("commands = %q, want %q", got, want)
	}
}

func TestIMAPSignsInWithStartTLS(t *testing.T) {
	f := &fakeIMAP{starttls: true, caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "u", pass: "p"}
	o := imapOpts(f.start(t), MailLogin{TLS: "starttls", Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 1 {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	got := f.commands()
	if len(got) < 3 || got[0] != "STARTTLS" || got[1] != "CAPABILITY" {
		t.Errorf("commands = %q, want STARTTLS, then CAPABILITY again after TLS", got)
	}
}

func TestIMAPStartTLSMissingSendsNoPassword(t *testing.T) {
	f := &fakeIMAP{starttls: true, noStartTLS: true, caps: "IMAP4rev1 AUTH=PLAIN", user: "u", pass: "p"}
	o := imapOpts(f.start(t), MailLogin{TLS: "starttls", Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "STARTTLS") {
		t.Fatalf("result = %+v, err = %v, want lost with a note about STARTTLS", res, err)
	}
	for _, c := range f.commands() {
		if strings.HasPrefix(c, "AUTHENTICATE") || strings.HasPrefix(c, "LOGIN") {
			t.Errorf("credentials went over a plain connection: %q", c)
		}
	}
}

func TestIMAPAuthenticateWithoutInitialResponse(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN", user: "u", pass: "p"}
	o := imapOpts(f.start(t), MailLogin{Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 1 {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if !contains(f.commands(), "AUTHENTICATE PLAIN") {
		t.Errorf("commands = %q, want AUTHENTICATE PLAIN and the answer after the continuation", f.commands())
	}
}

func TestIMAPFallsBackToLogin(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1", user: "probe", pass: `a"b\c`}
	o := imapOpts(f.start(t), MailLogin{Username: "probe", Password: `a"b\c`})
	o.Count = 1
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 1 {
		t.Fatalf("result = %+v, err = %v, want a sign-in with LOGIN and escaped quotes", res, err)
	}
}

func TestIMAPRefusesUnsafeLoginCharacters(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1", user: "probe", pass: "pässwort"}
	o := imapOpts(f.start(t), MailLogin{Username: "probe", Password: "pässwort"})
	o.Count = 1
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "LOGIN cannot carry") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	for _, c := range f.commands() {
		if strings.HasPrefix(c, "LOGIN") {
			t.Errorf("LOGIN was sent: %q", c)
		}
	}
}

func TestIMAPOpenMailboxExaminesInbox(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "u", pass: "p"}
	o := imapOpts(f.start(t), MailLogin{Username: "u", Password: "p", OpenMailbox: true})
	o.Count = 1
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 1 {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if !contains(f.commands(), "EXAMINE INBOX") {
		t.Errorf("commands = %q, want EXAMINE INBOX", f.commands())
	}
}

func TestIMAPRefusalStopsTheRoundAndPauses(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "u", pass: "right"}
	o := imapOpts(f.start(t), MailLogin{Username: "u", Password: "wrong-pw", PauseAfterRefusal: 5 * time.Minute})
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	p := newIMAP(func() time.Time { return now })

	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 1 || len(res.RTTs) != 0 {
		t.Fatalf("result = %+v, want one refused sign-in and an end to the round", res)
	}
	if !strings.Contains(res.Note, "refused the sign-in for u") || strings.Contains(res.Note, "wrong-pw") {
		t.Errorf("note = %q, want the refusal without the password", res.Note)
	}

	now = now.Add(time.Minute)
	_, err = p.Run(context.Background(), "127.0.0.1", o)
	if err == nil || !strings.Contains(err.Error(), "paused until 2026-12-16 12:05 UTC") {
		t.Errorf("err = %v, want the pause until 12:05", err)
	}
	if f.connectionCount() != 1 {
		t.Errorf("connections = %d, the paused round must not connect", f.connectionCount())
	}

	now = now.Add(5 * time.Minute)
	if res, err := p.Run(context.Background(), "127.0.0.1", o); err != nil || res.Sent != 1 {
		t.Errorf("after the pause: result = %+v, err = %v, want a new attempt", res, err)
	}
}

func TestIMAPWithoutPauseKeepsSigningIn(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "u", pass: "right"}
	o := imapOpts(f.start(t), MailLogin{Username: "u", Password: "wrong"})
	p := newIMAP(time.Now)
	for i := 0; i < 2; i++ {
		if _, err := p.Run(context.Background(), "127.0.0.1", o); err != nil {
			t.Fatalf("round %d: %v, want no pause with PauseAfterRefusal 0", i, err)
		}
	}
}

func TestIMAPChangedSettingsEndThePause(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "u", pass: "right"}
	port := f.start(t)
	p := newIMAP(time.Now)
	o := imapOpts(port, MailLogin{Username: "u", Password: "wrong", PauseAfterRefusal: time.Hour})
	if _, err := p.Run(context.Background(), "127.0.0.1", o); err != nil {
		t.Fatal(err)
	}
	fixed := imapOpts(port, MailLogin{Username: "u", Password: "right", PauseAfterRefusal: time.Hour})
	fixed.Count = 1
	res, err := p.Run(context.Background(), "127.0.0.1", fixed)
	if err != nil || len(res.RTTs) != 1 {
		t.Errorf("result = %+v, err = %v, want a sign-in with the new password", res, err)
	}
}

func TestIMAPUnavailableIsNotARefusal(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "u", pass: "right", refuseWith: "NO [UNAVAILABLE] try again later"}
	o := imapOpts(f.start(t), MailLogin{Username: "u", Password: "x", PauseAfterRefusal: time.Hour})
	p := newIMAP(time.Now)
	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil || res.Sent != 3 || !strings.Contains(res.Note, "try again later") {
		t.Fatalf("result = %+v, err = %v, want three lost sign-ins with the reason", res, err)
	}
	if _, err := p.Run(context.Background(), "127.0.0.1", o); err != nil {
		t.Errorf("err = %v, a server that is unavailable must not pause the check", err)
	}
}

func TestIMAPSilentServerTimesOut(t *testing.T) {
	f := &fakeIMAP{silent: true}
	o := imapOpts(f.start(t), MailLogin{Username: "u", Password: "p"})
	o.Count, o.Timeout = 1, 200*time.Millisecond
	start := time.Now()
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "No answer within 0.2 s") || !strings.Contains(res.Note, "greeting") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("the round took %s, the timeout is 200 ms", time.Since(start))
	}
}

func TestIMAPOverlongLineIsLost(t *testing.T) {
	f := &fakeIMAP{overlong: true}
	o := imapOpts(f.start(t), MailLogin{Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "64 KiB") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestIMAPGreetingByeIsLost(t *testing.T) {
	f := &fakeIMAP{greeting: "* BYE too many connections"}
	o := imapOpts(f.start(t), MailLogin{Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "too many connections") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestIMAPGuardRefusesTheAddress(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "u", pass: "p"}
	o := imapOpts(f.start(t), MailLogin{Username: "u", Password: "p"})
	o.Guard, _ = NetworkGuard([]string{"10.0.0.0/8"})
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "outside the networks") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if f.connectionCount() != 0 {
		t.Errorf("connections = %d, want none", f.connectionCount())
	}
}

func TestIMAPCertificateCheck(t *testing.T) {
	f := &fakeIMAP{caps: "IMAP4rev1 AUTH=PLAIN SASL-IR", user: "u", pass: "p"}
	port := f.start(t)
	o := imapOpts(port, MailLogin{Username: "u", Password: "p", VerifyCertificate: true})
	o.Count = 1
	res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "certificate is not valid") {
		t.Fatalf("verify on: result = %+v, err = %v", res, err)
	}
	if len(f.commands()) != 0 {
		t.Errorf("commands = %q, nothing may be sent to a server with a bad certificate", f.commands())
	}
	o.Mail.VerifyCertificate = false
	if res, err := NewIMAP().Run(context.Background(), "127.0.0.1", o); err != nil || len(res.RTTs) != 1 {
		t.Errorf("verify off: result = %+v, err = %v", res, err)
	}
}

func TestIMAPUnresolvableHost(t *testing.T) {
	o := imapOpts(993, MailLogin{Username: "u", Password: "p"})
	_, err := NewIMAP().Run(context.Background(), "no-such-host.invalid", o)
	if !errors.Is(err, ErrHostUnresolvable) {
		t.Errorf("err = %v, want ErrHostUnresolvable", err)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
