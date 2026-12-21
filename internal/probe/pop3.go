package probe

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"
)

type pop3Probe struct{ loginState }

// NewPOP3 returns the probe of POP3 sign-in checks. Every sign-in opens a new connection, starts TLS (at once or with
// STLS) and, by the depth of the check, stops when the server is ready, signs in with the credentials of the check
// or signs in with credentials that must fail. The time runs from the start of the connection to the answer of the
// server to the sign-in; QUIT comes after the clock stops.
func NewPOP3() Probe { return newPOP3(time.Now) }

func newPOP3(now func() time.Time) *pop3Probe { return &pop3Probe{loginState{now: now}} }

// Run implements Probe.
func (p *pop3Probe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := checkLoginSetup("POP3", o.Mail); err != nil {
		return Result{}, err
	}
	return p.run(ctx, "pop3", address, o, func(ctx context.Context, d *net.Dialer) attempt { return pop3SignIn(ctx, d, address, o) })
}

// pop3Status splits a POP3 line into its status and the rest.
func pop3Status(line string) (ok bool, text string) {
	switch {
	case hasPrefixFold(line, "+OK"):
		return true, strings.TrimSpace(line[3:])
	case hasPrefixFold(line, "-ERR"):
		return false, strings.TrimSpace(line[4:])
	}
	return false, line
}

// pop3Unavailable reports a response code that says the server cannot sign in right now, which is no verdict on the
// credentials (RFC 3206).
func pop3Unavailable(text string) bool {
	t := strings.ToUpper(text)
	return strings.HasPrefix(t, "[SYS/") || strings.HasPrefix(t, "[IN-USE]") || strings.HasPrefix(t, "[LOGIN-DELAY]")
}

// pop3Command sends a command and reads the one-line answer.
func (l *lineAttempt) pop3Command(cmd string) (ok bool, text string, err error) {
	if err = l.send(cmd); err != nil {
		return false, "", err
	}
	line, err := l.readLine()
	if err != nil {
		return false, "", err
	}
	if !hasPrefixFold(line, "+OK") && !hasPrefixFold(line, "-ERR") {
		return false, "", errReplyUnreadable
	}
	ok, text = pop3Status(line)
	return ok, text, nil
}

func pop3SignIn(ctx context.Context, d *net.Dialer, address string, o Options) attempt {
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
	l.phase = "greeting"
	line, err := l.readLine()
	if err != nil {
		return l.fail(err)
	}
	l.mark(StageGreeting)
	if ok, text := pop3Status(line); !ok {
		if strings.HasPrefix(line, "-ERR") || strings.HasPrefix(line, "-err") {
			l.a.note = fmt.Sprintf("The server turned the connection away (%s).", serverWords(text, ""))
		} else {
			l.a.note = fmt.Sprintf("The server did not greet like a POP3 server (%s). Check the port and the TLS mode of the check.", serverWords(line, ""))
		}
		return l.a
	}

	if m.TLS == TLSStart {
		l.phase = "answer to STLS"
		ok, text, err := l.pop3Command("STLS")
		if err != nil {
			return l.fail(err)
		}
		if !ok {
			l.a.note = fmt.Sprintf("The server refused STLS (%s), so no password was sent. Use the TLS mode implicit with port 995, or turn STLS on at the server.", serverWords(text, ""))
			return l.a
		}
		l.mark(StageSetup)
		if err := l.startTLS(); err != nil {
			return l.fail(err)
		}
	}
	if m.depth() == DepthReady {
		l.pop3Quit()
		return l.finish()
	}

	user, pass, _ := m.credentials()
	l.password = pass
	l.phase = "answer to the user name"
	ok, text, err := l.pop3Command("USER " + user)
	if err != nil {
		return l.fail(err)
	}
	if ok {
		l.phase = "answer to the password"
		ok, text, err = l.pop3Command("PASS " + pass)
		if err != nil {
			return l.fail(err)
		}
	}
	switch {
	case !ok && pop3Unavailable(text):
		l.a.note = fmt.Sprintf("The server could not sign in right now (%s).", serverWords(text, pass))
		return l.a
	case !l.a.settle(m, user, pass, !ok, text):
		return l.a
	}
	l.mark(StageLogin)

	if m.OpenMailbox && m.depth() == DepthLogin {
		l.phase = "answer to STAT"
		ok, text, err := l.pop3Command("STAT")
		if err != nil {
			return l.fail(err)
		}
		if !ok {
			l.a.note = fmt.Sprintf("The sign-in worked, but the mailbox could not be read (%s).", serverWords(text, pass))
			return l.a
		}
		l.mark(StageWork)
	}
	l.pop3Quit()
	return l.finish()
}

func (l *lineAttempt) pop3Quit() { _ = l.send("QUIT") } // after the clock; the answer is not needed
