package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/brightcolor/spng/internal/apperr"
)

// How an SSH or SFTP check proves who it is.
const (
	// SSHPassword offers the password method. Most servers accept it, and a server that refuses it counts one
	// failed login in its log.
	SSHPassword = "password"
	// SSHKeyboard offers keyboard-interactive, the method some servers use instead of password.
	SSHKeyboard = "keyboard"
	// SSHBoth offers both; a server that refuses the credentials counts two failed logins.
	SSHBoth = "both"
)

// fingerprintPattern is the form of a host key fingerprint as ssh-keygen -l prints it.
var fingerprintPattern = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)

// ValidFingerprint reports whether text is a host key fingerprint of the form SHA256:... (43 base64 characters).
func ValidFingerprint(text string) bool { return fingerprintPattern.MatchString(text) }

// The limits of the SFTP exchange. They are limits of the format: the answer to INIT and to REALPATH are a few
// bytes long.
const (
	sftpInit     = 1
	sftpVersion  = 2
	sftpRealpath = 16
	sftpStatus   = 101
	sftpName     = 104
	// maxSFTPPacket is the longest answer the check reads.
	maxSFTPPacket = 64 << 10
	// sftpProtocolVersion is the version of the protocol the check offers; every server speaks version 3 or answers
	// with the one it speaks.
	sftpProtocolVersion = 3
)

type sshProbe struct {
	loginState
	sftp bool
}

// NewSSH returns the probe of SSH checks. Every attempt opens a new connection and runs the handshake; by the depth
// of the check it stops when the server has shown its host key, signs in with the credentials of the check or signs
// in with credentials that must fail. The time runs from the start of the connection to the answer of the server to
// the sign-in.
func NewSSH() Probe { return newSSH(time.Now, false) }

// NewSFTP returns the probe of SFTP checks: like an SSH check, and after the sign-in it opens the SFTP subsystem and
// waits for the version of the server. With OpenMailbox it also asks for the path of the start folder.
func NewSFTP() Probe { return newSSH(time.Now, true) }

func newSSH(now func() time.Time, sftp bool) *sshProbe { return &sshProbe{loginState{now: now}, sftp} }

func (p *sshProbe) kind() (kind, name string) {
	if p.sftp {
		return "sftp", "SFTP"
	}
	return "ssh", "SSH"
}

// Run implements Probe.
func (p *sshProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	kind, name := p.kind()
	if o.Mail == nil {
		return Result{}, noLoginError(name)
	}
	if o.Mail.Port < 1 || o.Mail.Port > 65535 {
		return Result{}, invalidPortError(name)
	}
	switch o.Mail.SSHAuth {
	case "", SSHPassword, SSHKeyboard, SSHBoth:
	default:
		return Result{}, apperr.New("invalid_setting", fmt.Sprintf("The %s check has no valid sign-in method.", name), "Choose password, keyboard or both in the check.")
	}
	if o.Mail.HostKey != "" && !ValidFingerprint(o.Mail.HostKey) {
		return Result{}, apperr.New("invalid_setting", fmt.Sprintf("The host key of the %s check is not a fingerprint.", name),
			"Enter the fingerprint as ssh-keygen -l prints it, for example SHA256:Xz…, or clear the field.")
	}
	return p.run(ctx, kind, address, o, func(ctx context.Context, d *net.Dialer) attempt { return p.attempt(ctx, d, address, o) })
}

// stampConn notes when the first bytes of the server arrive: the identification string of an SSH server.
type stampConn struct {
	net.Conn
	mu    sync.Mutex
	first time.Time
}

func (c *stampConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if n > 0 {
		c.mu.Lock()
		if c.first.IsZero() {
			c.first = time.Now()
		}
		c.mu.Unlock()
	}
	return n, err
}

func (c *stampConn) firstRead() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.first
}

// errStopAtReady ends the handshake once the host key is known, for a check of the depth ready.
var errStopAtReady = errors.New("stopped at ready")

// hostKeyError says that the server does not have the host key the check expects.
type hostKeyError struct{ want, got string }

func (e *hostKeyError) Error() string {
	return fmt.Sprintf("the host key of the server is %s, but the check expects %s", e.got, e.want)
}

// maxKeyboardQuestions is the most questions of the server a keyboard-interactive sign-in answers with the password.
const maxKeyboardQuestions = 4

// authMethods returns the methods an attempt offers.
func authMethods(m *MailLogin, pass string) []ssh.AuthMethod {
	var methods []ssh.AuthMethod
	switch m.SSHAuth {
	case SSHKeyboard, SSHBoth:
		if m.SSHAuth == SSHBoth {
			methods = append(methods, ssh.Password(pass))
		}
		methods = append(methods, ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			if len(questions) > maxKeyboardQuestions {
				return nil, errors.New("the server asked more questions than a sign-in has")
			}
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = pass
			}
			return answers, nil
		}))
	default:
		methods = append(methods, ssh.Password(pass))
	}
	return methods
}

// attempt makes one connection and signs in by the depth of the check.
func (p *sshProbe) attempt(ctx context.Context, d *net.Dialer, address string, o Options) attempt {
	m := o.Mail
	var a attempt
	rec := newRecorder()
	start := time.Now()
	deadline := start.Add(o.Timeout)
	dctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	raw, err := dialTimed(dctx, d, Network(o.IPVersion), net.JoinHostPort(address, strconv.Itoa(m.Port)), rec)
	if err != nil {
		return attempt{dialErr: err, note: describeDialError(err, m.Port, o.Timeout)}
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	defer raw.Close()
	_ = raw.SetDeadline(deadline)
	conn := &stampConn{Conn: raw}
	connected := time.Now()

	user, pass, _ := m.credentials()
	var hostKeyAt time.Time
	hostKeyHit := false
	cfg := &ssh.ClientConfig{
		User: user,
		Auth: authMethods(m, pass),
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			hostKeyAt, hostKeyHit = time.Now(), true
			if got := ssh.FingerprintSHA256(key); m.HostKey != "" && got != m.HostKey {
				return &hostKeyError{want: m.HostKey, got: got}
			}
			if m.depth() == DepthReady {
				return errStopAtReady
			}
			return nil
		},
		ClientVersion: sshVersion(m.UserAgent),
	}
	if m.depth() == DepthReady {
		cfg.Auth = nil
	}

	phase := "SSH handshake"
	c, chans, reqs, err := ssh.NewClientConn(conn, net.JoinHostPort(address, strconv.Itoa(m.Port)), cfg)
	if hostKeyHit {
		if first := conn.firstRead(); !first.IsZero() && first.Before(hostKeyAt) {
			rec.add(StageGreeting, first.Sub(connected))
			rec.add(StageSetup, hostKeyAt.Sub(first))
		} else {
			rec.add(StageSetup, hostKeyAt.Sub(connected))
		}
		phase = "sign-in"
	}
	if ctx.Err() != nil {
		return attempt{}
	}
	var keyErr *hostKeyError
	switch {
	case errors.As(err, &keyErr):
		a.note = fmt.Sprintf("%s. If the server was reinstalled, enter the new fingerprint in the check; otherwise do not trust this server.", capitalFirst(keyErr.Error()))
		return a
	case errors.Is(err, errStopAtReady) || (hostKeyHit && m.depth() == DepthReady && err != nil):
		a.stages = rec.timings()
		return finishSSH(a, rec, start, o)
	case err != nil && refusedByServer(err):
		if !a.settle(m, user, pass, true, "") {
			return a
		}
		rec.add(StageLogin, time.Since(hostKeyAt))
		return finishSSH(a, rec, start, o)
	case err != nil:
		a.note = sshFailure(err, phase, o.Timeout, pass, hostKeyHit)
		return a
	}
	defer c.Close()
	if !a.settle(m, user, pass, false, "") { // a server that accepts wrong credentials: not a measurement
		return a
	}
	rec.add(StageLogin, time.Since(hostKeyAt))

	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()
	if p.sftp && m.depth() == DepthLogin {
		if note := sftpExchange(client, m.OpenMailbox, rec, o.Timeout, pass); note != "" {
			a.note = note
			return a
		}
	}
	return finishSSH(a, rec, start, o)
}

// finishSSH ends a successful attempt: the clock stops now, the stages are settled.
func finishSSH(a attempt, rec *recorder, start time.Time, o Options) attempt {
	took := time.Since(start)
	rec.rest(StageConnect, took)
	a.stages = rec.timings()
	a.took = o.total(took, a.stages)
	return a
}

// sshVersion is the identification string the check sends: SSH-2.0- and the user agent without the characters the
// protocol does not allow.
func sshVersion(userAgent string) string {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r == '-':
			return '_' // the protocol allows no minus sign in the software version
		case r <= ' ' || r > '~':
			return -1
		}
		return r
	}, userAgent)
	if clean == "" {
		clean = "smokeping-ng"
	}
	if len(clean) > 40 {
		clean = clean[:40]
	}
	return "SSH-2.0-" + clean
}

// refusedByServer reports whether the handshake failed because the server refused the credentials.
func refusedByServer(err error) bool {
	return strings.Contains(err.Error(), "unable to authenticate")
}

func capitalFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// sshFailure says in words why the handshake or the sign-in failed.
func sshFailure(err error, phase string, timeout time.Duration, password string, keyKnown bool) string {
	text := err.Error()
	switch {
	case strings.Contains(text, "no common algorithm") || strings.Contains(text, "no matching"):
		return "The server offers only key exchange or cipher algorithms that this check does not support (" + serverWords(text, password) + ")."
	case !keyKnown && (strings.Contains(text, "protocol version") || strings.Contains(text, "invalid packet") || strings.Contains(text, "padding")):
		return "The server did not answer like an SSH server (" + serverWords(text, password) + "). Check the port of the check."
	}
	return describeStepError(err, phase, timeout, password)
}

// sftpExchange opens the SFTP subsystem and waits for the version of the server; with asRealpath it also asks for the
// path of the start folder. It returns a note that says what went wrong, empty when all worked.
func sftpExchange(client *ssh.Client, realpath bool, rec *recorder, timeout time.Duration, password string) string {
	last := time.Now()
	mark := func() {
		now := time.Now()
		rec.add(StageWork, now.Sub(last))
		last = now
	}
	sess, err := client.NewSession()
	if err != nil {
		return "The sign-in worked, but the server did not open a session: " + serverWords(err.Error(), password) + "."
	}
	defer sess.Close()
	in, err := sess.StdinPipe()
	if err != nil {
		return "The SFTP session could not be prepared: " + serverWords(err.Error(), password) + "."
	}
	out, err := sess.StdoutPipe()
	if err != nil {
		return "The SFTP session could not be prepared: " + serverWords(err.Error(), password) + "."
	}
	if err := sess.RequestSubsystem("sftp"); err != nil {
		return "The sign-in worked, but the server does not offer the SFTP subsystem (" + serverWords(err.Error(), password) + "). Turn SFTP on at the server."
	}
	if err := sftpSend(in, sftpInit, sftpProtocolVersion, nil); err != nil {
		return describeStepError(err, "SFTP start", timeout, password)
	}
	typ, _, err := sftpRead(out)
	if err != nil {
		return describeStepError(err, "answer to the SFTP start", timeout, password)
	}
	if typ != sftpVersion {
		return "The server did not answer like an SFTP server: it sent a packet of type " + strconv.Itoa(int(typ)) + " instead of its version."
	}
	mark()
	if !realpath {
		return ""
	}
	if err := sftpSend(in, sftpRealpath, 1, sftpString(".")); err != nil {
		return describeStepError(err, "question for the start folder", timeout, password)
	}
	typ, body, err := sftpRead(out)
	if err != nil {
		return describeStepError(err, "answer to the question for the start folder", timeout, password)
	}
	switch typ {
	case sftpName:
		mark()
		return ""
	case sftpStatus:
		code := uint32(0)
		if len(body) >= 8 {
			code = binary.BigEndian.Uint32(body[4:8])
		}
		return fmt.Sprintf("The sign-in worked, but the server refused the question for the start folder (status %d).", code)
	}
	return "The server answered the question for the start folder with a packet this check does not understand."
}

// sftpString is a string of the SFTP format: its length and its bytes.
func sftpString(s string) []byte {
	b := make([]byte, 4+len(s))
	binary.BigEndian.PutUint32(b, uint32(len(s)))
	copy(b[4:], s)
	return b
}

// sftpSend writes a packet: the length, the type, a number (the version of INIT, the id of a request) and a body.
func sftpSend(w io.Writer, typ byte, number uint32, body []byte) error {
	packet := make([]byte, 4+1+4+len(body))
	binary.BigEndian.PutUint32(packet, uint32(1+4+len(body)))
	packet[4] = typ
	binary.BigEndian.PutUint32(packet[5:], number)
	copy(packet[9:], body)
	_, err := w.Write(packet)
	return err
}

// sftpRead reads one packet and returns its type and the rest.
func sftpRead(r io.Reader) (byte, []byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n < 1 || n > maxSFTPPacket {
		return 0, nil, errReplyUnreadable
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, nil, err
	}
	return buf[0], buf[1:], nil
}
