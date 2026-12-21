package probe

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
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

// maxIMAPLine is the longest line, literals included, the IMAP check reads from a server. It is a limit of the
// format: a sign-in and the opening of INBOX never need more.
const maxIMAPLine = 64 << 10

var errIMAPLineTooLong = errors.New("line too long")

type imapProbe struct {
	now  func() time.Time
	book refusalBook
}

// NewIMAP returns the probe of IMAP sign-in checks. Every request of a round opens a new connection, starts TLS
// (at once or with STARTTLS), signs in and, with OpenMailbox, opens INBOX read-only. Its time runs from the start of
// the connection to the server's OK; LOGOUT comes after the clock stops. A refused sign-in ends the round and pauses
// the check for PauseAfterRefusal, so that the server does not lock the mailbox or block this machine.
func NewIMAP() Probe { return newIMAP(time.Now) }

func newIMAP(now func() time.Time) *imapProbe { return &imapProbe{now: now} }

// attempt is the outcome of one sign-in.
type attempt struct {
	took    time.Duration
	expires time.Time
	note    string // why the sign-in did not count; empty when it did
	refused bool   // the server refused the user name or the password
	dialErr error
	stages  Timings // where the time of the sign-in went
}

// Run implements Probe.
func (p *imapProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	m := o.Mail
	if m == nil {
		return Result{}, apperr.New("no_mail_login", "The IMAP check has no sign-in to run.", "Open the check and save it again.")
	}
	if m.Port < 1 || m.Port > 65535 {
		return Result{}, apperr.New("invalid_port", "The IMAP check has no valid port.", "Use a port from 1 to 65535.")
	}
	if m.TLS != "implicit" && m.TLS != "starttls" {
		return Result{}, apperr.New("invalid_setting", "The IMAP check has no valid TLS mode.", "Choose implicit or starttls in the check.")
	}
	if err := CheckSourceAddress(o.SourceAddress); err != nil {
		return Result{}, err
	}
	dialer, err := GuardedDialer(o.Guard, o.IPVersion, o.SourceAddress, o.Timeout)
	if err != nil {
		return Result{}, err
	}
	key := mailKey("imap", address, o)
	if until := p.book.pausedUntil(key, p.now()); !until.IsZero() {
		return Result{}, pausedError(until)
	}
	res := Result{Sent: o.Count}
	var seen []Timings
	for i := 0; i < o.Count; i++ {
		if i > 0 {
			if err := sleep(ctx, o.PacketInterval); err != nil {
				return Result{}, err
			}
		}
		a := imapSignIn(ctx, dialer, address, o)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if !a.expires.IsZero() {
			res.CertExpires = a.expires
		}
		switch {
		case a.dialErr != nil && i == 0 && isUnresolvable(a.dialErr):
			return Result{}, ErrHostUnresolvable
		case a.refused:
			res.Sent, res.Note = i+1, a.note
			if m.PauseAfterRefusal > 0 {
				now := p.now()
				p.book.refuse(key, now.Add(m.PauseAfterRefusal), now)
			}
			return res, nil
		case a.note != "":
			res.Note = a.note
		default:
			seen = append(seen, a.stages)
			res.RTTs = append(res.RTTs, a.took)
		}
	}
	res.Stages = stageMedians(seen)
	return res, nil
}

// imapSession is one connection to an IMAP server.
type imapSession struct {
	conn     net.Conn
	r        *bufio.Reader
	tag      int
	phase    string // what the check waits for, for the notes
	timeout  time.Duration
	password string
}

// imapSignIn runs one sign-in on a new connection.
func imapSignIn(ctx context.Context, d *net.Dialer, address string, o Options) (a attempt) {
	m := o.Mail
	start := time.Now()
	deadline := start.Add(o.Timeout)
	dctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	rec := newRecorder()
	raw, err := dialTimed(dctx, d, Network(o.IPVersion), net.JoinHostPort(address, strconv.Itoa(m.Port)), rec)
	if err != nil {
		a.dialErr, a.note = err, describeDialError(err, m.Port, o.Timeout)
		return a
	}
	last := time.Now()
	mark := func(stage string) {
		now := time.Now()
		rec.add(stage, now.Sub(last))
		last = now
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	_ = raw.SetDeadline(deadline)

	s := &imapSession{conn: raw, r: bufio.NewReader(raw), timeout: o.Timeout, password: m.Password}
	conf := mailTLSConfig(address, m)
	if m.TLS == "implicit" {
		if a.expires, err = s.startTLS(dctx, conf); err != nil {
			a.note = s.describe(err)
			return a
		}
		mark(StageTLS)
	}

	s.phase = "greeting"
	greeting, err := s.readLine()
	if err != nil {
		a.note = s.describe(err)
		return a
	}
	mark(StageGreeting)
	caps, note := readGreeting(greeting, m.Password)
	if note != "" {
		a.note = note
		return a
	}

	if m.TLS == "starttls" {
		s.phase = "answer to STARTTLS"
		status, text, _, err := s.command("STARTTLS", "")
		if err != nil {
			a.note = s.describe(err)
			return a
		}
		if status != "OK" {
			a.note = fmt.Sprintf("The server refused STARTTLS (%s), so the password was not sent. Use the TLS mode implicit with port 993, or turn STARTTLS on at the server.", serverWords(text, m.Password))
			return a
		}
		mark(StageSetup)
		if a.expires, err = s.startTLS(dctx, conf); err != nil {
			a.note = s.describe(err)
			return a
		}
		mark(StageTLS)
		caps = nil // what the server offered before TLS no longer counts
	}

	if caps == nil {
		s.phase = "list of capabilities"
		status, text, untagged, err := s.command("CAPABILITY", "")
		if err != nil {
			a.note = s.describe(err)
			return a
		}
		if status != "OK" {
			a.note = fmt.Sprintf("The server did not list its capabilities (%s).", serverWords(text, m.Password))
			return a
		}
		caps = map[string]bool{}
		for _, line := range untagged {
			if rest, ok := cutPrefixFold(line, "* CAPABILITY "); ok {
				caps = capsOf(rest)
			}
		}
	}
	mark(StageSetup)

	s.phase = "sign-in"
	var status, text string
	switch {
	case caps["AUTH=PLAIN"]:
		ir := base64.StdEncoding.EncodeToString([]byte("\x00" + m.Username + "\x00" + m.Password))
		if caps["SASL-IR"] {
			status, text, _, err = s.command("AUTHENTICATE PLAIN "+ir, "")
		} else {
			status, text, _, err = s.command("AUTHENTICATE PLAIN", ir)
		}
	case caps["LOGINDISABLED"]:
		a.note = "The server offers no sign-in this check knows: neither AUTH=PLAIN nor LOGIN."
		return a
	default:
		user, okUser := quoteIMAP(m.Username)
		pass, okPass := quoteIMAP(m.Password)
		if !okUser || !okPass {
			a.note = "This server offers only LOGIN, and the user name or the password holds characters LOGIN cannot carry (only plain ASCII works). Turn on AUTH=PLAIN at the server or choose a password of plain ASCII."
			return a
		}
		status, text, _, err = s.command("LOGIN "+user+" "+pass, "")
	}
	if err != nil {
		a.note = s.describe(err)
		return a
	}
	switch {
	case status == "OK":
	case (status == "NO" || status == "BAD") && responseCode(text) == "UNAVAILABLE":
		a.note = fmt.Sprintf("The server could not sign in right now (%s).", serverWords(text, m.Password))
		return a
	case status == "NO" || status == "BAD":
		a.refused, a.note = true, refusedNote(m.Username, text, m.Password)
		return a
	default:
		a.note = fmt.Sprintf("The server sent an answer to the sign-in this check does not understand (%s).", serverWords(status+" "+text, m.Password))
		return a
	}
	mark(StageLogin)
	took := time.Since(start)

	if m.OpenMailbox {
		s.phase = "opening of INBOX"
		status, text, _, err := s.command("EXAMINE INBOX", "")
		if err != nil {
			a.note = s.describe(err)
			return a
		}
		if status != "OK" {
			a.note = fmt.Sprintf("The sign-in worked, but INBOX could not be opened (%s).", serverWords(text, m.Password))
			return a
		}
		mark(StageWork)
		took = time.Since(start)
	}
	rec.rest(StageConnect, took) // what the stages leave over is the connection itself
	a.stages = rec.timings()
	a.took = o.total(took, a.stages)
	s.tag++
	_, _ = io.WriteString(s.conn, "a"+strconv.Itoa(s.tag)+" LOGOUT\r\n") // after the clock; the answer is not needed
	return a
}

// startTLS turns the connection into a TLS connection and returns the end of the server certificate.
func (s *imapSession) startTLS(ctx context.Context, conf *tls.Config) (time.Time, error) {
	s.phase = "TLS handshake"
	tc := tls.Client(s.conn, conf)
	if err := tc.HandshakeContext(ctx); err != nil {
		return time.Time{}, err
	}
	s.conn, s.r = tc, bufio.NewReader(tc)
	if certs := tc.ConnectionState().PeerCertificates; len(certs) > 0 {
		return certs[0].NotAfter, nil
	}
	return time.Time{}, nil
}

// command sends a tagged command and reads up to its tagged answer. A continuation request is answered with cont
// once; any further one (or one when cont is empty) is cancelled with "*".
func (s *imapSession) command(cmd, cont string) (status, text string, untagged []string, err error) {
	s.tag++
	tag := "a" + strconv.Itoa(s.tag)
	if _, err = io.WriteString(s.conn, tag+" "+cmd+"\r\n"); err != nil {
		return "", "", nil, err
	}
	for {
		line, err := s.readLine()
		if err != nil {
			return "", "", nil, err
		}
		switch {
		case strings.HasPrefix(line, "+"):
			reply := "*"
			if cont != "" {
				reply, cont = cont, ""
			}
			if _, err := io.WriteString(s.conn, reply+"\r\n"); err != nil {
				return "", "", nil, err
			}
		case strings.HasPrefix(line, "* "):
			untagged = append(untagged, line)
		case strings.HasPrefix(line, tag+" "):
			st, txt, _ := strings.Cut(line[len(tag)+1:], " ")
			return strings.ToUpper(st), txt, untagged, nil
		default:
			return "", "", nil, errIMAPUnexpected
		}
	}
}

var errIMAPUnexpected = errors.New("unexpected answer")

// readLine reads one line without its line end. A literal ({n} at the end of a line) is read with it.
func (s *imapSession) readLine() (string, error) {
	var line []byte
	for {
		chunk, err := s.r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxIMAPLine {
			return "", errIMAPLineTooLong
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			return "", err
		}
		text := strings.TrimRight(string(line), "\r\n")
		n, ok := literalSize(text)
		if !ok {
			return text, nil
		}
		if len(text)+n > maxIMAPLine {
			return "", errIMAPLineTooLong
		}
		literal := make([]byte, n)
		if _, err := io.ReadFull(s.r, literal); err != nil {
			return "", err
		}
		line = append([]byte(text), literal...)
	}
}

// literalSize reads the size of a literal at the end of a line: {12} or {12+}.
func literalSize(line string) (int, bool) {
	if !strings.HasSuffix(line, "}") {
		return 0, false
	}
	open := strings.LastIndexByte(line, '{')
	if open < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(line[open+1:len(line)-1], "+"))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// describe says in words why the session failed in its current phase.
func (s *imapSession) describe(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, errIMAPLineTooLong):
		return fmt.Sprintf("The server sent a line longer than 64 KiB during the %s.", s.phase)
	case errors.Is(err, errIMAPUnexpected):
		return fmt.Sprintf("The server sent an answer this check does not understand during the %s.", s.phase)
	case errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return fmt.Sprintf("No answer within %s while waiting for the %s.", seconds(s.timeout), s.phase)
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed):
		return fmt.Sprintf("The server closed the connection during the %s.", s.phase)
	}
	if note := describeTLSError(err); note != "" {
		return note
	}
	return fmt.Sprintf("The %s failed: %s.", s.phase, serverWords(strings.TrimSuffix(err.Error(), "."), s.password))
}

// readGreeting checks the first line of the server and returns the capabilities it named, if any.
func readGreeting(line, password string) (map[string]bool, string) {
	switch {
	case hasPrefixFold(line, "* OK"):
		return codeCaps(line), ""
	case hasPrefixFold(line, "* PREAUTH"):
		return nil, "The server signed the connection in before the sign-in (PREAUTH), so there is no sign-in to measure."
	case hasPrefixFold(line, "* BYE"):
		return nil, fmt.Sprintf("The server ended the connection at once (%s).", serverWords(line[5:], password))
	}
	return nil, fmt.Sprintf("The server did not greet like an IMAP server (%s). Check the port of the check.", serverWords(line, password))
}

// codeCaps returns the capabilities of a [CAPABILITY ...] response code in text, or nil when it has none.
func codeCaps(text string) map[string]bool {
	i := strings.Index(strings.ToUpper(text), "[CAPABILITY ")
	if i < 0 {
		return nil
	}
	rest := text[i+len("[CAPABILITY "):]
	end := strings.IndexByte(rest, ']')
	if end < 0 {
		return nil
	}
	return capsOf(rest[:end])
}

func capsOf(list string) map[string]bool {
	caps := map[string]bool{}
	for _, c := range strings.Fields(list) {
		caps[strings.ToUpper(c)] = true
	}
	return caps
}

// responseCode returns the code of a response text like "[UNAVAILABLE] try later", upper case, or "".
func responseCode(text string) string {
	if !strings.HasPrefix(text, "[") {
		return ""
	}
	end := strings.IndexAny(text, " ]")
	if end < 0 {
		return ""
	}
	return strings.ToUpper(text[1:end])
}

// quoteIMAP writes s as an IMAP quoted string. It reports false for characters a quoted string cannot carry.
func quoteIMAP(s string) (string, bool) {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r < 0x20 || r > 0x7e {
			return "", false
		}
		if r == '"' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String(), true
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if !hasPrefixFold(s, prefix) {
		return s, false
	}
	return s[len(prefix):], true
}
