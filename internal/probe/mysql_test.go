package probe

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeMySQL is a MySQL server for the tests: the greeting, the request for TLS, the sign-in methods
// mysql_native_password and caching_sha2_password (fast and full), the switch from one method to the other, the
// first query and the errors of a real server.
type fakeMySQL struct {
	plugin    string // the method the server offers in its greeting
	userPlug  string // the method of the user; a different one makes the server ask for a switch
	full      bool   // caching_sha2_password: the server wants the whole password (nothing cached)
	noTLS     bool   // does not offer TLS
	user      string
	pass      string
	database  string // the database that exists; empty accepts every name
	blocked   bool   // answers the connection with error 1130 before the greeting
	acceptAll bool   // accepts every credential
	mu        sync.Mutex
	users     []string
	passwords []string // the whole passwords the server received (full authentication)
	queries   []string
	conns     int
}

func (f *fakeMySQL) snapshot() (users, passwords, queries []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.users...), append([]string(nil), f.passwords...), append([]string(nil), f.queries...)
}

func (f *fakeMySQL) start(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns++
			f.mu.Unlock()
			go f.serve(t, conn)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func myFrame(seq byte, payload []byte) []byte {
	n := len(payload)
	return append([]byte{byte(n), byte(n >> 8), byte(n >> 16), seq}, payload...)
}

func myErr(seq byte, code int, state, msg string) []byte {
	p := []byte{0xff, byte(code), byte(code >> 8), '#'}
	p = append(p, state...)
	return myFrame(seq, append(p, msg...))
}

func myReadPacket(r io.Reader) (byte, []byte, error) {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	p := make([]byte, int(h[0])|int(h[1])<<8|int(h[2])<<16)
	_, err := io.ReadFull(r, p)
	return h[3], p, err
}

var fakeSalt = []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}

func (f *fakeMySQL) serve(t *testing.T, raw net.Conn) {
	defer raw.Close()
	var conn net.Conn = raw
	if f.blocked {
		_, _ = conn.Write(myErr(0, 1130, "HY000", "Host '127.0.0.1' is not allowed to connect to this MySQL server"))
		return
	}
	caps := uint32(myLongPassword | myLongFlag | myProtocol41 | myTransactions | mySecureConn | myPluginAuth | myConnectWithDB)
	if !f.noTLS {
		caps |= mySSL
	}
	var g bytes.Buffer
	g.WriteByte(10)
	g.WriteString("8.0.36-fake\x00")
	g.Write([]byte{7, 0, 0, 0})
	g.Write(fakeSalt[:8])
	g.WriteByte(0)
	g.Write([]byte{byte(caps), byte(caps >> 8), 0x2d, 2, 0, byte(caps >> 16), byte(caps >> 24), 21})
	g.Write(make([]byte, 10))
	g.Write(fakeSalt[8:])
	g.WriteByte(0)
	g.WriteString(f.plugin + "\x00")
	_, _ = conn.Write(myFrame(0, g.Bytes()))

	seq, p, err := myReadPacket(conn)
	if err != nil {
		return
	}
	secure := false
	if len(p) == 32 && binary.LittleEndian.Uint32(p)&mySSL != 0 {
		if conn = pgTLSServer(t, conn); conn == nil {
			return
		}
		secure = true
		if seq, p, err = myReadPacket(conn); err != nil {
			return
		}
	}
	flags := binary.LittleEndian.Uint32(p)
	rest := p[32:]
	i := bytes.IndexByte(rest, 0)
	user := string(rest[:i])
	rest = rest[i+1:]
	authLen := int(rest[0])
	auth := rest[1 : 1+authLen]
	rest = rest[1+authLen:]
	db := ""
	if flags&myConnectWithDB != 0 {
		j := bytes.IndexByte(rest, 0)
		db, rest = string(rest[:j]), rest[j+1:]
	}
	f.mu.Lock()
	f.users = append(f.users, user)
	f.mu.Unlock()

	ok := f.acceptAll
	next := seq + 1
	if !ok && user == f.user {
		plugin := f.userPlug
		if plugin == "" {
			plugin = f.plugin
		}
		clientPlugin := strings.TrimRight(string(rest), "\x00")
		if clientPlugin != plugin { // the server asks for the method of the user
			_, _ = conn.Write(myFrame(next, append(append([]byte{0xfe}, plugin...), append([]byte{0}, append(append([]byte{}, fakeSalt...), 0)...)...)))
			var np []byte
			if next, np, err = myReadPacket(conn); err != nil {
				return
			}
			auth = np
			next++
		}
		want, _ := myScramble(plugin, f.pass, fakeSalt, true)
		switch {
		case plugin == pluginCachingSHA && f.full:
			_, _ = conn.Write(myFrame(next, []byte{0x01, 0x04}))
			var pw []byte
			if _, pw, err = myReadPacket(conn); err != nil {
				return
			}
			next += 2
			if !secure { // without TLS the server expects the password encrypted with its key: cleartext is no use
				ok = false
				break
			}
			f.mu.Lock()
			f.passwords = append(f.passwords, string(bytes.TrimRight(pw, "\x00")))
			f.mu.Unlock()
			ok = string(bytes.TrimRight(pw, "\x00")) == f.pass
		case plugin == pluginCachingSHA:
			if ok = bytes.Equal(auth, want); ok {
				_, _ = conn.Write(myFrame(next, []byte{0x01, 0x03}))
				next++
			}
		default:
			ok = bytes.Equal(auth, want)
		}
	} else if !ok && user != f.user && f.plugin == pluginCachingSHA && f.full {
		// An unknown user gets the same questions as a known one, and fails at the end.
		_, _ = conn.Write(myFrame(next, []byte{0x01, 0x04}))
		if _, pw, err := myReadPacket(conn); err == nil && secure {
			f.mu.Lock()
			f.passwords = append(f.passwords, string(bytes.TrimRight(pw, "\x00")))
			f.mu.Unlock()
		}
		next += 2
	}
	if !ok {
		_, _ = conn.Write(myFrame(next, myErr(0, 1045, "28000", "Access denied for user '"+user+"'@'localhost' (using password: YES)")[4:]))
		return
	}
	if f.database != "" && db != "" && db != f.database {
		_, _ = conn.Write(myErr(next, 1049, "42000", "Unknown database '"+db+"'"))
		return
	}
	_, _ = conn.Write(myFrame(next, []byte{0, 0, 0, 2, 0, 0, 0}))
	for {
		_, q, err := myReadPacket(conn)
		if err != nil || len(q) == 0 || q[0] == myComQuit {
			return
		}
		if q[0] == myComQuery {
			f.mu.Lock()
			f.queries = append(f.queries, string(q[1:]))
			f.mu.Unlock()
			var out []byte
			out = append(out, myFrame(1, []byte{1})...) // one column
			out = append(out, myFrame(2, []byte("\x03def\x00\x00\x00\x011\x00\x0c\x3f\x00\x01\x00\x00\x00\x08\x81\x00\x00\x00\x00"))...)
			out = append(out, myFrame(3, []byte{0xfe, 0, 0, 2, 0})...) // end of the columns
			out = append(out, myFrame(4, []byte{1, '1'})...)           // the row
			out = append(out, myFrame(5, []byte{0xfe, 0, 0, 2, 0})...) // end of the rows
			_, _ = conn.Write(out)
		}
	}
}

// myOpts builds the options of a check that may use the old sign-in methods, so that the tests of the protocol can
// run against a server with mysql_native_password; the tests of the refusal use myStrictOpts.
func myOpts(port int, m MailLogin) Options {
	m.LegacyLogin = true
	return myStrictOpts(port, m)
}

func myStrictOpts(port int, m MailLogin) Options {
	m.Port = port
	if m.TLS == "" {
		m.TLS = TLSStart
	}
	return Options{Count: 2, Timeout: 2 * time.Second, Mail: &m}
}

func TestMySQLScramblesAnswerTheSaltTheWayOtherClientsDo(t *testing.T) {
	// The values come from an independent computation of the formulas in the documentation of MySQL, with the salt
	// 1 to 20 and the password "secret".
	salt := fakeSalt
	for plugin, want := range map[string]string{
		pluginNative:     "b32bb3a583e1340c0a1108d58b1be49781ad8c2f",
		pluginCachingSHA: "746ebe205d56a0707acb3e796e834e0dd7b1d61743b26bd5202c7a623230c7c9",
	} {
		got, ok := myScramble(plugin, "secret", salt, true)
		if !ok || hex.EncodeToString(got) != want {
			t.Errorf("%s: scramble = %x, want %s", plugin, got, want)
		}
		if empty, ok := myScramble(plugin, "", salt, true); !ok || len(empty) != 0 {
			t.Errorf("%s: an empty password sends nothing, got %x", plugin, empty)
		}
	}
	if _, ok := myScramble("sha256_password", "x", salt, true); ok {
		t.Error("a method this check does not speak was accepted")
	}
	if _, ok := myScramble(pluginNative, "secret", salt, false); ok {
		t.Error("mysql_native_password was answered although the old methods are not allowed")
	}
	if _, ok := myScramble(pluginCachingSHA, "secret", salt, false); !ok {
		t.Error("caching_sha2_password must work without the old methods")
	}
}

func TestMySQLRefusesTheOldMethodBeforeAnyHashIsSent(t *testing.T) {
	for name, f := range map[string]*fakeMySQL{
		"server and user native": {plugin: pluginNative, userPlug: pluginNative},
		"switch to native":       {plugin: pluginCachingSHA, userPlug: pluginNative},
	} {
		t.Run(name, func(t *testing.T) {
			f.user, f.pass = "probe", "s3cret"
			o := myStrictOpts(f.start(t), MailLogin{Username: "probe", Password: "s3cret"})
			o.Count = 1
			res, err := NewMySQL().Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 0 {
				t.Fatalf("result = %+v, err = %v, want a lost round with a note", res, err)
			}
			for _, want := range []string{"mysql_native_password", "SHA-1", "no password was sent", "caching_sha2_password", "allow the old sign-in methods"} {
				if !strings.Contains(res.Note, want) {
					t.Errorf("note = %q, want %q in it", res.Note, want)
				}
			}
		})
	}
}

func TestMySQLWithoutTheOldMethodsStillSignsInWithTheModernOne(t *testing.T) {
	// A server whose default is the old method, with a user that has the modern one: the check answers the modern way
	// from the start and the server asks for the switch it needs.
	f := &fakeMySQL{plugin: pluginNative, userPlug: pluginCachingSHA, user: "probe", pass: "s3cret"}
	o := myStrictOpts(f.start(t), MailLogin{Username: "probe", Password: "s3cret"})
	res, err := NewMySQL().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 2 || res.Note != "" {
		t.Fatalf("result = %+v, err = %v, want two measurements", res, err)
	}
}

func TestMySQLSignsInWithBothMethods(t *testing.T) {
	for name, f := range map[string]*fakeMySQL{
		"native":              {plugin: pluginNative},
		"caching fast":        {plugin: pluginCachingSHA},
		"caching full":        {plugin: pluginCachingSHA, full: true},
		"switch to native":    {plugin: pluginCachingSHA, userPlug: pluginNative},
		"switch to caching":   {plugin: pluginNative, userPlug: pluginCachingSHA},
		"switch, full, TLS":   {plugin: pluginNative, userPlug: pluginCachingSHA, full: true},
		"caching full + base": {plugin: pluginCachingSHA, full: true, database: "app"},
	} {
		t.Run(name, func(t *testing.T) {
			f.user, f.pass = "probe", "s3cret"
			o := myOpts(f.start(t), MailLogin{Username: "probe", Password: "s3cret"})
			if f.database != "" {
				o.Mail.Database = "app"
			}
			res, err := NewMySQL().Run(context.Background(), "127.0.0.1", o)
			if err != nil || res.Sent != 2 || len(res.RTTs) != 2 || res.Note != "" {
				t.Fatalf("result = %+v, err = %v, want two measurements", res, err)
			}
			for _, stage := range []string{StageGreeting, StageTLS, StageLogin} {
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

func TestMySQLRunsTheFirstQueryAfterTheSignIn(t *testing.T) {
	f := &fakeMySQL{plugin: pluginCachingSHA, user: "probe", pass: "s3cret"}
	o := myOpts(f.start(t), MailLogin{Username: "probe", Password: "s3cret", OpenMailbox: true})
	res, err := NewMySQL().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 2 || res.Note != "" {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if _, ok := res.Stages[StageWork]; !ok {
		t.Errorf("stages = %v, want the time of the query as work", res.Stages)
	}
	if _, _, q := f.snapshot(); len(q) != 2 || q[0] != "SELECT 1" {
		t.Errorf("queries = %v, want SELECT 1 once per sign-in", q)
	}
}

func TestMySQLHasNoDepthReady(t *testing.T) {
	f := &fakeMySQL{plugin: pluginNative, user: "probe", pass: "s3cret"}
	_, err := NewMySQL().Run(context.Background(), "127.0.0.1", myOpts(f.start(t), MailLogin{Depth: DepthReady}))
	if err == nil || !strings.Contains(err.Error(), "max_connect_errors") {
		t.Fatalf("err = %v, want the reason why MySQL has no depth ready", err)
	}
	if f.conns != 0 {
		t.Errorf("connections = %d, a refused check connects to nothing", f.conns)
	}
}

func TestMySQLRefusesWrongCredentialsAndPauses(t *testing.T) {
	f := &fakeMySQL{plugin: pluginCachingSHA, user: "probe", pass: "right"}
	o := myOpts(f.start(t), MailLogin{Username: "probe", Password: "wrong-pw", PauseAfterRefusal: 5 * time.Minute})
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	p := newMySQL(func() time.Time { return now })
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
	if f.conns != 1 {
		t.Errorf("connections = %d, the paused round must not connect", f.conns)
	}
}

func TestMySQLMeasuresTheRefusalOfWrongCredentials(t *testing.T) {
	for _, plugin := range []string{pluginNative, pluginCachingSHA} {
		for _, full := range []bool{false, true} {
			for _, with := range []string{RejectUnknownUser, RejectWrongPassword} {
				for _, mode := range []string{TLSStart, TLSNone} {
					if mode == TLSNone && with == RejectWrongPassword {
						continue // a wrong password for the real user is a secret and needs TLS
					}
					if plugin == pluginNative && full {
						continue
					}
					t.Run(plugin+" "+with+" "+mode, func(t *testing.T) {
						f := &fakeMySQL{plugin: plugin, full: full, user: "probe", pass: "s3cret"}
						o := myOpts(f.start(t), MailLogin{TLS: mode, Depth: DepthReject, RejectWith: with, Username: "probe", Password: "s3cret", InvalidUsername: "nobody-here"})
						res, err := NewMySQL().Run(context.Background(), "127.0.0.1", o)
						if err != nil || len(res.RTTs) != 2 || res.Note != "" {
							t.Fatalf("result = %+v, err = %v, want the two refusals as measurements", res, err)
						}
						if _, ok := res.Stages[StageLogin]; !ok {
							t.Errorf("stages = %v, want the time until the refusal as login", res.Stages)
						}
						users, passwords, _ := f.snapshot()
						for _, pw := range passwords {
							if strings.Contains(pw, "s3cret") {
								t.Errorf("the real password went to the server: %q", pw)
							}
						}
						for _, u := range users {
							if with == RejectUnknownUser && u != "nobody-here" {
								t.Errorf("user = %q, want the unknown user", u)
							}
							if with == RejectWrongPassword && u != "probe" {
								t.Errorf("user = %q, want the real user", u)
							}
						}
					})
				}
			}
		}
	}
}

func TestMySQLNoticesAServerThatAcceptsWrongCredentials(t *testing.T) {
	f := &fakeMySQL{plugin: pluginNative, acceptAll: true}
	o := myOpts(f.start(t), MailLogin{Depth: DepthReject, Username: "probe", Password: "x"})
	o.Count = 1
	res, err := NewMySQL().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "accepted the sign-in") {
		t.Fatalf("result = %+v, err = %v, want a lost round that says the server accepted wrong credentials", res, err)
	}
}

func TestMySQLWithoutTLSSendsNoPassword(t *testing.T) {
	f := &fakeMySQL{plugin: pluginCachingSHA, user: "probe", pass: "s3cret", noTLS: true}
	port := f.start(t)
	o := myOpts(port, MailLogin{Username: "probe", Password: "s3cret"})
	o.Count = 1
	res, err := NewMySQL().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "does not offer TLS") || !strings.Contains(res.Note, "no password was sent") {
		t.Fatalf("result = %+v, err = %v, want the note that the server offers no TLS", res, err)
	}
	if _, pw, _ := f.snapshot(); len(pw) != 0 {
		t.Errorf("%d passwords went to a server without TLS", len(pw))
	}
	_, err = NewMySQL().Run(context.Background(), "127.0.0.1", myOpts(port, MailLogin{TLS: TLSNone, Username: "probe", Password: "s3cret"}))
	if err == nil || !strings.Contains(err.Error(), "without encryption") {
		t.Fatalf("err = %v, want a refusal to send a password without encryption", err)
	}
	_, err = NewMySQL().Run(context.Background(), "127.0.0.1", myOpts(port, MailLogin{TLS: TLSImplicit}))
	if err == nil || !strings.Contains(err.Error(), "starttls, none") {
		t.Fatalf("err = %v, want the modes MySQL has", err)
	}
}

func TestMySQLExplainsTheErrorsOfTheServer(t *testing.T) {
	blocked := &fakeMySQL{blocked: true}
	o := myOpts(blocked.start(t), MailLogin{TLS: TLSNone, Depth: DepthReject})
	o.Count = 1
	res, err := NewMySQL().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "does not allow sign-ins from this machine") {
		t.Fatalf("host not allowed: result = %+v, err = %v", res, err)
	}
	f := &fakeMySQL{plugin: pluginNative, user: "probe", pass: "s3cret", database: "app"}
	o = myOpts(f.start(t), MailLogin{Username: "probe", Password: "s3cret", Database: "missing"})
	o.Count = 1
	res, err = NewMySQL().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, `database "missing" does not exist`) {
		t.Fatalf("unknown database: result = %+v, err = %v", res, err)
	}
}

func TestMySQLAgainstAServerThatIsNoMySQL(t *testing.T) {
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
				_, _ = c.Write([]byte("SSH-2.0-OpenSSH_9.6\r\n"))
				buf := make([]byte, 64)
				_, _ = c.Read(buf)
			}()
		}
	}()
	o := myOpts(ln.Addr().(*net.TCPAddr).Port, MailLogin{TLS: TLSNone, Depth: DepthReject})
	o.Count = 1
	res, err := NewMySQL().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || res.Note == "" {
		t.Fatalf("result = %+v, err = %v, want a lost round with a note", res, err)
	}
}
