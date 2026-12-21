package probe

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

type redisProbe struct{ loginState }

// NewRedis returns the probe of Redis sign-in checks. Every sign-in opens a new connection, starts TLS when the check
// says so and, by the depth of the check, asks PING (the server is ready), signs in with AUTH or signs in with
// credentials that must fail. The time runs from the start of the connection to the answer of the server; QUIT comes
// after the clock stops.
func NewRedis() Probe { return newRedis(time.Now) }

func newRedis(now func() time.Time) *redisProbe { return &redisProbe{loginState{now: now}} }

// Run implements Probe.
func (p *redisProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := checkLoginSetup("Redis", o.Mail); err != nil {
		return Result{}, err
	}
	if err := allowTLSModes("Redis", o.Mail, TLSImplicit, TLSNone); err != nil { // Redis has no STARTTLS
		return Result{}, err
	}
	return p.run(ctx, "redis", address, o, func(ctx context.Context, d *net.Dialer) attempt { return redisSignIn(ctx, d, address, o) })
}

// respCommand writes a command in the form Redis reads: an array of bulk strings.
func respCommand(args ...string) string {
	var b strings.Builder
	b.WriteString("*" + strconv.Itoa(len(args)) + "\r\n")
	for _, a := range args {
		b.WriteString("$" + strconv.Itoa(len(a)) + "\r\n" + a + "\r\n")
	}
	return b.String()
}

// redisCommand sends a command and reads the one-line answer: a status (+), an error (-) or a number (:).
func (l *lineAttempt) redisCommand(args ...string) (kind byte, text string, err error) {
	if _, err = fmt.Fprint(l.conn, respCommand(args...)); err != nil {
		return 0, "", err
	}
	line, err := l.readLine()
	if err != nil {
		return 0, "", err
	}
	if line == "" || strings.IndexByte("+-:", line[0]) < 0 {
		return 0, "", errReplyUnreadable
	}
	return line[0], line[1:], nil
}

// redisRefused reports an error that says the credentials were refused.
func redisRefused(text string) bool {
	t := strings.ToUpper(text)
	for _, p := range []string{"WRONGPASS", "ERR INVALID PASSWORD", "ERR INVALID USERNAME-PASSWORD", "ERR AUTH FAILED"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// redisUnavailable reports an error that says the server cannot answer right now, which is no verdict on the credentials.
func redisUnavailable(text string) bool {
	t := strings.ToUpper(text)
	for _, p := range []string{"LOADING", "BUSY", "MASTERDOWN", "TRYAGAIN", "CLUSTERDOWN", "ERR MAX NUMBER OF CLIENTS", "ERR SERVER IS SHUTTING DOWN"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

func redisSignIn(ctx context.Context, d *net.Dialer, address string, o Options) attempt {
	m := o.Mail
	l, failed := openLine(ctx, d, address, o)
	if l == nil {
		return failed
	}
	defer l.close()
	if m.TLS == TLSImplicit {
		if err := l.startTLS(); err != nil {
			return l.fail(err)
		}
	}

	if m.depth() == DepthReady {
		l.phase = "answer to PING"
		kind, text, err := l.redisCommand("PING")
		if err != nil {
			return l.fail(err)
		}
		// A server that needs a password answers PING with an error that asks for it. The server is ready all the
		// same: it has answered.
		if kind == '-' && !strings.HasPrefix(strings.ToUpper(text), "NOAUTH") {
			if note := redisFailure(text, ""); note != "" {
				l.a.note = note
				return l.a
			}
		}
		l.mark(StageSetup)
		l.redisQuit()
		return l.finish()
	}

	user, pass, _ := m.credentials()
	l.password = pass
	args := []string{"AUTH"}
	if user != "" { // a server before version 6 has no user names
		args = append(args, user)
	}
	args = append(args, pass)
	l.phase = "answer to AUTH"
	kind, text, err := l.redisCommand(args...)
	if err != nil {
		return l.fail(err)
	}
	refused := kind == '-' && redisRefused(text)
	if kind == '-' && !refused {
		l.a.note = redisFailure(text, pass)
		if l.a.note == "" {
			l.a.note = fmt.Sprintf("The server answered the sign-in with an error (%s).", serverWords(text, pass))
		}
		return l.a
	}
	if !l.a.settle(m, user, pass, refused, text) {
		return l.a
	}
	l.mark(StageLogin)

	if m.OpenMailbox && m.depth() == DepthLogin {
		l.phase = "answer to PING"
		kind, text, err := l.redisCommand("PING")
		if err != nil {
			return l.fail(err)
		}
		if kind == '-' {
			l.a.note = fmt.Sprintf("The sign-in worked, but PING failed (%s).", serverWords(text, pass))
			return l.a
		}
		l.mark(StageWork)
	}
	l.redisQuit()
	return l.finish()
}

// redisFailure explains an error of the server that is no verdict on the credentials; empty when the error is a
// different one.
func redisFailure(text, password string) string {
	t := strings.ToUpper(text)
	switch {
	case redisUnavailable(text):
		return fmt.Sprintf("The server could not answer right now (%s).", serverWords(text, password))
	case strings.HasPrefix(t, "DENIED"):
		return fmt.Sprintf("The server turned this machine away (%s). Redis refuses outside connections while it has no password; set one, or allow this address.", serverWords(text, password))
	case strings.Contains(t, "WITHOUT ANY PASSWORD") || strings.Contains(t, "NO PASSWORD IS SET"):
		return "The server has no password for this user, so a sign-in cannot be measured. Set a password (requirepass or an ACL user) or use the depth ready."
	case strings.Contains(t, "WRONG NUMBER OF ARGUMENTS"):
		return "The server is older than Redis 6 and has no user names. Clear the user name of the check, or choose the wrong credentials wrong_password."
	}
	return ""
}

func (l *lineAttempt) redisQuit() { _ = l.send("*1\r\n$4\r\nQUIT") } // after the clock; the answer is not needed
