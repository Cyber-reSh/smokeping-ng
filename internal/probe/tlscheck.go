package probe

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strings"

	"github.com/brightcolor/spng/internal/apperr"
)

// The protocols a TLS check can start TLS in with their own command, before the handshake.
const (
	StartTLSNone = ""
	StartTLSSMTP = "smtp"
	StartTLSIMAP = "imap"
	StartTLSPOP3 = "pop3"
	StartTLSFTP  = "ftp"
)

// TLSVersions maps the names of the minimum versions of a TLS check to the versions.
var TLSVersions = map[string]uint16{"1.0": tls.VersionTLS10, "1.1": tls.VersionTLS11, "1.2": tls.VersionTLS12, "1.3": tls.VersionTLS13}

// TLSHandshake describes what a TLS check does: it connects, optionally starts TLS with the command of a protocol,
// and runs the handshake. The time is the time until the handshake is done.
type TLSHandshake struct {
	Port              int
	ServerName        string   // the TLS name when the address is an IP address
	StartTLS          string   // StartTLSNone (TLS from the first byte), StartTLSSMTP, StartTLSIMAP, StartTLSPOP3 or StartTLSFTP
	MinVersion        string   // a key of TLSVersions; empty is 1.2
	ALPN              []string // protocols offered in the handshake
	VerifyCertificate bool
	HelloName         string // SMTP: the name in EHLO
}

type tlsProbe struct{}

// NewTLS returns the probe of TLS checks. Every attempt opens a new connection and runs the handshake; the stages
// show the lookup, the connection, the greeting and command of a STARTTLS protocol and the handshake. The end of the
// certificate is reported with the round.
func NewTLS() Probe { return tlsProbe{} }

// Run implements Probe.
func (tlsProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	h := o.TLS
	if h == nil {
		return Result{}, apperr.New("no_tls_check", "The TLS check has nothing to run.", "Open the check and save it again.")
	}
	if h.Port < 1 || h.Port > 65535 {
		return Result{}, invalidPortError("TLS")
	}
	version, ok := TLSVersions[firstOr(h.MinVersion, "1.2")]
	if !ok {
		return Result{}, apperr.New("invalid_setting", "The TLS check has no valid minimum version.", "Choose 1.0, 1.1, 1.2 or 1.3 in the check.")
	}
	switch h.StartTLS {
	case StartTLSNone, StartTLSSMTP, StartTLSIMAP, StartTLSPOP3, StartTLSFTP:
	default:
		return Result{}, apperr.New("invalid_setting", "The TLS check has no valid protocol for STARTTLS.", "Choose none, smtp, imap, pop3 or ftp in the check.")
	}
	if err := CheckSourceAddress(o.SourceAddress); err != nil {
		return Result{}, err
	}
	d, err := GuardedDialer(o.Guard, o.IPVersion, o.SourceAddress, o.Timeout)
	if err != nil {
		return Result{}, err
	}
	res := Result{Sent: o.Count}
	var seen []Timings
	for i := 0; i < o.Count; i++ {
		if i > 0 {
			if err := sleep(ctx, o.PacketInterval); err != nil {
				return Result{}, err
			}
		}
		a := tlsAttempt(ctx, d, address, o, version)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if !a.expires.IsZero() {
			res.CertExpires = a.expires
		}
		switch {
		case a.dialErr != nil && i == 0 && isUnresolvable(a.dialErr):
			return Result{}, ErrHostUnresolvable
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

func firstOr(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

// tlsAttempt makes one connection and runs the handshake.
func tlsAttempt(ctx context.Context, d *net.Dialer, address string, o Options, minVersion uint16) attempt {
	h := o.TLS
	// The line machinery of the sign-in checks carries the connection; its mail settings hold only what TLS needs.
	lo := o
	lo.Mail = &MailLogin{Port: h.Port, ServerName: h.ServerName, VerifyCertificate: h.VerifyCertificate, HelloName: h.HelloName}
	l, failed := openLine(ctx, d, address, lo)
	if l == nil {
		return failed
	}
	defer l.close()
	name := address
	if h.ServerName != "" && isIP(address) {
		name = h.ServerName
	}
	l.tlsCfg = &tls.Config{ServerName: name, InsecureSkipVerify: !h.VerifyCertificate, MinVersion: minVersion, NextProtos: h.ALPN}
	if h.StartTLS != StartTLSNone {
		if note := startTLSDialogue(l, h); note != "" {
			l.a.note = note
			return l.a
		}
	}
	if err := l.startTLS(); err != nil {
		return l.fail(err)
	}
	return l.finish()
}

// startTLSDialogue talks the protocol up to the point where TLS starts. It returns a note when that fails.
func startTLSDialogue(l *lineAttempt, h *TLSHandshake) string {
	refused := func(what, text string) string {
		return fmt.Sprintf("The server refused %s (%s). Check the port and the protocol of the check.", what, serverWords(text, ""))
	}
	switch h.StartTLS {
	case StartTLSSMTP:
		l.phase = "greeting"
		if code, lines, err := l.readReply(); err != nil {
			return l.describe(err)
		} else if code != 220 {
			return refused("the connection", strings.Join(lines, " "))
		}
		l.mark(StageGreeting)
		l.phase = "answer to EHLO"
		name := firstOr(h.HelloName, "localhost")
		if code, lines, err := l.ask("EHLO " + name); err != nil {
			return l.describe(err)
		} else if code != 250 {
			return refused("EHLO", strings.Join(lines, " "))
		}
		l.phase = "answer to STARTTLS"
		if code, lines, err := l.ask("STARTTLS"); err != nil {
			return l.describe(err)
		} else if code != 220 {
			return refused("STARTTLS", strings.Join(lines, " "))
		}
	case StartTLSIMAP:
		l.phase = "greeting"
		line, err := l.readLine()
		if err != nil {
			return l.describe(err)
		}
		if !strings.HasPrefix(line, "* OK") && !strings.HasPrefix(line, "* PREAUTH") {
			return refused("the connection", line)
		}
		l.mark(StageGreeting)
		l.phase = "answer to STARTTLS"
		if err := l.send("a1 STARTTLS"); err != nil {
			return l.describe(err)
		}
		for {
			line, err := l.readLine()
			if err != nil {
				return l.describe(err)
			}
			if strings.HasPrefix(line, "a1 ") {
				if !strings.HasPrefix(line, "a1 OK") {
					return refused("STARTTLS", line)
				}
				break
			}
		}
	case StartTLSPOP3:
		l.phase = "greeting"
		line, err := l.readLine()
		if err != nil {
			return l.describe(err)
		}
		if ok, text := pop3Status(line); !ok {
			return refused("the connection", text)
		}
		l.mark(StageGreeting)
		l.phase = "answer to STLS"
		ok, text, err := l.pop3Command("STLS")
		if err != nil {
			return l.describe(err)
		}
		if !ok {
			return refused("STLS", text)
		}
	case StartTLSFTP:
		l.phase = "greeting"
		if code, lines, err := l.readReply(); err != nil {
			return l.describe(err)
		} else if code != 220 {
			return refused("the connection", strings.Join(lines, " "))
		}
		l.mark(StageGreeting)
		l.phase = "answer to AUTH TLS"
		if code, lines, err := l.ask("AUTH TLS"); err != nil {
			return l.describe(err)
		} else if code != 234 {
			return refused("AUTH TLS", strings.Join(lines, " "))
		}
	}
	l.mark(StageSetup)
	return ""
}
