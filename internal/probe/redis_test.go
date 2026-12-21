package probe

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRedis is a Redis server for the tests: it reads commands in the protocol format, knows PING, AUTH and QUIT and
// records every command with its arguments.
type fakeRedis struct {
	implicit bool   // TLS from the first byte
	user     string // empty: the legacy form AUTH password
	pass     string // empty: the server needs no password
	legacy   bool   // a server before version 6 that knows only AUTH password
	mu       sync.Mutex
	seen     [][]string
	conns    int
}

func (f *fakeRedis) commands() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.seen...)
}

func (f *fakeRedis) start(t *testing.T) int {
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

// readCommand reads one array of bulk strings.
func readCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "*")))
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, n)
	for i := 0; i < n; i++ {
		head, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(head, "$")))
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func (f *fakeRedis) serve(raw net.Conn, cfg *tls.Config) {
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
	authed := f.pass == ""
	for {
		args, err := readCommand(r)
		if err != nil {
			return
		}
		f.mu.Lock()
		f.seen = append(f.seen, args)
		f.mu.Unlock()
		switch strings.ToUpper(args[0]) {
		case "PING":
			if !authed {
				say("-NOAUTH Authentication required.")
				continue
			}
			say("+PONG")
		case "AUTH":
			switch {
			case f.pass == "":
				say("-ERR AUTH <password> called without any password configured for the default user. Are you sure your configuration is correct?")
			case f.legacy && len(args) != 2:
				say("-ERR wrong number of arguments for 'auth' command")
			case len(args) == 2 && f.user == "" && args[1] == f.pass:
				authed = true
				say("+OK")
			case len(args) == 3 && args[1] == f.user && args[2] == f.pass:
				authed = true
				say("+OK")
			case len(args) == 2:
				say("-ERR invalid password")
			default:
				say("-WRONGPASS invalid username-password pair or user is disabled.")
			}
		case "QUIT":
			say("+OK")
			return
		default:
			say("-ERR unknown command")
		}
	}
}

func redisOpts(port int, m MailLogin) Options { return lineOpts(port, m) }

func TestRedisSignsInAndShowsTheStages(t *testing.T) {
	for _, mode := range []string{TLSImplicit, TLSNone} {
		t.Run(mode, func(t *testing.T) {
			f := &fakeRedis{implicit: mode == TLSImplicit, user: "probe", pass: "s3cret"}
			o := redisOpts(f.start(t), MailLogin{TLS: mode, Username: "probe", Password: "s3cret", Depth: DepthLogin})
			if mode == TLSNone {
				o.Mail.Depth = DepthReady // a password never goes out in the clear
			}
			res, err := NewRedis().Run(context.Background(), "127.0.0.1", o)
			if err != nil || res.Sent != 2 || len(res.RTTs) != 2 || res.Note != "" {
				t.Fatalf("result = %+v, err = %v, want two measurements", res, err)
			}
			want := []string{StageLogin}
			if mode == TLSNone {
				want = []string{StageSetup}
			} else if res.CertExpires.IsZero() {
				t.Error("the end of the certificate is missing")
			}
			for _, stage := range want {
				if _, ok := res.Stages[stage]; !ok {
					t.Errorf("stages = %v, want %q", res.Stages, stage)
				}
			}
		})
	}
}

func TestRedisLegacyFormWithoutAUserName(t *testing.T) {
	f := &fakeRedis{implicit: true, pass: "s3cret"}
	o := redisOpts(f.start(t), MailLogin{Password: "s3cret"}) // no user name: AUTH password
	res, err := NewRedis().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 2 || res.Note != "" {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if first := f.commands()[0]; len(first) != 2 || first[0] != "AUTH" {
		t.Errorf("first command = %v, want AUTH with the password only", first)
	}
}

func TestRedisPingAfterTheSignIn(t *testing.T) {
	f := &fakeRedis{implicit: true, user: "probe", pass: "s3cret"}
	o := redisOpts(f.start(t), MailLogin{Username: "probe", Password: "s3cret", OpenMailbox: true})
	res, err := NewRedis().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if _, ok := res.Stages[StageWork]; !ok {
		t.Errorf("stages = %v, want the time of PING as work", res.Stages)
	}
}

func TestRedisReadyNeedsNoPasswordEvenWhenTheServerAsksForOne(t *testing.T) {
	f := &fakeRedis{implicit: true, user: "probe", pass: "s3cret"}
	o := redisOpts(f.start(t), MailLogin{Depth: DepthReady, Username: "probe", Password: "s3cret"})
	res, err := NewRedis().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 2 || res.Note != "" {
		t.Fatalf("result = %+v, err = %v, want two ready measurements although PING gets NOAUTH", res, err)
	}
	for _, c := range f.commands() {
		if c[0] == "AUTH" {
			t.Errorf("a ready check sent %v", c)
		}
	}
	if _, ok := res.Stages[StageLogin]; ok {
		t.Errorf("stages = %v, a ready check has no login stage", res.Stages)
	}
}

func TestRedisRefusesWrongCredentialsAndPauses(t *testing.T) {
	f := &fakeRedis{implicit: true, user: "probe", pass: "right"}
	o := redisOpts(f.start(t), MailLogin{Username: "probe", Password: "wrong-pw", PauseAfterRefusal: 5 * time.Minute})
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	p := newRedis(func() time.Time { return now })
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

func TestRedisMeasuresTheRefusalOfWrongCredentials(t *testing.T) {
	for _, with := range []string{RejectUnknownUser, RejectWrongPassword} {
		t.Run(with, func(t *testing.T) {
			f := &fakeRedis{implicit: true, user: "probe", pass: "s3cret"}
			o := redisOpts(f.start(t), MailLogin{Depth: DepthReject, RejectWith: with, Username: "probe", Password: "s3cret", InvalidUsername: "nobody-here"})
			res, err := NewRedis().Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 2 || res.Note != "" {
				t.Fatalf("result = %+v, err = %v, want the two refusals as measurements", res, err)
			}
			if _, ok := res.Stages[StageLogin]; !ok {
				t.Errorf("stages = %v, want the time until the refusal as login", res.Stages)
			}
			for _, c := range f.commands() {
				all := strings.Join(c, " ")
				if strings.Contains(all, "s3cret") {
					t.Errorf("the real password went to the server: %v", c)
				}
				if with == RejectUnknownUser && strings.Contains(all, "probe") {
					t.Errorf("the real user name went to the server: %v", c)
				}
				if with == RejectUnknownUser && c[0] == "AUTH" && c[1] != "nobody-here" {
					t.Errorf("unknown user = %q, want the configured name", c[1])
				}
			}
		})
	}
}

func TestRedisOldServerRefusesAUserNameWithAnExplanation(t *testing.T) {
	f := &fakeRedis{implicit: true, pass: "s3cret", legacy: true}
	o := redisOpts(f.start(t), MailLogin{Depth: DepthReject, Password: "x"})
	o.Count = 1
	res, err := NewRedis().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "older than Redis 6") {
		t.Fatalf("result = %+v, err = %v, want the hint for old servers", res, err)
	}
	o.Mail.RejectWith = RejectWrongPassword // no user name: the legacy form
	res, err = NewRedis().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 1 || res.Note != "" {
		t.Fatalf("result = %+v, err = %v, want the refusal of AUTH password as a measurement", res, err)
	}
}

func TestRedisNoticesAServerWithoutAPassword(t *testing.T) {
	f := &fakeRedis{implicit: true}
	o := redisOpts(f.start(t), MailLogin{Username: "probe", Password: "x"})
	o.Count = 1
	res, err := NewRedis().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "no password") {
		t.Fatalf("result = %+v, err = %v, want the note that the server has no password", res, err)
	}
}

func TestRedisSendsNoSecretWithoutEncryptionAndKnowsNoStartTLS(t *testing.T) {
	f := &fakeRedis{user: "u", pass: "p"}
	port := f.start(t)
	_, err := NewRedis().Run(context.Background(), "127.0.0.1", redisOpts(port, MailLogin{TLS: TLSNone, Username: "u", Password: "p"}))
	if err == nil || !strings.Contains(err.Error(), "without encryption") {
		t.Fatalf("err = %v, want a refusal to send a password without encryption", err)
	}
	_, err = NewRedis().Run(context.Background(), "127.0.0.1", redisOpts(port, MailLogin{TLS: TLSStart, Depth: DepthReady}))
	if err == nil || !strings.Contains(err.Error(), "implicit, none") {
		t.Fatalf("err = %v, want the modes Redis has", err)
	}
	if n := len(f.commands()); n != 0 {
		t.Errorf("%d commands reached the server, a refused check connects to nothing", n)
	}
	// Wrong credentials of an unknown user carry no secret and may go without encryption.
	res, err := NewRedis().Run(context.Background(), "127.0.0.1", redisOpts(port, MailLogin{TLS: TLSNone, Depth: DepthReject}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("result = %+v, err = %v, want the refusal measured in the clear", res, err)
	}
}

func TestRedisAgainstAServerThatIsNoRedis(t *testing.T) {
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
			buf := make([]byte, 64)
			_, _ = c.Read(buf) // take the command first: closing with unread data would reset the connection
			_, _ = c.Write([]byte("SSH-2.0-OpenSSH_9.6\r\n"))
			c.Close()
		}
	}()
	o := redisOpts(ln.Addr().(*net.TCPAddr).Port, MailLogin{TLS: TLSNone, Depth: DepthReady})
	o.Count = 1
	res, err := NewRedis().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "does not understand") {
		t.Fatalf("result = %+v, err = %v, want the note that the answer is not Redis", res, err)
	}
}
