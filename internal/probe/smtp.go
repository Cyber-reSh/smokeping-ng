package probe

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"time"
)

type smtpProbe struct{ loginState }

// NewSMTP returns the probe of SMTP sign-in checks. Every sign-in opens a new connection, starts TLS (at once or
// with STARTTLS), says EHLO and, by the depth of the check, stops when the server is ready, signs in with AUTH or
// signs in with credentials that must fail. No mail is sent. The time runs from the start of the connection to the
// answer of the server to AUTH; QUIT comes after the clock stops.
func NewSMTP() Probe { return newSMTP(time.Now) }

func newSMTP(now func() time.Time) *smtpProbe { return &smtpProbe{loginState{now: now}} }

// Run implements Probe.
func (p *smtpProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := checkLoginSetup("SMTP", o.Mail); err != nil {
		return Result{}, err
	}
	return p.run(ctx, "smtp", address, o, func(ctx context.Context, d *net.Dialer) attempt { return smtpSignIn(ctx, d, address, o) })
}

// smtpExtensions reads what EHLO offered: the keywords and, for AUTH, the mechanisms.
func smtpExtensions(lines []string) (exts map[string]bool, mechs map[string]bool) {
	exts, mechs = map[string]bool{}, map[string]bool{}
	for i, line := range lines {
		if i == 0 {
			continue // the greeting of the server, no extension
		}
		fields := strings.Fields(strings.ToUpper(line))
		if len(fields) == 0 {
			continue
		}
		exts[fields[0]] = true
		if fields[0] == "AUTH" {
			for _, mech := range fields[1:] {
				mechs[mech] = true
			}
		}
	}
	return exts, mechs
}

func smtpSignIn(ctx context.Context, d *net.Dialer, address string, o Options) attempt {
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
		l.a.note = fmt.Sprintf("The server did not greet like an SMTP server (%d %s). Check the port and the TLS mode of the check.", code, serverWords(strings.Join(lines, " "), ""))
		return l.a
	}

	hello := m.HelloName
	if hello == "" {
		hello = "localhost"
	}
	l.phase = "answer to EHLO"
	code, lines, err = l.ask("EHLO " + hello)
	if err != nil {
		return l.fail(err)
	}
	if code != 250 {
		l.a.note = fmt.Sprintf("The server refused EHLO (%d %s).", code, serverWords(strings.Join(lines, " "), ""))
		return l.a
	}
	exts, mechs := smtpExtensions(lines)
	if m.TLS == TLSStart {
		if !exts["STARTTLS"] {
			l.a.note = "The server does not offer STARTTLS, so no password was sent. Use the TLS mode implicit with port 465, or turn STARTTLS on at the server."
			return l.a
		}
		l.phase = "answer to STARTTLS"
		code, lines, err = l.ask("STARTTLS")
		if err != nil {
			return l.fail(err)
		}
		if code != 220 {
			l.a.note = fmt.Sprintf("The server refused STARTTLS (%d %s), so no password was sent.", code, serverWords(strings.Join(lines, " "), ""))
			return l.a
		}
		l.mark(StageSetup)
		if err := l.startTLS(); err != nil {
			return l.fail(err)
		}
		l.phase = "answer to EHLO after TLS"
		code, lines, err = l.ask("EHLO " + hello)
		if err != nil {
			return l.fail(err)
		}
		if code != 250 {
			l.a.note = fmt.Sprintf("The server refused EHLO after TLS (%d %s).", code, serverWords(strings.Join(lines, " "), ""))
			return l.a
		}
		exts, mechs = smtpExtensions(lines)
	}
	l.mark(StageSetup)
	if m.depth() == DepthReady {
		l.smtpQuit()
		return l.finish()
	}

	if !exts["AUTH"] || (!mechs["PLAIN"] && !mechs["LOGIN"]) {
		l.a.note = "The server offers no sign-in this check knows (AUTH PLAIN or AUTH LOGIN). A server on port 25 often offers none; use the submission port 587 or 465."
		return l.a
	}
	user, pass, _ := m.credentials()
	l.password = pass
	l.phase = "answer to AUTH"
	if mechs["PLAIN"] {
		ir := base64.StdEncoding.EncodeToString([]byte("\x00" + user + "\x00" + pass))
		code, lines, err = l.ask("AUTH PLAIN " + ir)
	} else {
		code, lines, err = l.smtpAuthLogin(user, pass)
	}
	if err != nil {
		return l.fail(err)
	}
	text := serverWords(strings.Join(lines, " "), pass)
	switch {
	case code == 235:
		if !l.a.settle(m, user, pass, false, text) {
			return l.a
		}
	case code == 535 || code == 501:
		if !l.a.settle(m, user, pass, true, text) {
			return l.a
		}
	case code == 454 || code == 421 || code == 451 || code == 452:
		l.a.note = fmt.Sprintf("The server could not sign in right now (%d %s).", code, text)
		return l.a
	default:
		l.a.note = fmt.Sprintf("The server sent an answer to the sign-in this check does not treat as accepted or refused (%d %s).", code, text)
		return l.a
	}
	l.mark(StageLogin)
	l.smtpQuit()
	return l.finish()
}

// smtpAuthLogin runs AUTH LOGIN, which asks for the user name and the password one after the other.
func (l *lineAttempt) smtpAuthLogin(user, pass string) (int, []string, error) {
	code, lines, err := l.ask("AUTH LOGIN")
	if err != nil || code != 334 {
		return code, lines, err
	}
	code, lines, err = l.ask(base64.StdEncoding.EncodeToString([]byte(user)))
	if err != nil || code != 334 {
		return code, lines, err
	}
	return l.ask(base64.StdEncoding.EncodeToString([]byte(pass)))
}

func (l *lineAttempt) smtpQuit() { _ = l.send("QUIT") }
