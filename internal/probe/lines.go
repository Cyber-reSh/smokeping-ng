package probe

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// The TLS modes of the sign-in checks that talk over a plain connection first.
const (
	// TLSImplicit starts TLS right after the connection.
	TLSImplicit = "implicit"
	// TLSStart upgrades the plain connection with the command of the protocol (STLS, STARTTLS, AUTH TLS).
	TLSStart = "starttls"
	// TLSNone talks without encryption. It is only allowed when no secret is sent.
	TLSNone = "none"
)

// maxReplyBytes is the most a reply of a server may hold, all its lines together. It is a limit of the format: a
// greeting, a list of capabilities and an answer to a sign-in never need more.
const maxReplyBytes = 64 << 10

var (
	errReplyTooLong    = errors.New("reply too long")
	errReplyUnreadable = errors.New("unexpected answer")
)

// secretsSent reports whether the check sends something secret: the password of the user, or a wrong password for
// the real user. Without a secret a connection may stay unencrypted.
func (m *MailLogin) secretsSent() bool {
	switch m.depth() {
	case DepthLogin:
		return true
	case DepthReject:
		return m.RejectWith == RejectWrongPassword
	}
	return false
}

// lineAttempt is one connection of a protocol that talks in lines: the connection, the clock and the stages.
type lineAttempt struct {
	conn     net.Conn
	r        *bufio.Reader
	timeout  time.Duration
	phase    string // what the check waits for, for the notes
	password string // masked wherever the server repeats it
	o        Options
	m        *MailLogin
	address  string
	start    time.Time
	dctx     context.Context
	rec      *recorder
	last     time.Time
	a        attempt
	cleanup  []func()
	tlsCfg   *tls.Config // replaces the setup of the sign-in checks, for a TLS check
}

// openLine dials and returns the attempt; when the dial fails it returns nil and the attempt it left.
func openLine(ctx context.Context, d *net.Dialer, address string, o Options) (*lineAttempt, attempt) {
	m := o.Mail
	l := &lineAttempt{timeout: o.Timeout, o: o, m: m, address: address, start: time.Now(), rec: newRecorder(), password: m.Password}
	deadline := l.start.Add(o.Timeout)
	dctx, cancel := context.WithDeadline(ctx, deadline)
	l.dctx = dctx
	l.cleanup = append(l.cleanup, cancel)
	raw, err := dialTimed(dctx, d, Network(o.IPVersion), net.JoinHostPort(address, strconv.Itoa(m.Port)), l.rec)
	if err != nil {
		l.close()
		return nil, attempt{dialErr: err, note: describeDialError(err, m.Port, o.Timeout)}
	}
	l.conn, l.r = raw, bufio.NewReader(raw)
	l.last = time.Now()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	l.cleanup = append(l.cleanup, func() { raw.Close() }, func() { stop() })
	_ = raw.SetDeadline(deadline)
	return l, attempt{}
}

// close frees the connection.
func (l *lineAttempt) close() {
	for i := len(l.cleanup) - 1; i >= 0; i-- {
		l.cleanup[i]()
	}
	l.cleanup = nil
}

// mark books the time since the last mark on a stage.
func (l *lineAttempt) mark(stage string) {
	now := time.Now()
	l.rec.add(stage, now.Sub(l.last))
	l.last = now
}

// fail ends the attempt with a note that says why.
func (l *lineAttempt) fail(err error) attempt {
	l.a.note = l.describe(err)
	return l.a
}

// finish ends a successful attempt: the clock stops now, the stages are settled.
func (l *lineAttempt) finish() attempt {
	took := time.Since(l.start)
	l.rec.rest(StageConnect, took)
	l.a.stages = l.rec.timings()
	l.a.took = l.o.total(took, l.a.stages)
	return l.a
}

// startTLS turns the connection into a TLS connection and notes the end of the server certificate.
func (l *lineAttempt) startTLS() error {
	l.phase = "TLS handshake"
	cfg := l.tlsCfg
	if cfg == nil {
		cfg = mailTLSConfig(l.address, l.m)
	}
	tc := tls.Client(l.conn, cfg)
	if err := tc.HandshakeContext(l.dctx); err != nil {
		return err
	}
	l.conn, l.r = tc, bufio.NewReader(tc)
	if certs := tc.ConnectionState().PeerCertificates; len(certs) > 0 {
		l.a.expires = certs[0].NotAfter
	}
	l.mark(StageTLS)
	return nil
}

// send writes one line.
func (l *lineAttempt) send(line string) error {
	_, err := io.WriteString(l.conn, line+"\r\n")
	return err
}

// readLine reads one line without its line end.
func (l *lineAttempt) readLine() (string, error) {
	var line []byte
	for {
		chunk, err := l.r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxReplyBytes {
			return "", errReplyTooLong
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			return "", err
		}
		return strings.TrimRight(string(line), "\r\n"), nil
	}
}

// readReply reads a reply of three digits and text, which may run over several lines ("250-..." up to "250 ..."),
// as SMTP and FTP answer. It returns the code and the text of every line.
func (l *lineAttempt) readReply() (int, []string, error) {
	var lines []string
	total := 0
	code := 0
	for {
		line, err := l.readLine()
		if err != nil {
			return 0, nil, err
		}
		if total += len(line); total > maxReplyBytes {
			return 0, nil, errReplyTooLong
		}
		if len(line) < 3 {
			return 0, nil, errReplyUnreadable
		}
		n, err := strconv.Atoi(line[:3])
		if err != nil || n < 100 || n > 599 || (len(line) > 3 && line[3] != ' ' && line[3] != '-') {
			return 0, nil, errReplyUnreadable
		}
		if code != 0 && n != code {
			return 0, nil, errReplyUnreadable
		}
		code = n
		text := ""
		if len(line) > 4 {
			text = line[4:]
		}
		lines = append(lines, text)
		if len(line) == 3 || line[3] == ' ' {
			return code, lines, nil
		}
	}
}

// ask sends a command and reads the reply that follows.
func (l *lineAttempt) ask(cmd string) (int, []string, error) {
	if err := l.send(cmd); err != nil {
		return 0, nil, err
	}
	return l.readReply()
}

// describe says in words why a step failed.
func (l *lineAttempt) describe(err error) string {
	return describeStepError(err, l.phase, l.timeout, l.password)
}

// describeStepError says in words why the step phase of a connection failed. The password is masked wherever the
// error repeats it.
func describeStepError(err error, phase string, timeout time.Duration, password string) string {
	var ne net.Error
	switch {
	case errors.Is(err, errReplyTooLong):
		return fmt.Sprintf("The server sent a reply longer than 64 KiB during the %s.", phase)
	case errors.Is(err, errReplyUnreadable):
		return fmt.Sprintf("The server sent an answer this check does not understand during the %s. Check the port and the TLS mode of the check.", phase)
	case errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return fmt.Sprintf("No answer within %s while waiting for the %s.", seconds(timeout), phase)
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed):
		return fmt.Sprintf("The server closed the connection during the %s.", phase)
	}
	if note := describeTLSError(err); note != "" {
		return note
	}
	return fmt.Sprintf("The %s failed: %s.", phase, serverWords(strings.TrimSuffix(err.Error(), "."), password))
}

// checkLoginSetup refuses a check that cannot run before any connection is made.
func checkLoginSetup(name string, m *MailLogin) error {
	if m == nil {
		return noLoginError(name)
	}
	if m.Port < 1 || m.Port > 65535 {
		return invalidPortError(name)
	}
	switch m.TLS {
	case TLSImplicit, TLSStart:
	case TLSNone:
		if m.secretsSent() {
			return plainSecretError(name)
		}
	default:
		return invalidTLSError(name)
	}
	return nil
}

// allowTLSModes refuses a check whose TLS mode the protocol does not have, for example STARTTLS for Redis.
func allowTLSModes(name string, m *MailLogin, modes ...string) error {
	for _, mode := range modes {
		if m.TLS == mode {
			return nil
		}
	}
	return apperr.New("invalid_setting", fmt.Sprintf("The %s check has no valid TLS mode.", name),
		fmt.Sprintf("%s offers the modes %s. Choose one of them in the check.", name, strings.Join(modes, ", ")))
}
