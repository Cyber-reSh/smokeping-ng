package probe

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // mysql_native_password is defined with SHA-1
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

type mysqlProbe struct{ loginState }

// NewMySQL returns the probe of MySQL and MariaDB sign-in checks. Every sign-in opens a new connection, reads the
// greeting of the server, asks for TLS when the check says so and signs in with the credentials of the check or with
// credentials that must fail. The time of a sign-in runs until the server accepts or refuses; COM_QUIT comes after
// the clock stops. A check has no depth ready: a connection that ends before the sign-in counts as a connection error
// at the server, and after max_connect_errors of them the server blocks this machine.
func NewMySQL() Probe { return newMySQL(time.Now) }

func newMySQL(now func() time.Time) *mysqlProbe { return &mysqlProbe{loginState{now: now}} }

// Run implements Probe.
func (p *mysqlProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := checkLoginSetup("MySQL", o.Mail); err != nil {
		return Result{}, err
	}
	if err := allowTLSModes("MySQL", o.Mail, TLSStart, TLSNone); err != nil { // the client asks for TLS in the handshake
		return Result{}, err
	}
	if o.Mail.depth() == DepthReady {
		return Result{}, apperr.New("invalid_setting", "A MySQL check cannot stop at the depth ready.",
			"A connection that ends before the sign-in counts as a connection error at the server, and after max_connect_errors of them (100 by default) the server blocks this machine. Choose the depth sign-in or wrong sign-in.")
	}
	return p.run(ctx, "mysql", address, o, func(ctx context.Context, d *net.Dialer) attempt { return mysqlSignIn(ctx, d, address, o) })
}

// The numbers of the protocol: they are part of the format.
const (
	myLongPassword   = 0x1
	myLongFlag       = 0x4
	myConnectWithDB  = 0x8
	myProtocol41     = 0x200
	mySSL            = 0x800
	myTransactions   = 0x2000
	mySecureConn     = 0x8000
	myPluginAuth     = 0x80000
	myCharsetUTF8MB4 = 45
	myComQuit        = 0x01
	myComQuery       = 0x03
	pluginNative     = "mysql_native_password"
	pluginCachingSHA = "caching_sha2_password"
)

// myRead reads one packet of the server: three bytes of length, one of sequence number and the payload.
func (l *lineAttempt) myRead() (seq byte, payload []byte, err error) {
	var head [4]byte
	if _, err = io.ReadFull(l.r, head[:]); err != nil {
		return 0, nil, err
	}
	n := int(head[0]) | int(head[1])<<8 | int(head[2])<<16
	if n > maxReplyBytes {
		return 0, nil, errReplyTooLong
	}
	payload = make([]byte, n)
	if _, err = io.ReadFull(l.r, payload); err != nil {
		return 0, nil, err
	}
	return head[3], payload, nil
}

// mySend writes one packet.
func (l *lineAttempt) mySend(seq byte, payload []byte) error {
	n := len(payload)
	buf := append([]byte{byte(n), byte(n >> 8), byte(n >> 16), seq}, payload...)
	_, err := l.conn.Write(buf)
	return err
}

// myError is an ERR packet.
type myError struct {
	code    int
	message string
}

func parseMyError(p []byte) myError {
	e := myError{}
	if len(p) >= 3 {
		e.code = int(binary.LittleEndian.Uint16(p[1:3]))
		rest := p[3:]
		if len(rest) >= 6 && rest[0] == '#' {
			rest = rest[6:]
		}
		e.message = string(rest)
	}
	return e
}

// myHandshake is what the greeting of the server tells the client.
type myHandshake struct {
	version string
	caps    uint32
	salt    []byte
	plugin  string
}

func parseMyHandshake(p []byte) (myHandshake, error) {
	var h myHandshake
	if len(p) < 2 || p[0] != 10 {
		return h, errReplyUnreadable
	}
	end := bytes.IndexByte(p[1:], 0)
	if end < 0 {
		return h, errReplyUnreadable
	}
	h.version = string(p[1 : 1+end])
	rest := p[1+end+1:]
	if len(rest) < 4+8+1+2 {
		return h, errReplyUnreadable
	}
	rest = rest[4:] // the id of the connection
	h.salt = append(h.salt, rest[:8]...)
	rest = rest[8+1:] // the first part of the salt and a filler
	h.caps = uint32(binary.LittleEndian.Uint16(rest[:2]))
	rest = rest[2:]
	if len(rest) >= 1+2+2+1+10 {
		rest = rest[3:] // the character set and the status
		h.caps |= uint32(binary.LittleEndian.Uint16(rest[:2])) << 16
		authLen := int(rest[2])
		rest = rest[3+10:]
		more := max(13, authLen-8)
		if len(rest) < more {
			more = len(rest)
		}
		h.salt = append(h.salt, bytes.TrimRight(rest[:more], "\x00")...)
		rest = rest[more:]
		if h.caps&myPluginAuth != 0 {
			h.plugin = string(bytes.TrimRight(rest, "\x00"))
		}
	}
	return h, nil
}

// myScramble is the answer to the salt of the server for a sign-in method, or false for a method this check does not
// speak. mysql_native_password counts as spoken only when legacy is set: it rests on SHA-1.
func myScramble(plugin, pass string, salt []byte, legacy bool) ([]byte, bool) {
	if plugin == pluginNative && !legacy {
		return nil, false
	}
	if pass == "" {
		return nil, plugin == pluginNative || plugin == pluginCachingSHA
	}
	switch plugin {
	case pluginNative: // SHA1(password) XOR SHA1(salt + SHA1(SHA1(password)))
		first := sha1.Sum([]byte(pass))                                  //nolint:gosec // the protocol says so
		second := sha1.Sum(first[:])                                     //nolint:gosec // the protocol says so
		mix := sha1.Sum(append(append([]byte{}, salt...), second[:]...)) //nolint:gosec // the protocol says so
		out := make([]byte, len(first))
		for i := range out {
			out[i] = first[i] ^ mix[i]
		}
		return out, true
	case pluginCachingSHA: // SHA256(password) XOR SHA256(SHA256(SHA256(password)) + salt)
		first := sha256.Sum256([]byte(pass))
		second := sha256.Sum256(first[:])
		mix := sha256.Sum256(append(append([]byte{}, second[:]...), salt...))
		out := make([]byte, len(first))
		for i := range out {
			out[i] = first[i] ^ mix[i]
		}
		return out, true
	}
	return nil, false
}

// myRefused reports an error that says the credentials were refused.
func (e myError) refused() bool { return e.code == 1045 || e.code == 1698 }

func mysqlSignIn(ctx context.Context, d *net.Dialer, address string, o Options) attempt {
	m := o.Mail
	l, failed := openLine(ctx, d, address, o)
	if l == nil {
		return failed
	}
	defer l.close()

	l.phase = "greeting"
	_, p, err := l.myRead()
	if err != nil {
		return l.fail(err)
	}
	if len(p) > 0 && p[0] == 0xff { // the server turns the connection away before the sign-in
		return myFailure(l, parseMyError(p), "", "", "")
	}
	h, err := parseMyHandshake(p)
	if err != nil {
		return l.fail(err)
	}
	l.mark(StageGreeting)
	if h.caps&myProtocol41 == 0 || h.caps&mySecureConn == 0 {
		l.a.note = fmt.Sprintf("The server (%s) is too old for this check: it does not speak the sign-in of protocol 4.1.", serverWords(h.version, ""))
		return l.a
	}

	flags := uint32(myLongPassword | myLongFlag | myProtocol41 | myTransactions | mySecureConn | myPluginAuth)
	if m.Database != "" {
		flags |= myConnectWithDB
	}
	seq := byte(1)
	if m.TLS == TLSStart {
		if h.caps&mySSL == 0 {
			l.a.note = "The server does not offer TLS, so no password was sent. Turn TLS on at the server (require_secure_transport or a certificate), or choose the TLS mode none for a check that sends no password."
			return l.a
		}
		flags |= mySSL
		req := make([]byte, 32)
		binary.LittleEndian.PutUint32(req[0:], flags)
		binary.LittleEndian.PutUint32(req[4:], 1<<24)
		req[8] = myCharsetUTF8MB4
		if err := l.mySend(seq, req); err != nil {
			return l.fail(err)
		}
		seq++
		if err := l.startTLS(); err != nil {
			return l.fail(err)
		}
	}

	user, pass, _ := m.credentials()
	l.password = pass
	// The first answer uses the method the server offers. Without the old methods allowed, a server that offers
	// mysql_native_password first still gets the answer of caching_sha2_password: a user with the modern method signs
	// in, and for a user with the old one the server asks to switch, which the check refuses before it sends a hash.
	plugin := h.plugin
	if plugin != pluginNative && plugin != pluginCachingSHA {
		plugin = pluginNative
	}
	if plugin == pluginNative && !m.LegacyLogin {
		plugin = pluginCachingSHA
	}
	auth, _ := myScramble(plugin, pass, h.salt, m.LegacyLogin)
	resp := make([]byte, 32, 128)
	binary.LittleEndian.PutUint32(resp[0:], flags)
	binary.LittleEndian.PutUint32(resp[4:], 1<<24)
	resp[8] = myCharsetUTF8MB4
	resp = append(resp, user...)
	resp = append(resp, 0, byte(len(auth)))
	resp = append(resp, auth...)
	if m.Database != "" {
		resp = append(resp, m.Database...)
		resp = append(resp, 0)
	}
	resp = append(resp, plugin...)
	resp = append(resp, 0)
	l.phase = "sign-in"
	if err := l.mySend(seq, resp); err != nil {
		return l.fail(err)
	}

	for {
		l.phase = "answer to the sign-in"
		rseq, p, err := l.myRead()
		if err != nil {
			return l.fail(err)
		}
		seq = rseq + 1
		if len(p) == 0 {
			return l.fail(errReplyUnreadable)
		}
		switch p[0] {
		case 0x00: // OK: the server accepts
			if m.depth() == DepthReject {
				l.a.settle(m, user, pass, false, "")
				return l.a
			}
			l.mark(StageLogin)
			if m.OpenMailbox {
				if note := myQuery(l, pass); note != "" {
					l.a.note = note
					return l.a
				}
			}
			_ = l.mySend(0, []byte{myComQuit})
			return l.finish()
		case 0xff:
			return myFailure(l, parseMyError(p), user, pass, m.Database)
		case 0xfe: // the server asks for another sign-in method
			name, data, _ := bytes.Cut(p[1:], []byte{0})
			if len(p) == 1 { // the old form of the request, from before version 4.1
				l.a.note = "The server asks for the old password format of MySQL before 4.1, which this check does not speak."
				return l.a
			}
			next, ok := myScramble(string(name), pass, bytes.TrimRight(data, "\x00"), m.LegacyLogin)
			if !ok {
				l.a.note = myMethodNote(string(name), pass, m.LegacyLogin)
				return l.a
			}
			plugin = string(name)
			if err := l.mySend(seq, next); err != nil {
				return l.fail(err)
			}
		case 0x01: // more data for the sign-in method
			if plugin != pluginCachingSHA || len(p) < 2 {
				l.a.note = fmt.Sprintf("The server sent data for the sign-in method %s, which this check does not speak.", serverWords(plugin, pass))
				return l.a
			}
			switch p[1] {
			case 0x03: // the server knows the password from an earlier sign-in; the OK follows
			case 0x04: // the server wants the whole password, which a connection with TLS carries
				if err := l.mySend(seq, append([]byte(pass), 0)); err != nil {
					return l.fail(err)
				}
			default:
				l.a.note = "The server answered the sign-in in a way this check does not understand. Use a user with caching_sha2_password."
				return l.a
			}
		default:
			return l.fail(errReplyUnreadable)
		}
	}
}

// myMethodNote says why a check refuses the sign-in method a server asks for, and what to do about it.
func myMethodNote(name, pass string, legacy bool) string {
	if name == pluginNative && !legacy {
		return "The server asks for the sign-in method mysql_native_password, which rests on SHA-1 and is outdated, so no password was sent. " +
			"Move the user to caching_sha2_password at the server, or allow the old sign-in methods in this check (MariaDB servers need that)."
	}
	return fmt.Sprintf("The server asks for the sign-in method %s, which this check does not speak. Use a user with caching_sha2_password.", serverWords(name, pass))
}

// myQuery runs SELECT 1 after the sign-in and returns a note when it fails; the time goes to the stage work.
func myQuery(l *lineAttempt, pass string) string {
	l.phase = "answer to the first query"
	if err := l.mySend(0, append([]byte{myComQuery}, "SELECT 1"...)); err != nil {
		return l.describe(err)
	}
	_, p, err := l.myRead()
	if err != nil {
		return l.describe(err)
	}
	switch {
	case len(p) > 0 && p[0] == 0xff:
		return fmt.Sprintf("The sign-in worked, but the query failed (%s).", serverWords(parseMyError(p).message, pass))
	case len(p) > 0 && p[0] == 0x00: // no result set
		l.mark(StageWork)
		return ""
	}
	columns := int(p[0]) // a result set starts with the number of columns, for one query far below 251
	if len(p) != 1 || columns == 0 || columns > 250 {
		return l.describe(errReplyUnreadable)
	}
	// The column definitions and the end of them, then the rows up to the end of the result.
	ends := 0
	for packets := 0; ends < 2; packets++ {
		_, p, err := l.myRead()
		if err != nil {
			return l.describe(err)
		}
		if packets > columns+1000 {
			return l.describe(errReplyTooLong)
		}
		if len(p) > 0 && p[0] == 0xff {
			return fmt.Sprintf("The sign-in worked, but the query failed (%s).", serverWords(parseMyError(p).message, pass))
		}
		if len(p) > 0 && len(p) < 9 && p[0] == 0xfe {
			ends++
		}
	}
	l.mark(StageWork)
	return ""
}

// myFailure turns an ERR packet into the end of the attempt.
func myFailure(l *lineAttempt, e myError, user, pass, database string) attempt {
	m := l.m
	text := serverWords(e.message, pass)
	switch {
	case e.refused():
		if l.a.settle(m, user, pass, true, e.message) {
			l.mark(StageLogin)
			_ = l.mySend(0, []byte{myComQuit})
			return l.finish()
		}
		return l.a
	case e.code == 1130:
		l.a.note = fmt.Sprintf("The server does not allow sign-ins from this machine (%s). Create the user for this address, or run the check from an address the server accepts.", text)
	case e.code == 1129:
		l.a.note = fmt.Sprintf("The server blocked this machine because of many connection errors (%s). Run FLUSH HOSTS at the server, and avoid checks that end a connection before the sign-in.", text)
	case e.code == 1040 || e.code == 1203:
		l.a.note = fmt.Sprintf("The server has no room for another connection right now (%s).", text)
	case e.code == 1049:
		l.a.note = fmt.Sprintf("The credentials were accepted, but the database %q does not exist. Name an existing database in the check.", database)
	case e.code == 1044:
		l.a.note = fmt.Sprintf("The credentials were accepted, but the user may not open the database %q (%s).", database, text)
	default:
		l.a.note = fmt.Sprintf("The server turned the connection away (%s).", text)
	}
	return l.a
}
