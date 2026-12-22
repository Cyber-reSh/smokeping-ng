package probe

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePostgres is a PostgreSQL server for the tests. It speaks the start-up, the request for TLS, the three ways of
// asking for a password (clear text, md5 and SCRAM-SHA-256), the first query and the errors a real server sends.
type fakePostgres struct {
	auth     string // "scram", "md5", "clear" or "trust"
	noTLS    bool   // answers N to the request for TLS
	user     string
	pass     string
	database string // the database that exists; empty accepts every name
	hba      bool   // refuses with "no pg_hba.conf entry"
	mu       sync.Mutex
	users    []string // the user name of every start-up message
	dbs      []string
	secrets  []string // every password message, as the server read it
	queries  []string
	sslReqs  int
	conns    int
}

func (f *fakePostgres) snapshot() (users, secrets, queries []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.users...), append([]string(nil), f.secrets...), append([]string(nil), f.queries...)
}

func (f *fakePostgres) start(t *testing.T) int {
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

func pgFrame(typ byte, body []byte) []byte {
	var b bytes.Buffer
	if typ != 0 {
		b.WriteByte(typ)
	}
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(body)+4))
	b.Write(n[:])
	b.Write(body)
	return b.Bytes()
}

func pgAuthMsg(code uint32, extra ...byte) []byte {
	var c [4]byte
	binary.BigEndian.PutUint32(c[:], code)
	return pgFrame('R', append(c[:], extra...))
}

func pgErrorMsg(code, message string) []byte {
	return pgFrame('E', []byte("SFATAL\x00C"+code+"\x00M"+message+"\x00\x00"))
}

// readFront reads a message of the client; a zero type means the start-up form.
func readFront(r io.Reader, startup bool) (byte, []byte, error) {
	var typ byte
	if !startup {
		var b [1]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, nil, err
		}
		typ = b[0]
	}
	var n [4]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return 0, nil, err
	}
	body := make([]byte, int(binary.BigEndian.Uint32(n[:]))-4)
	_, err := io.ReadFull(r, body)
	return typ, body, err
}

func (f *fakePostgres) serve(t *testing.T, raw net.Conn) {
	defer raw.Close()
	var conn net.Conn = raw
	_, body, err := readFront(conn, true)
	if err != nil {
		return
	}
	if len(body) == 4 && binary.BigEndian.Uint32(body) == pgSSLRequest {
		f.mu.Lock()
		f.sslReqs++
		f.mu.Unlock()
		if f.noTLS {
			_, _ = conn.Write([]byte("N"))
		} else {
			_, _ = conn.Write([]byte("S"))
			conn = pgTLSServer(t, conn)
			if conn == nil {
				return
			}
		}
		if _, body, err = readFront(conn, true); err != nil {
			return
		}
	}
	params := strings.Split(string(body[4:]), "\x00")
	var user, db string
	for i := 0; i+1 < len(params); i += 2 {
		switch params[i] {
		case "user":
			user = params[i+1]
		case "database":
			db = params[i+1]
		}
	}
	f.mu.Lock()
	f.users = append(f.users, user)
	f.dbs = append(f.dbs, db)
	f.mu.Unlock()
	if f.hba {
		_, _ = conn.Write(pgErrorMsg("28000", `no pg_hba.conf entry for host "127.0.0.1", user "`+user+`", no encryption`))
		return
	}
	if f.auth != "trust" && user != f.user {
		// A real server hides that the user is unknown: it asks for a password and refuses it.
		f.askAndRefuse(conn, user)
		return
	}
	ok := false
	switch f.auth {
	case "trust":
		ok = true
	case "clear":
		_, _ = conn.Write(pgAuthMsg(pgAuthCleartx))
		typ, b, err := readFront(conn, false)
		if err != nil || typ != 'p' {
			return
		}
		f.record(string(bytes.TrimRight(b, "\x00")))
		ok = string(bytes.TrimRight(b, "\x00")) == f.pass
	case "md5":
		salt := []byte{1, 2, 3, 4}
		_, _ = conn.Write(pgAuthMsg(pgAuthMD5, salt...))
		typ, b, err := readFront(conn, false)
		if err != nil || typ != 'p' {
			return
		}
		f.record(string(bytes.TrimRight(b, "\x00")))
		ok = string(bytes.TrimRight(b, "\x00")) == pgMD5Password(f.user, f.pass, salt)
	case "scram":
		ok = f.scram(conn, f.pass)
	}
	if !ok {
		_, _ = conn.Write(pgErrorMsg("28P01", `password authentication failed for user "`+user+`"`))
		return
	}
	if f.database != "" && db != f.database {
		_, _ = conn.Write(pgAuthMsg(pgAuthOK))
		_, _ = conn.Write(pgErrorMsg("3D000", `database "`+db+`" does not exist`))
		return
	}
	out := pgAuthMsg(pgAuthOK)
	out = append(out, pgFrame('S', []byte("server_version\x0017.0\x00"))...)
	out = append(out, pgFrame('K', []byte{0, 0, 0, 1, 0, 0, 0, 2})...)
	out = append(out, pgFrame('Z', []byte{'I'})...)
	_, _ = conn.Write(out)
	for {
		typ, b, err := readFront(conn, false)
		if err != nil || typ == 'X' {
			return
		}
		if typ == 'Q' {
			f.mu.Lock()
			f.queries = append(f.queries, string(bytes.TrimRight(b, "\x00")))
			f.mu.Unlock()
			reply := pgFrame('T', []byte{0, 1, '?', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 23, 0, 4, 255, 255, 255, 255, 0, 0})
			reply = append(reply, pgFrame('D', []byte{0, 1, 0, 0, 0, 1, '1'})...)
			reply = append(reply, pgFrame('C', []byte("SELECT 1\x00"))...)
			reply = append(reply, pgFrame('Z', []byte{'I'})...)
			_, _ = conn.Write(reply)
		}
	}
}

func (f *fakePostgres) record(secret string) {
	f.mu.Lock()
	f.secrets = append(f.secrets, secret)
	f.mu.Unlock()
}

// askAndRefuse asks for a password of the kind the server uses and refuses whatever comes.
func (f *fakePostgres) askAndRefuse(conn net.Conn, user string) {
	switch f.auth {
	case "scram":
		f.scram(conn, "a password nobody has")
	case "md5":
		_, _ = conn.Write(pgAuthMsg(pgAuthMD5, 9, 9, 9, 9))
		if typ, b, err := readFront(conn, false); err == nil && typ == 'p' {
			f.record(string(bytes.TrimRight(b, "\x00")))
		}
	default:
		_, _ = conn.Write(pgAuthMsg(pgAuthCleartx))
		if typ, b, err := readFront(conn, false); err == nil && typ == 'p' {
			f.record(string(bytes.TrimRight(b, "\x00")))
		}
	}
	_, _ = conn.Write(pgErrorMsg("28P01", `password authentication failed for user "`+user+`"`))
}

// scram plays the server side of SCRAM-SHA-256 against the password and says whether the client knew it.
func (f *fakePostgres) scram(conn net.Conn, password string) bool {
	_, _ = conn.Write(pgAuthMsg(pgAuthSASL, []byte("SCRAM-SHA-256\x00\x00")...))
	typ, b, err := readFront(conn, false)
	if err != nil || typ != 'p' { // a client that stops here (the depth ready) sends Terminate
		return false
	}
	i := bytes.IndexByte(b, 0)
	first := string(b[i+1+4:]) // after the name of the method and the length
	f.record(first)
	bare := strings.TrimPrefix(first, "n,,")
	var clientNonce string
	for _, p := range strings.Split(bare, ",") {
		if strings.HasPrefix(p, "r=") {
			clientNonce = p[2:]
		}
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	extra := make([]byte, 6)
	_, _ = rand.Read(extra)
	nonce := clientNonce + base64.StdEncoding.EncodeToString(extra)
	serverFirst := "r=" + nonce + ",s=" + base64.StdEncoding.EncodeToString(salt) + ",i=4096"
	_, _ = conn.Write(pgAuthMsg(pgAuthSASLCon, []byte(serverFirst)...))
	typ, b, err = readFront(conn, false)
	if err != nil || typ != 'p' {
		return false
	}
	final := string(b)
	f.record(final)
	proofAt := strings.Index(final, ",p=")
	if proofAt < 0 {
		return false
	}
	withoutProof := final[:proofAt]
	proof, _ := base64.StdEncoding.DecodeString(final[proofAt+3:])
	salted, _ := pbkdf2.Key(sha256.New, password, salt, 4096, 32)
	mac := func(key []byte, msg string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	stored := sha256.Sum256(mac(salted, "Client Key"))
	authMessage := bare + "," + serverFirst + "," + withoutProof
	sig := mac(stored[:], authMessage)
	key := make([]byte, len(proof))
	for i := range proof {
		key[i] = proof[i] ^ sig[i]
	}
	if got := sha256.Sum256(key); !hmac.Equal(got[:], stored[:]) {
		return false
	}
	serverSig := mac(mac(salted, "Server Key"), authMessage)
	_, _ = conn.Write(pgAuthMsg(pgAuthSASLEnd, []byte("v="+base64.StdEncoding.EncodeToString(serverSig))...))
	return true
}

// pgOpts builds the options of a check that may use the old sign-in methods, so that the tests of the protocol can run
// against a server with md5 passwords; the tests of the refusal use pgStrictOpts.
func pgOpts(port int, m MailLogin) Options {
	m.LegacyLogin = true
	return pgStrictOpts(port, m)
}

func pgStrictOpts(port int, m MailLogin) Options {
	m.Port = port
	if m.TLS == "" {
		m.TLS = TLSStart
	}
	return Options{Count: 2, Timeout: 2 * time.Second, Mail: &m}
}

func TestSCRAMAnswersTheExampleOfRFC7677(t *testing.T) {
	c := &scramClient{nonce: "rOprNGfwEbeRWgbNEkqO"}
	if got := c.first(); got != "n,,n=,r=rOprNGfwEbeRWgbNEkqO" {
		t.Fatalf("first message = %q", got)
	}
	// PostgreSQL sends an empty user name in the message; the example of the RFC has one, so the message of the
	// check differs from it. The proof depends on the whole text, so the vector uses the form of the RFC.
	c.firstBare = "n=user,r=rOprNGfwEbeRWgbNEkqO"
	serverFirst := "r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096"
	final, err := c.final("pencil", serverFirst)
	if err != nil {
		t.Fatal(err)
	}
	want := "c=biws,r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,p=dHzbZapWIk4jUhN+Ute9ytag9zjfMHgsqmmiz7AndVQ="
	if final != want {
		t.Errorf("final message = %q, want %q", final, want)
	}
	if !c.verify("v=6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl95G4=") {
		t.Error("the signature of the server from the RFC was not accepted")
	}
	if c.verify("v=" + base64.StdEncoding.EncodeToString([]byte("not the signature of this exchange!!"))) {
		t.Error("a wrong signature was accepted")
	}
}

func TestSCRAMRefusesWhatCannotBeRight(t *testing.T) {
	for name, serverFirst := range map[string]string{
		"a nonce that does not extend ours": "r=other,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096",
		"a nonce without an extension":      "r=abc,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096",
		"no salt":                           "r=abcdef,s=,i=4096",
		"too many rounds":                   "r=abcdef,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=99999999",
		"no rounds":                         "r=abcdef,s=W22ZaJ0SNY7soEsUEjb6gQ==",
	} {
		c := &scramClient{nonce: "abc"}
		c.first()
		if _, err := c.final("pw", serverFirst); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestPostgresSignsInWithEveryMethod(t *testing.T) {
	for _, auth := range []string{"scram", "md5", "clear"} {
		for _, mode := range []string{TLSStart, TLSNone} {
			t.Run(auth+" "+mode, func(t *testing.T) {
				f := &fakePostgres{auth: auth, user: "probe", pass: "s3cret"}
				o := pgOpts(f.start(t), MailLogin{TLS: mode, Username: "probe", Password: "s3cret"})
				if mode == TLSNone {
					o.Mail.Depth = DepthReady
				}
				res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o)
				if err != nil || res.Sent != 2 || len(res.RTTs) != 2 || res.Note != "" {
					t.Fatalf("result = %+v, err = %v, want two measurements", res, err)
				}
				if mode == TLSStart {
					for _, stage := range []string{StageSetup, StageTLS, StageLogin} {
						if _, ok := res.Stages[stage]; !ok {
							t.Errorf("stages = %v, want %q", res.Stages, stage)
						}
					}
					if res.CertExpires.IsZero() {
						t.Error("the end of the certificate is missing")
					}
				}
			})
		}
	}
}

func TestPostgresRefusesTheMD5PasswordUnlessTheOldMethodsAreAllowed(t *testing.T) {
	f := &fakePostgres{auth: "md5", user: "probe", pass: "s3cret"}
	port := f.start(t)
	o := pgStrictOpts(port, MailLogin{Username: "probe", Password: "s3cret"})
	o.Count = 1
	res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 {
		t.Fatalf("result = %+v, err = %v, want a lost round with a note", res, err)
	}
	for _, want := range []string{"md5", "MD5", "no password was sent", "scram-sha-256", "allow the old sign-in methods"} {
		if !strings.Contains(res.Note, want) {
			t.Errorf("note = %q, want %q in it", res.Note, want)
		}
	}
	if _, got, _ := f.snapshot(); len(got) != 0 {
		t.Errorf("%d passwords reached the server although the md5 form was refused", len(got))
	}
	// The depth ready sends no password, so the old method is no reason to refuse it.
	o = pgStrictOpts(port, MailLogin{Depth: DepthReady})
	o.Count = 1
	if res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o); err != nil || len(res.RTTs) != 1 || res.Note != "" {
		t.Errorf("depth ready: result = %+v, err = %v, want one measurement", res, err)
	}
	// SCRAM works without the allowance.
	g := &fakePostgres{auth: "scram", user: "probe", pass: "s3cret"}
	o = pgStrictOpts(g.start(t), MailLogin{Username: "probe", Password: "s3cret"})
	if res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o); err != nil || len(res.RTTs) != 2 || res.Note != "" {
		t.Errorf("scram: result = %+v, err = %v, want two measurements", res, err)
	}
}

func TestPostgresRunsTheFirstQueryAfterTheSignIn(t *testing.T) {
	f := &fakePostgres{auth: "scram", user: "probe", pass: "s3cret", database: "app"}
	o := pgOpts(f.start(t), MailLogin{Username: "probe", Password: "s3cret", Database: "app", OpenMailbox: true})
	res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o)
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

func TestPostgresDatabaseDefaultsToTheUserAndMissingOnesAreSaid(t *testing.T) {
	f := &fakePostgres{auth: "scram", user: "probe", pass: "s3cret", database: "probe"}
	port := f.start(t)
	res, err := NewPostgres().Run(context.Background(), "127.0.0.1", pgOpts(port, MailLogin{Username: "probe", Password: "s3cret"}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("result = %+v, err = %v, want the database named like the user", res, err)
	}
	o := pgOpts(port, MailLogin{Username: "probe", Password: "s3cret", Database: "missing"})
	o.Count = 1
	res, err = NewPostgres().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, `database "missing" does not exist`) || !strings.Contains(res.Note, "accepted") {
		t.Fatalf("result = %+v, err = %v, want the note that the sign-in worked but the database is missing", res, err)
	}
}

func TestPostgresReadyStopsAtTheRequestForAPassword(t *testing.T) {
	for _, auth := range []string{"scram", "md5", "clear", "trust"} {
		t.Run(auth, func(t *testing.T) {
			f := &fakePostgres{auth: auth, user: "probe", pass: "s3cret"}
			o := pgOpts(f.start(t), MailLogin{Depth: DepthReady, Username: "probe", Password: "s3cret"})
			res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 2 || res.Note != "" {
				t.Fatalf("result = %+v, err = %v, want two ready measurements", res, err)
			}
			if _, ok := res.Stages[StageLogin]; ok {
				t.Errorf("stages = %v, a ready check has no login stage", res.Stages)
			}
			if _, secrets, _ := f.snapshot(); len(secrets) != 0 {
				t.Errorf("a ready check sent %d answers to the request for a password", len(secrets))
			}
		})
	}
}

func TestPostgresRefusesWrongCredentialsAndPauses(t *testing.T) {
	f := &fakePostgres{auth: "scram", user: "probe", pass: "right"}
	o := pgOpts(f.start(t), MailLogin{Username: "probe", Password: "wrong-pw", PauseAfterRefusal: 5 * time.Minute})
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	p := newPostgres(func() time.Time { return now })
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

func TestPostgresMeasuresTheRefusalOfWrongCredentials(t *testing.T) {
	for _, auth := range []string{"scram", "md5", "clear"} {
		for _, with := range []string{RejectUnknownUser, RejectWrongPassword} {
			t.Run(auth+" "+with, func(t *testing.T) {
				f := &fakePostgres{auth: auth, user: "probe", pass: "s3cret"}
				o := pgOpts(f.start(t), MailLogin{Depth: DepthReject, RejectWith: with, Username: "probe", Password: "s3cret", InvalidUsername: "nobody-here"})
				res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o)
				if err != nil || len(res.RTTs) != 2 || res.Note != "" {
					t.Fatalf("result = %+v, err = %v, want the two refusals as measurements", res, err)
				}
				if _, ok := res.Stages[StageLogin]; !ok {
					t.Errorf("stages = %v, want the time until the refusal as login", res.Stages)
				}
				users, secrets, _ := f.snapshot()
				for _, s := range secrets {
					if strings.Contains(s, "s3cret") {
						t.Errorf("the real password went to the server: %q", s)
					}
				}
				for _, u := range users {
					if with == RejectUnknownUser && u != "nobody-here" {
						t.Errorf("user = %q, want the unknown user", u)
					}
					if with == RejectWrongPassword && u != "probe" {
						t.Errorf("user = %q, want the real user with the wrong password", u)
					}
				}
			})
		}
	}
}

func TestPostgresNoticesAServerThatNeedsNoPassword(t *testing.T) {
	f := &fakePostgres{auth: "trust"}
	o := pgOpts(f.start(t), MailLogin{Depth: DepthReject, Username: "probe", Password: "x"})
	o.Count = 1
	res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "accepted the sign-in") {
		t.Fatalf("result = %+v, err = %v, want a lost round that says the server accepted wrong credentials", res, err)
	}
}

func TestPostgresWithoutTLSSendsNoPassword(t *testing.T) {
	f := &fakePostgres{auth: "scram", user: "probe", pass: "s3cret", noTLS: true}
	port := f.start(t)
	o := pgOpts(port, MailLogin{Username: "probe", Password: "s3cret"})
	o.Count = 1
	res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "does not offer TLS") || !strings.Contains(res.Note, "no password was sent") {
		t.Fatalf("result = %+v, err = %v, want the note that the server offers no TLS", res, err)
	}
	if _, secrets, _ := f.snapshot(); len(secrets) != 0 {
		t.Errorf("%d answers went to a server without TLS", len(secrets))
	}
	_, err = NewPostgres().Run(context.Background(), "127.0.0.1", pgOpts(port, MailLogin{TLS: TLSNone, Username: "probe", Password: "s3cret"}))
	if err == nil || !strings.Contains(err.Error(), "without encryption") {
		t.Fatalf("err = %v, want a refusal to send a password without encryption", err)
	}
	_, err = NewPostgres().Run(context.Background(), "127.0.0.1", pgOpts(port, MailLogin{TLS: TLSImplicit, Depth: DepthReady}))
	if err == nil || !strings.Contains(err.Error(), "starttls, none") {
		t.Fatalf("err = %v, want the modes PostgreSQL has", err)
	}
}

func TestPostgresExplainsAnAddressThatIsNotAllowed(t *testing.T) {
	f := &fakePostgres{auth: "scram", user: "probe", pass: "s3cret", hba: true}
	port := f.start(t)
	for _, depth := range []string{DepthLogin, DepthReject} {
		o := pgOpts(port, MailLogin{TLS: TLSNone, Depth: depth, Username: "probe", Password: "s3cret"})
		if depth == DepthLogin {
			o.Mail.TLS = TLSStart
		}
		o.Count = 1
		res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o)
		if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "pg_hba.conf") {
			t.Fatalf("%s: result = %+v, err = %v, want the note about pg_hba.conf and no measurement", depth, res, err)
		}
	}
}

func TestPostgresAgainstAServerThatIsNoPostgres(t *testing.T) {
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
				// Closing with unread bytes would reset the connection and could take the answer with it.
				_ = c.(*net.TCPConn).CloseWrite()
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	o := pgOpts(ln.Addr().(*net.TCPAddr).Port, MailLogin{TLS: TLSNone, Depth: DepthReady})
	o.Count = 1
	res, err := NewPostgres().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "does not understand") {
		t.Fatalf("result = %+v, err = %v, want the note that the answer is not PostgreSQL", res, err)
	}
}
