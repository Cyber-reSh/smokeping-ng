package probe

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"
)

type ftpProbe struct{ loginState }

// NewFTP returns the probe of FTP and FTPS sign-in checks. Every sign-in opens a new connection, starts TLS (at once,
// the port 990, or with AUTH TLS) and, by the depth of the check, stops when the server is ready, signs in with
// USER and PASS or signs in with credentials that must fail. No file is transferred. The time runs from the start of
// the connection to the answer of the server to PASS; QUIT comes after the clock stops.
func NewFTP() Probe { return newFTP(time.Now) }

func newFTP(now func() time.Time) *ftpProbe { return &ftpProbe{loginState{now: now}} }

// Run implements Probe.
func (p *ftpProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := checkLoginSetup("FTP", o.Mail); err != nil {
		return Result{}, err
	}
	return p.run(ctx, "ftp", address, o, func(ctx context.Context, d *net.Dialer) attempt { return ftpSignIn(ctx, d, address, o) })
}

func ftpSignIn(ctx context.Context, d *net.Dialer, address string, o Options) attempt {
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
	code, lines, err := l.readReply()
	if err != nil {
		return l.fail(err)
	}
	l.mark(StageGreeting)
	if code != 220 {
		l.a.note = fmt.Sprintf("The server did not greet like an FTP server (%d %s). Check the port and the TLS mode of the check.", code, serverWords(strings.Join(lines, " "), ""))
		return l.a
	}

	if m.TLS == TLSStart {
		l.phase = "answer to AUTH TLS"
		code, lines, err = l.ask("AUTH TLS")
		if err != nil {
			return l.fail(err)
		}
		if code != 234 {
			l.a.note = fmt.Sprintf("The server refused AUTH TLS (%d %s), so no password was sent. Use the TLS mode implicit with port 990, or turn TLS on at the server.", code, serverWords(strings.Join(lines, " "), ""))
			return l.a
		}
		l.mark(StageSetup)
		if err := l.startTLS(); err != nil {
			return l.fail(err)
		}
	}
	if m.depth() == DepthReady {
		l.ftpQuit()
		return l.finish()
	}

	user, pass, _ := m.credentials()
	l.password = pass
	l.phase = "answer to the user name"
	code, lines, err = l.ask("USER " + user)
	if err != nil {
		return l.fail(err)
	}
	if code == 331 || code == 332 {
		l.phase = "answer to the password"
		code, lines, err = l.ask("PASS " + pass)
		if err != nil {
			return l.fail(err)
		}
	}
	text := serverWords(strings.Join(lines, " "), pass)
	switch {
	case code == 230 || code == 202:
		if !l.a.settle(m, user, pass, false, text) {
			return l.a
		}
	case code == 530 || code == 430 || code == 501:
		if !l.a.settle(m, user, pass, true, text) {
			return l.a
		}
	case code == 421 || code == 434 || code == 450 || code == 451:
		l.a.note = fmt.Sprintf("The server could not sign in right now (%d %s).", code, text)
		return l.a
	default:
		l.a.note = fmt.Sprintf("The server sent an answer to the sign-in this check does not treat as accepted or refused (%d %s).", code, text)
		return l.a
	}
	l.mark(StageLogin)

	if m.OpenMailbox && m.depth() == DepthLogin {
		l.phase = "answer to PWD"
		code, lines, err = l.ask("PWD")
		if err != nil {
			return l.fail(err)
		}
		if code != 257 {
			l.a.note = fmt.Sprintf("The sign-in worked, but the folder could not be read (%d %s).", code, serverWords(strings.Join(lines, " "), pass))
			return l.a
		}
		l.mark(StageWork)
	}
	l.ftpQuit()
	return l.finish()
}

func (l *lineAttempt) ftpQuit() { _ = l.send("QUIT") }
