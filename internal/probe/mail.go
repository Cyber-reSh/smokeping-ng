package probe

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/brightcolor/spng/internal/apperr"
)

// MailLogin describes the sign-in of an IMAP or JMAP check. The password travels in plain form to the probe (and to
// an agent that may run checks with credentials); it never appears in a note.
type MailLogin struct {
	Port              int
	TLS               string // IMAP, POP3, SMTP, FTP: "implicit", "starttls" or, without a secret, "none"
	Path              string // JMAP: the path of the session resource
	Auth              string // JMAP: "basic" or "bearer"; bearer sends the password as token
	Username          string
	Password          string
	ServerName        string // the TLS name when the address is an IP address
	OpenMailbox       bool   // also open INBOX (IMAP EXAMINE, JMAP Mailbox/get)
	VerifyCertificate bool
	FollowRedirects   int // JMAP
	MaxBodyBytes      int // JMAP: the most that is read of an answer
	UserAgent         string
	// Depth is how far the check goes: DepthReady, DepthLogin or DepthReject. Empty means DepthLogin, which is what
	// every check did before depths existed.
	Depth string
	// RejectWith says how a check of the depth reject chooses its wrong credentials: RejectUnknownUser (default)
	// or RejectWrongPassword.
	RejectWith string
	// Trial marks a test round typed in a form. It has its own limit and its own pause, so that a test does not hold
	// back the first round of the check it was a test for.
	Trial bool
	// HelloName is the name an SMTP check gives in EHLO.
	HelloName string
	// SSHAuth is how an SSH or SFTP check proves who it is: SSHPassword, SSHKeyboard or SSHBoth.
	SSHAuth string
	// HostKey is the fingerprint (SHA256:...) the server of an SSH or SFTP check must have; empty accepts any key.
	HostKey string
	// Database is the database a PostgreSQL or MySQL check opens; empty takes the user name (PostgreSQL) or none (MySQL).
	Database string
	// LegacyLogin allows the outdated sign-in methods of a database: the md5 password of PostgreSQL and
	// mysql_native_password of MySQL. Both rest on hashes (MD5, SHA-1) that are no longer safe. Without it a check
	// stops before it sends anything, and the note says how to move the user to the modern method.
	LegacyLogin bool
	// InvalidUsername is the user name RejectUnknownUser signs in as.
	InvalidUsername string
	// RejectMinInterval is the shortest time between two rounds of a check of the depth reject; zero sets no limit.
	RejectMinInterval time.Duration
	// PauseAfterRefusal is how long a check stops signing in after the server refused a sign-in; zero never pauses.
	PauseAfterRefusal time.Duration
}

// maxNoteText is the most of a text from the server that goes into a note.
const maxNoteText = 200

// maskedSecret replaces the password wherever a server repeats it.
const maskedSecret = "••••••"

// refusalBook remembers, per check and settings, until when sign-ins are paused after a refusal. It lives in memory:
// a restart ends every pause.
type refusalBook struct {
	mu    sync.Mutex
	until map[string]time.Time
}

// pausedUntil returns the end of the pause for key, or the zero time when sign-ins may go ahead.
func (b *refusalBook) pausedUntil(key string, now time.Time) time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	until, ok := b.until[key]
	if !ok {
		return time.Time{}
	}
	if !now.Before(until) {
		delete(b.until, key)
		return time.Time{}
	}
	return until
}

// refuse pauses sign-ins for key until the given time and forgets pauses that have ended.
func (b *refusalBook) refuse(key string, until, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.until == nil {
		b.until = map[string]time.Time{}
	}
	for k, t := range b.until {
		if !now.Before(t) {
			delete(b.until, k)
		}
	}
	b.until[key] = until
}

// mailKey identifies a check by everything that decides its sign-in, the password included. Any change of the check
// gives a new key, which ends its pause.
func mailKey(kind, address string, o Options) string {
	text, _ := json.Marshal(o)
	sum := sha256.Sum256([]byte(kind + "\x00" + address + "\x00" + string(text)))
	return hex.EncodeToString(sum[:])
}

// pausedError is the answer of a round during a pause. The scheduler shows it and leaves a gap in the graph.
func pausedError(until time.Time) error {
	return apperr.New("sign_in_paused",
		fmt.Sprintf("Sign-ins are paused until %s because the server refused the last one.", until.UTC().Format("2006-01-02 15:04 UTC")),
		"Correct the user name or the password of the check (saving it ends the pause), or wait until the pause ends.")
}

// refusedNote says that the server refused the sign-in.
func refusedNote(user, serverText, password string) string {
	note := fmt.Sprintf("The server refused the sign-in for %s", user)
	if t := serverWords(serverText, password); t != "" {
		note += " (" + t + ")"
	}
	return note + ". Check the user name and the password of the check."
}

// serverWords makes a text from the server fit for a note: one line, at most maxNoteText characters, the password
// masked.
func serverWords(text, password string) string {
	if password != "" {
		text = strings.ReplaceAll(text, password, maskedSecret)
	}
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(text))
	if r := []rune(text); len(r) > maxNoteText {
		text = string(r[:maxNoteText]) + "…"
	}
	return text
}

// describeTLSError says in words why a TLS handshake failed.
func describeTLSError(err error) string {
	var verify *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &verify):
		return "The certificate is not valid: " + strings.TrimPrefix(verify.Err.Error(), "x509: ") + "."
	case errors.As(err, &unknown), errors.As(err, &hostname), errors.As(err, &invalid):
		return "The certificate is not valid: " + strings.TrimPrefix(err.Error(), "x509: ") + "."
	}
	return ""
}

// mailTLSConfig is the TLS setup of a sign-in. An IP address carries no name for the certificate, so the server name
// of the check stands in; without one the address itself is checked against the certificate.
func mailTLSConfig(address string, m *MailLogin) *tls.Config {
	name := address
	if m.ServerName != "" && isIP(address) {
		name = m.ServerName
	}
	return &tls.Config{ServerName: name, InsecureSkipVerify: !m.VerifyCertificate, MinVersion: tls.VersionTLS12}
}
