package probe

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeLDAP is an LDAP server for the tests: StartTLS, the read of the root of the directory without a bind, the
// simple bind and the unbind. It records every bind (name and password).
type fakeLDAP struct {
	implicit  bool // TLS from the first byte (LDAPS)
	noStart   bool // refuses StartTLS
	strictDN  bool // reads a name that is no DN as an error, as OpenLDAP does
	acceptAll bool // accepts every bind, an anonymous bind included
	user      string
	pass      string
	mu        sync.Mutex
	binds     [][2]string
	searches  int
	conns     int
}

func (f *fakeLDAP) bindList() [][2]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][2]string(nil), f.binds...)
}

func (f *fakeLDAP) start(t *testing.T) int {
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

func ldapResultOp(tag byte, code int, diag string) []byte {
	var b []byte
	b = append(b, berInt(berEnumerated, code)...)
	b = append(b, berTLV(berOctetString, nil)...)
	b = append(b, berTLV(berOctetString, []byte(diag))...)
	return berTLV(tag, b)
}

// readLDAPMessage reads one message of the client.
func readLDAPMessage(r *bufio.Reader) (id int, tag byte, op []byte, err error) {
	head := make([]byte, 2)
	if _, err = io.ReadFull(r, head); err != nil {
		return
	}
	n := int(head[1])
	if n&0x80 != 0 {
		raw := make([]byte, n&0x7f)
		if _, err = io.ReadFull(r, raw); err != nil {
			return
		}
		n = 0
		for _, b := range raw {
			n = n<<8 | int(b)
		}
	}
	body := make([]byte, n)
	if _, err = io.ReadFull(r, body); err != nil {
		return
	}
	_, idBody, rest, _ := berNext(body)
	for _, b := range idBody {
		id = id<<8 | int(b)
	}
	tag, op, _, _ = berNext(rest)
	return
}

func (f *fakeLDAP) serve(raw net.Conn, cfg *tls.Config) {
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
	send := func(id int, op []byte) { _, _ = conn.Write(ldapMessage(id, op)) }
	for {
		id, tag, op, err := readLDAPMessage(r)
		if err != nil {
			return
		}
		switch tag {
		case ldapExtendedReq:
			if f.noStart || f.implicit || tlsActive(conn) {
				send(id, ldapResultOp(ldapExtendedResp, 2, "protocol error"))
				continue
			}
			send(id, ldapResultOp(ldapExtendedResp, 0, ""))
			tc := tls.Server(conn, cfg)
			if tc.Handshake() != nil {
				return
			}
			conn, r = tc, bufio.NewReader(tc)
		case ldapSearchRequest:
			f.mu.Lock()
			f.searches++
			f.mu.Unlock()
			entry := berTLV(ldapSearchEntry, append(berTLV(berOctetString, nil), berTLV(berSequence, nil)...))
			send(id, entry)
			send(id, ldapResultOp(ldapSearchDone, 0, ""))
		case ldapBindRequest:
			_, _, rest, _ := berNext(op) // the version
			_, name, rest, _ := berNext(rest)
			_, pass, _, _ := berNext(rest)
			f.mu.Lock()
			f.binds = append(f.binds, [2]string{string(name), string(pass)})
			f.mu.Unlock()
			switch {
			case f.acceptAll:
				send(id, ldapResultOp(ldapBindResponse, 0, ""))
			case f.strictDN && !strings.Contains(string(name), "="):
				send(id, ldapResultOp(ldapBindResponse, ldapInvalidDNSyntax, "invalid DN"))
			case string(name) == f.user && string(pass) == f.pass && len(pass) > 0:
				send(id, ldapResultOp(ldapBindResponse, 0, ""))
			default:
				send(id, ldapResultOp(ldapBindResponse, ldapInvalidCredentials, "80090308: LdapErr: DSID-0C09044E, data 52e, v4563"))
			}
		case ldapUnbindRequest:
			return
		}
	}
}

func ldapOpts(port int, m MailLogin) Options { return lineOpts(port, m) }

const ldapUser = "uid=probe,ou=people,dc=example,dc=org"

func TestLDAPBindsWithEveryModeAndShowsTheStages(t *testing.T) {
	for _, mode := range []string{TLSImplicit, TLSStart} {
		t.Run(mode, func(t *testing.T) {
			f := &fakeLDAP{implicit: mode == TLSImplicit, user: ldapUser, pass: "s3cret"}
			o := ldapOpts(f.start(t), MailLogin{TLS: mode, Username: ldapUser, Password: "s3cret"})
			res, err := NewLDAP().Run(context.Background(), "127.0.0.1", o)
			if err != nil || res.Sent != 2 || len(res.RTTs) != 2 || res.Note != "" {
				t.Fatalf("result = %+v, err = %v, want two measurements", res, err)
			}
			want := []string{StageTLS, StageLogin}
			if mode == TLSStart {
				want = append(want, StageSetup)
			}
			for _, stage := range want {
				if _, ok := res.Stages[stage]; !ok {
					t.Errorf("stages = %v, want %q", res.Stages, stage)
				}
			}
			if res.CertExpires.IsZero() {
				t.Error("the end of the certificate is missing")
			}
		})
	}
}

func TestLDAPReadsTheRootAfterTheBind(t *testing.T) {
	f := &fakeLDAP{implicit: true, user: ldapUser, pass: "s3cret"}
	o := ldapOpts(f.start(t), MailLogin{Username: ldapUser, Password: "s3cret", OpenMailbox: true})
	res, err := NewLDAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 2 || res.Note != "" {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if _, ok := res.Stages[StageWork]; !ok {
		t.Errorf("stages = %v, want the time of the read as work", res.Stages)
	}
	if f.searches != 2 {
		t.Errorf("searches = %d, want one per sign-in", f.searches)
	}
}

func TestLDAPReadyReadsTheRootWithoutABind(t *testing.T) {
	for _, mode := range []string{TLSImplicit, TLSStart, TLSNone} {
		t.Run(mode, func(t *testing.T) {
			f := &fakeLDAP{implicit: mode == TLSImplicit, user: ldapUser, pass: "s3cret"}
			o := ldapOpts(f.start(t), MailLogin{Depth: DepthReady, TLS: mode, Username: ldapUser, Password: "s3cret"})
			res, err := NewLDAP().Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 2 || res.Note != "" {
				t.Fatalf("result = %+v, err = %v, want two ready measurements", res, err)
			}
			if _, ok := res.Stages[StageLogin]; ok {
				t.Errorf("stages = %v, a ready check has no login stage", res.Stages)
			}
			if b := f.bindList(); len(b) != 0 {
				t.Errorf("a ready check bound %v", b)
			}
		})
	}
}

func TestLDAPRefusesWrongCredentialsAndPauses(t *testing.T) {
	f := &fakeLDAP{implicit: true, user: ldapUser, pass: "right"}
	o := ldapOpts(f.start(t), MailLogin{Username: ldapUser, Password: "wrong-pw", PauseAfterRefusal: 5 * time.Minute})
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	p := newLDAP(func() time.Time { return now })
	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil || res.Sent != 1 || len(res.RTTs) != 0 {
		t.Fatalf("result = %+v, err = %v, want one refused sign-in", res, err)
	}
	if !strings.Contains(res.Note, "refused the sign-in for "+ldapUser) || strings.Contains(res.Note, "wrong-pw") {
		t.Errorf("note = %q, want the refusal without the password", res.Note)
	}
	now = now.Add(time.Minute)
	if _, err := p.Run(context.Background(), "127.0.0.1", o); err == nil || !strings.Contains(err.Error(), "paused until") {
		t.Errorf("err = %v, want the pause", err)
	}
	if f.conns != 1 {
		t.Errorf("connections = %d, the paused round must not connect", f.conns)
	}
}

func TestLDAPMeasuresTheRefusalOfWrongCredentials(t *testing.T) {
	for _, with := range []string{RejectUnknownUser, RejectWrongPassword} {
		t.Run(with, func(t *testing.T) {
			f := &fakeLDAP{implicit: true, user: ldapUser, pass: "s3cret", strictDN: true}
			o := ldapOpts(f.start(t), MailLogin{Depth: DepthReject, RejectWith: with, Username: ldapUser, Password: "s3cret", InvalidUsername: "nobody-here"})
			res, err := NewLDAP().Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 2 || res.Note != "" {
				t.Fatalf("result = %+v, err = %v, want the two refusals as measurements", res, err)
			}
			if _, ok := res.Stages[StageLogin]; !ok {
				t.Errorf("stages = %v, want the time until the refusal as login", res.Stages)
			}
			for _, b := range f.bindList() {
				if b[1] == "s3cret" {
					t.Errorf("the real password went to the server: %v", b)
				}
				if with == RejectUnknownUser && (b[0] == ldapUser || !strings.HasPrefix(b[0], "uid=nobody-here,")) {
					t.Errorf("name = %q, want the unknown user in the shape of the real name", b[0])
				}
				if with == RejectWrongPassword && b[0] != ldapUser {
					t.Errorf("name = %q, want the real user", b[0])
				}
			}
		})
	}
}

func TestLDAPUnknownUserTakesTheShapeOfTheRealOne(t *testing.T) {
	for _, c := range []struct{ real, unknown, want string }{
		{"uid=alice,ou=people,dc=example,dc=org", "nobody", "uid=nobody,ou=people,dc=example,dc=org"},
		{"cn=Alice Smith,dc=x", "nobody", "cn=nobody,dc=x"},
		{"uid=alice", "nobody", "uid=nobody"},
		{"alice@example.org", "nobody", "nobody@example.org"},
		{`EXAMPLE\alice`, "nobody", `EXAMPLE\nobody`},
		{"alice", "nobody", "nobody"},
		{"", "nobody", "nobody"},
		{"uid=alice,dc=x", "cn=gone,dc=y", "cn=gone,dc=y"}, // a name the check carries in a shape is kept
		{"alice@example.org", "gone@other.org", "gone@other.org"},
	} {
		if got := ldapUnknownUser(c.real, c.unknown); got != c.want {
			t.Errorf("ldapUnknownUser(%q, %q) = %q, want %q", c.real, c.unknown, got, c.want)
		}
	}
}

func TestLDAPSaysWhenTheNameIsNoDN(t *testing.T) {
	f := &fakeLDAP{implicit: true, user: ldapUser, pass: "s3cret", strictDN: true}
	o := ldapOpts(f.start(t), MailLogin{Username: "probe", Password: "s3cret"})
	o.Count = 1
	res, err := NewLDAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "cannot read") || !strings.Contains(res.Note, "uid=probe,ou=people") {
		t.Fatalf("result = %+v, err = %v, want the note that explains the form of the name", res, err)
	}
}

func TestLDAPNeverBindsWithoutAPassword(t *testing.T) {
	f := &fakeLDAP{implicit: true, acceptAll: true}
	_, err := NewLDAP().Run(context.Background(), "127.0.0.1", ldapOpts(f.start(t), MailLogin{Username: ldapUser}))
	if err == nil || !strings.Contains(err.Error(), "anonymous bind") {
		t.Fatalf("err = %v, want the refusal to bind without a password", err)
	}
	if f.conns != 0 {
		t.Errorf("connections = %d, a refused check connects to nothing", f.conns)
	}
}

func TestLDAPNoticesAServerThatAcceptsWrongCredentials(t *testing.T) {
	f := &fakeLDAP{implicit: true, acceptAll: true}
	o := ldapOpts(f.start(t), MailLogin{Depth: DepthReject, Username: ldapUser, Password: "x"})
	o.Count = 1
	res, err := NewLDAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "accepted the sign-in") {
		t.Fatalf("result = %+v, err = %v, want a lost round that says the server accepted wrong credentials", res, err)
	}
}

func TestLDAPSendsNoSecretWithoutEncryptionAndSaysWhenStartTLSFails(t *testing.T) {
	f := &fakeLDAP{noStart: true, user: ldapUser, pass: "s3cret"}
	port := f.start(t)
	_, err := NewLDAP().Run(context.Background(), "127.0.0.1", ldapOpts(port, MailLogin{TLS: TLSNone, Username: ldapUser, Password: "s3cret"}))
	if err == nil || !strings.Contains(err.Error(), "without encryption") {
		t.Fatalf("err = %v, want a refusal to send a password without encryption", err)
	}
	o := ldapOpts(port, MailLogin{TLS: TLSStart, Username: ldapUser, Password: "s3cret"})
	o.Count = 1
	res, err := NewLDAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "refused StartTLS") || !strings.Contains(res.Note, "no password was sent") {
		t.Fatalf("result = %+v, err = %v, want the note that StartTLS was refused", res, err)
	}
	if b := f.bindList(); len(b) != 0 {
		t.Errorf("binds = %v, nothing may be sent when StartTLS fails", b)
	}
	// Wrong credentials of an unknown user carry no secret and may go without encryption.
	res, err = NewLDAP().Run(context.Background(), "127.0.0.1", ldapOpts(port, MailLogin{TLS: TLSNone, Depth: DepthReject, Username: ldapUser}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("result = %+v, err = %v, want the refusal measured in the clear", res, err)
	}
}

func TestLDAPAgainstAServerThatIsNoLDAP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 64)
				_, _ = c.Read(buf)
				_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
			}()
		}
	}()
	o := ldapOpts(ln.Addr().(*net.TCPAddr).Port, MailLogin{TLS: TLSNone, Depth: DepthReady})
	o.Count = 1
	res, err := NewLDAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "does not understand") {
		t.Fatalf("result = %+v, err = %v, want the note that the answer is not LDAP", res, err)
	}
}

func TestBERLengthsAndNumbers(t *testing.T) {
	for n, want := range map[int][]byte{5: {5}, 127: {127}, 128: {0x81, 128}, 255: {0x81, 255}, 256: {0x82, 1, 0}, 40000: {0x82, 0x9c, 0x40}} {
		if got := berLength(n); string(got) != string(want) {
			t.Errorf("berLength(%d) = %v, want %v", n, got, want)
		}
	}
	for v, want := range map[int][]byte{0: {0x02, 1, 0}, 3: {0x02, 1, 3}, 127: {0x02, 1, 127}, 128: {0x02, 2, 0, 128}, 300: {0x02, 2, 1, 44}} {
		if got := berInt(berInteger, v); string(got) != string(want) {
			t.Errorf("berInt(%d) = %v, want %v", v, got, want)
		}
	}
	// A bind request as ldapsearch sends it: version 3, name "cn=a", password "b".
	want := []byte{0x60, 0x0c, 0x02, 0x01, 0x03, 0x04, 0x04, 'c', 'n', '=', 'a', 0x80, 0x01, 'b'}
	if got := ldapBind("cn=a", "b"); string(got) != string(want) {
		t.Errorf("bind = %v, want %v", got, want)
	}
}
