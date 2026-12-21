package probe

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// fakeSSHServer is an SSH server for the tests: it knows one user, signs in by password or keyboard-interactive,
// answers the sftp subsystem and records every user name it was asked about.
type fakeSSHServer struct {
	user, pass   string
	open         bool          // accepts every credential
	noSFTP       bool          // refuses the sftp subsystem
	delay        time.Duration // how long it takes to refuse
	keyboardOnly bool
	fingerprint  string

	mu       sync.Mutex
	users    []string
	secrets  []string
	conns    int
	requests []string
}

func (f *fakeSSHServer) tried() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.users...)
}

func (f *fakeSSHServer) passwords() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.secrets...)
}

func (f *fakeSSHServer) start(t *testing.T) int {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	f.fingerprint = ssh.FingerprintSHA256(signer.PublicKey())
	cfg := &ssh.ServerConfig{}
	check := func(user, pass string) error {
		f.mu.Lock()
		f.users = append(f.users, user)
		f.secrets = append(f.secrets, pass)
		f.mu.Unlock()
		if f.open || (user == f.user && pass == f.pass) {
			return nil
		}
		time.Sleep(f.delay)
		return errAuth
	}
	if !f.keyboardOnly {
		cfg.PasswordCallback = func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			return nil, check(c.User(), string(pass))
		}
	}
	cfg.KeyboardInteractiveCallback = func(c ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
		answers, err := ask(c.User(), "", []string{"Password: "}, []bool{false})
		if err != nil || len(answers) != 1 {
			return nil, errAuth
		}
		return nil, check(c.User(), answers[0])
	}
	cfg.AddHostKey(signer)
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
			go f.serve(conn, cfg)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

var errAuth = &net.OpError{Op: "auth", Err: errString("permission denied")}

type errString string

func (e errString) Error() string { return string(e) }

func (f *fakeSSHServer) serve(conn net.Conn, cfg *ssh.ServerConfig) {
	defer conn.Close()
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "no")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			return
		}
		go f.session(ch, creqs)
	}
}

func (f *fakeSSHServer) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "subsystem" || f.noSFTP || !strings.Contains(string(req.Payload), "sftp") {
			_ = req.Reply(false, nil)
			continue
		}
		_ = req.Reply(true, nil)
		for {
			typ, body, err := sftpRead(ch)
			if err != nil {
				return
			}
			f.mu.Lock()
			f.requests = append(f.requests, string(rune('0'+typ/10))+string(rune('0'+typ%10)))
			f.mu.Unlock()
			switch typ {
			case sftpInit:
				_ = sftpSend(ch, sftpVersion, 3, nil)
			case sftpRealpath:
				id := body[:4]
				reply := append([]byte{sftpName}, id...)
				reply = append(reply, 0, 0, 0, 1)
				reply = append(reply, sftpString("/home/probe")...)
				reply = append(reply, sftpString("/home/probe")...)
				reply = append(reply, 0, 0, 0, 0)
				out := make([]byte, 4)
				out[3] = byte(len(reply))
				_, _ = ch.Write(append(out, reply...))
			}
		}
	}
}

func sshOpts(port int, m MailLogin) Options {
	m.Port = port
	return Options{Count: 2, Timeout: 3 * time.Second, Mail: &m}
}

func TestSSHSignInShowsTheStages(t *testing.T) {
	srv := &fakeSSHServer{user: "probe", pass: "right"}
	port := srv.start(t)
	p := newSSH(time.Now, false)
	res, err := p.Run(context.Background(), "127.0.0.1", sshOpts(port, MailLogin{Username: "probe", Password: "right"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.RTTs) != 2 || res.Note != "" {
		t.Fatalf("want two answered sign-ins, got %+v", res)
	}
	for _, stage := range []string{StageConnect, StageGreeting, StageSetup, StageLogin} {
		if _, ok := res.Stages[stage]; !ok {
			t.Errorf("stage %s missing in %v", stage, res.Stages)
		}
	}
	if _, ok := res.Stages[StageWork]; ok {
		t.Error("an SSH check has no work stage")
	}
}

func TestSSHReadyStopsBeforeTheSignInAndSendsNothing(t *testing.T) {
	srv := &fakeSSHServer{user: "probe", pass: "right"}
	port := srv.start(t)
	p := newSSH(time.Now, false)
	res, err := p.Run(context.Background(), "127.0.0.1", sshOpts(port, MailLogin{Depth: DepthReady, Username: "probe", Password: "right"}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("ready: %+v, %v", res, err)
	}
	if _, ok := res.Stages[StageLogin]; ok {
		t.Error("ready has no sign-in stage")
	}
	if got := srv.passwords(); len(got) != 0 {
		t.Errorf("no password may reach the server at the depth ready, got %v", got)
	}
}

func TestSSHRefusalOfRealCredentialsIsLostAndPauses(t *testing.T) {
	srv := &fakeSSHServer{user: "probe", pass: "right"}
	port := srv.start(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	p := newSSH(func() time.Time { return now }, false)
	o := sshOpts(port, MailLogin{Username: "probe", Password: "wrong", PauseAfterRefusal: time.Hour})
	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "refused the sign-in for probe") {
		t.Fatalf("want a refusal note, got %+v, %v", res, err)
	}
	if strings.Contains(res.Note, "wrong") && strings.Contains(res.Note, "password wrong") {
		t.Errorf("the note must not repeat the password: %q", res.Note)
	}
	if _, err := p.Run(context.Background(), "127.0.0.1", o); err == nil || !strings.Contains(err.Error(), "paused") {
		t.Errorf("the next round must be paused, got %v", err)
	}
}

func TestSSHRejectMeasuresTheRefusal(t *testing.T) {
	for _, with := range []string{RejectUnknownUser, RejectWrongPassword} {
		t.Run(with, func(t *testing.T) {
			srv := &fakeSSHServer{user: "probe", pass: "right", delay: 60 * time.Millisecond}
			port := srv.start(t)
			p := newSSH(time.Now, false)
			o := sshOpts(port, MailLogin{Depth: DepthReject, RejectWith: with, Username: "probe", Password: "right", InvalidUsername: "nobody"})
			o.Count = 1
			res, err := p.Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 1 || res.Note != "" {
				t.Fatalf("a refusal is the measurement: %+v, %v", res, err)
			}
			if res.RTTs[0] < 50*time.Millisecond {
				t.Errorf("the time must cover the delay of the server, got %v", res.RTTs[0])
			}
			if res.Stages[StageLogin] < 50*time.Millisecond {
				t.Errorf("the login stage must carry the delay, got %v", res.Stages)
			}
			users := srv.tried()
			if len(users) != 1 {
				t.Fatalf("one sign-in per round, got %v", users)
			}
			if with == RejectUnknownUser && users[0] != "nobody" {
				t.Errorf("an unknown user must be used, got %q", users[0])
			}
			if with == RejectWrongPassword && users[0] != "probe" {
				t.Errorf("the user of the check must be used, got %q", users[0])
			}
			for _, pw := range srv.passwords() {
				if pw == "right" {
					t.Error("the real password must never be sent for a wrong sign-in")
				}
			}
		})
	}
}

func TestSSHServerThatAcceptsWrongCredentialsIsNoticed(t *testing.T) {
	srv := &fakeSSHServer{open: true}
	port := srv.start(t)
	p := newSSH(time.Now, false)
	o := sshOpts(port, MailLogin{Depth: DepthReject})
	o.Count = 1
	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "accepted the sign-in") {
		t.Fatalf("want a note that the server accepted, got %+v, %v", res, err)
	}
}

func TestSSHHostKeyPinning(t *testing.T) {
	srv := &fakeSSHServer{user: "probe", pass: "right"}
	port := srv.start(t)
	p := newSSH(time.Now, false)
	good := sshOpts(port, MailLogin{Depth: DepthReady, HostKey: srv.fingerprint})
	if res, err := p.Run(context.Background(), "127.0.0.1", good); err != nil || len(res.RTTs) != 2 {
		t.Fatalf("the right fingerprint must pass: %+v, %v", res, err)
	}
	bad := sshOpts(port, MailLogin{Depth: DepthLogin, Username: "probe", Password: "right", HostKey: "SHA256:" + strings.Repeat("A", 43)})
	res, err := p.Run(context.Background(), "127.0.0.1", bad)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "host key") {
		t.Fatalf("a changed host key must be lost with a note, got %+v, %v", res, err)
	}
	if got := srv.passwords(); len(got) != 0 {
		t.Errorf("the password must not be sent to a server with another host key, got %v", got)
	}
	if _, err := p.Run(context.Background(), "127.0.0.1", sshOpts(port, MailLogin{HostKey: "not a fingerprint"})); err == nil {
		t.Error("a host key that is no fingerprint must be refused before any connection")
	}
}

func TestSSHKeyboardInteractive(t *testing.T) {
	srv := &fakeSSHServer{user: "probe", pass: "right", keyboardOnly: true}
	port := srv.start(t)
	p := newSSH(time.Now, false)
	o := sshOpts(port, MailLogin{Username: "probe", Password: "right", SSHAuth: SSHKeyboard})
	if res, err := p.Run(context.Background(), "127.0.0.1", o); err != nil || len(res.RTTs) != 2 {
		t.Fatalf("keyboard-interactive: %+v, %v", res, err)
	}
	// With the method password, a server that offers only keyboard-interactive refuses.
	o = sshOpts(port, MailLogin{Username: "probe", Password: "right"})
	o.Count = 1
	if res, _ := p.Run(context.Background(), "127.0.0.1", o); len(res.RTTs) != 0 {
		t.Errorf("password must not work against a keyboard-only server: %+v", res)
	}
}

func TestSFTPOpensTheSubsystem(t *testing.T) {
	srv := &fakeSSHServer{user: "probe", pass: "right"}
	port := srv.start(t)
	p := newSSH(time.Now, true)
	res, err := p.Run(context.Background(), "127.0.0.1", sshOpts(port, MailLogin{Username: "probe", Password: "right"}))
	if err != nil || len(res.RTTs) != 2 || res.Note != "" {
		t.Fatalf("sftp: %+v, %v", res, err)
	}
	if _, ok := res.Stages[StageWork]; !ok {
		t.Errorf("the SFTP start belongs to the work stage, got %v", res.Stages)
	}
	if got := srv.requests; len(got) != 2 || got[0] != "01" {
		t.Errorf("want one INIT per attempt, got %v", got)
	}
	res, err = p.Run(context.Background(), "127.0.0.1", sshOpts(port, MailLogin{Username: "probe", Password: "right", OpenMailbox: true}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("sftp with the start folder: %+v, %v", res, err)
	}
	found := false
	for _, r := range srv.requests {
		if r == "16" {
			found = true
		}
	}
	if !found {
		t.Errorf("the start folder must be asked for, got %v", srv.requests)
	}
}

func TestSFTPWithoutTheSubsystemSaysSo(t *testing.T) {
	srv := &fakeSSHServer{user: "probe", pass: "right", noSFTP: true}
	port := srv.start(t)
	p := newSSH(time.Now, true)
	o := sshOpts(port, MailLogin{Username: "probe", Password: "right"})
	o.Count = 1
	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "SFTP subsystem") {
		t.Fatalf("want a note about the subsystem, got %+v, %v", res, err)
	}
}

func TestSSHAgainstAServerThatIsNoSSHServer(t *testing.T) {
	port := (&fakeLineServer{proto: "pop3", plain: true}).start(t)
	p := newSSH(time.Now, false)
	o := sshOpts(port, MailLogin{Depth: DepthReady})
	o.Count = 1
	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || res.Note == "" {
		t.Fatalf("want a lost round with a note, got %+v, %v", res, err)
	}
	if !strings.Contains(res.Note, "SSH") {
		t.Errorf("the note must say what the check expected: %q", res.Note)
	}
}

func TestSSHSetupIsChecked(t *testing.T) {
	p := newSSH(time.Now, false)
	for name, o := range map[string]Options{
		"no login": {Count: 1, Timeout: time.Second},
		"no port":  {Count: 1, Timeout: time.Second, Mail: &MailLogin{}},
		"method":   {Count: 1, Timeout: time.Second, Mail: &MailLogin{Port: 22, SSHAuth: "magic"}},
	} {
		if _, err := p.Run(context.Background(), "127.0.0.1", o); err == nil {
			t.Errorf("%s: the check must not run", name)
		}
	}
}

func TestSSHVersionKeepsToTheProtocol(t *testing.T) {
	if got := sshVersion("Smokeping-ng/1.2 (probe)"); got != "SSH-2.0-Smokeping_ng/1.2(probe)" {
		t.Errorf("got %q", got)
	}
	if got := sshVersion(""); got != "SSH-2.0-smokeping-ng" {
		t.Errorf("got %q", got)
	}
}
