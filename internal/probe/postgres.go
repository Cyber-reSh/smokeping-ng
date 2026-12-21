package probe

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

type postgresProbe struct{ loginState }

// NewPostgres returns the probe of PostgreSQL sign-in checks. Every sign-in opens a new connection, asks for TLS
// (SSLRequest) when the check says so and sends the start-up message. By the depth of the check it stops when the
// server asks for the password (ready), signs in with the credentials of the check or signs in with credentials that
// must fail. The time of a sign-in runs until the server is ready for the first query; Terminate comes after the
// clock stops.
func NewPostgres() Probe { return newPostgres(time.Now) }

func newPostgres(now func() time.Time) *postgresProbe { return &postgresProbe{loginState{now: now}} }

// Run implements Probe.
func (p *postgresProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := checkLoginSetup("PostgreSQL", o.Mail); err != nil {
		return Result{}, err
	}
	if err := allowTLSModes("PostgreSQL", o.Mail, TLSStart, TLSNone); err != nil { // the server upgrades on request
		return Result{}, err
	}
	return p.run(ctx, "postgres", address, o, func(ctx context.Context, d *net.Dialer) attempt { return pgSignIn(ctx, d, address, o) })
}

// The numbers of the protocol (PostgreSQL protocol 3.0): they are part of the format.
const (
	pgProtocol3   = 196608   // version 3.0 of the start-up message
	pgSSLRequest  = 80877103 // the code of the request for TLS
	pgAuthOK      = 0
	pgAuthCleartx = 3
	pgAuthMD5     = 5
	pgAuthSASL    = 10
	pgAuthSASLCon = 11
	pgAuthSASLEnd = 12
	// maxSCRAMIterations is the most rounds of key stretching a check does for a server. A server asks for 4096; a
	// bigger number is a mistake or an attack on the time of the check.
	maxSCRAMIterations = 1 << 20
)

// pgSend writes one message; a type of 0 is the start-up form without a type byte.
func (l *lineAttempt) pgSend(typ byte, body []byte) error {
	var buf bytes.Buffer
	if typ != 0 {
		buf.WriteByte(typ)
	}
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(body)+4))
	buf.Write(n[:])
	buf.Write(body)
	_, err := l.conn.Write(buf.Bytes())
	return err
}

// pgRead reads one message of the server.
func (l *lineAttempt) pgRead() (typ byte, body []byte, err error) {
	var head [5]byte
	if _, err = io.ReadFull(l.r, head[:]); err != nil {
		return 0, nil, err
	}
	typ = head[0]
	if !strings.ContainsRune("REZSKNCTDv", rune(typ)) { // what a server sends from the start-up to the first query
		return 0, nil, errReplyUnreadable
	}
	n := int(binary.BigEndian.Uint32(head[1:])) - 4
	if n < 0 {
		return 0, nil, errReplyUnreadable
	}
	if n > maxReplyBytes {
		return 0, nil, errReplyTooLong
	}
	body = make([]byte, n)
	_, err = io.ReadFull(l.r, body)
	return typ, body, err
}

// pgError holds the fields of an ErrorResponse that a note needs.
type pgError struct{ severity, code, message string }

func parsePGError(body []byte) pgError {
	var e pgError
	for len(body) > 1 {
		field := body[0]
		rest := body[1:]
		end := bytes.IndexByte(rest, 0)
		if end < 0 {
			break
		}
		switch field {
		case 'S':
			e.severity = string(rest[:end])
		case 'C':
			e.code = string(rest[:end])
		case 'M':
			e.message = string(rest[:end])
		}
		body = rest[end+1:]
	}
	return e
}

// refused reports an error that says the credentials were refused. The rule "no pg_hba.conf entry" is a verdict on
// the address of this machine and counts as no refusal of credentials.
func (e pgError) refused() bool {
	return e.code == "28P01" || (e.code == "28000" && !strings.Contains(e.message, "pg_hba.conf"))
}

func pgStartup(user, database string) []byte {
	var b bytes.Buffer
	var v [4]byte
	binary.BigEndian.PutUint32(v[:], pgProtocol3)
	b.Write(v[:])
	for _, kv := range [][2]string{{"user", user}, {"database", database}, {"application_name", "smokeping-ng"}} {
		b.WriteString(kv[0])
		b.WriteByte(0)
		b.WriteString(kv[1])
		b.WriteByte(0)
	}
	b.WriteByte(0)
	return b.Bytes()
}

func pgSignIn(ctx context.Context, d *net.Dialer, address string, o Options) attempt {
	m := o.Mail
	l, failed := openLine(ctx, d, address, o)
	if l == nil {
		return failed
	}
	defer l.close()

	if m.TLS == TLSStart {
		l.phase = "answer to the request for TLS"
		var req [4]byte
		binary.BigEndian.PutUint32(req[:], pgSSLRequest)
		if err := l.pgSend(0, req[:]); err != nil {
			return l.fail(err)
		}
		answer, err := l.r.ReadByte()
		if err != nil {
			return l.fail(err)
		}
		switch answer {
		case 'S':
		case 'N':
			l.a.note = "The server does not offer TLS, so no password was sent. Turn TLS on at the server (ssl = on), or choose the TLS mode none for a check that sends no password."
			return l.a
		default:
			l.a.note = "The server did not answer the request for TLS like a PostgreSQL server. Check the port and the TLS mode of the check."
			return l.a
		}
		l.mark(StageSetup)
		if err := l.startTLS(); err != nil {
			return l.fail(err)
		}
	}

	user, pass, _ := m.credentials()
	if m.depth() == DepthReady {
		user = m.Username // the start-up message needs a name; no password follows
		if user == "" {
			user = m.InvalidUsername
		}
		if user == "" {
			user = "smokeping-ng-probe"
		}
	}
	database := m.Database
	if database == "" {
		database = user
	}
	l.password = pass
	l.phase = "start-up"
	if err := l.pgSend(0, pgStartup(user, database)); err != nil {
		return l.fail(err)
	}

	var scram *scramClient
	for {
		l.phase = "answer to the sign-in"
		typ, body, err := l.pgRead()
		if err != nil {
			return l.fail(err)
		}
		switch typ {
		case 'E':
			return pgFailure(l, parsePGError(body), user, pass, database)
		case 'R':
			if len(body) < 4 {
				return l.fail(errReplyUnreadable)
			}
			code := binary.BigEndian.Uint32(body[:4])
			if m.depth() == DepthReady && code != pgAuthOK {
				// The server asks for a password, and the check has none to give: the server is ready.
				l.mark(StageSetup)
				_ = l.pgSend('X', nil)
				return l.finish()
			}
			switch code {
			case pgAuthOK:
				if m.depth() == DepthReady {
					l.mark(StageSetup)
					_ = l.pgSend('X', nil)
					return l.finish()
				}
				// The server needs no password for this user. A check of the depth reject notices this below.
				if m.depth() == DepthReject {
					l.a.settle(m, user, pass, false, "")
					return l.a
				}
			case pgAuthCleartx:
				if err := l.pgSend('p', append([]byte(pass), 0)); err != nil {
					return l.fail(err)
				}
			case pgAuthMD5:
				if !m.LegacyLogin {
					l.a.note = "The server asks for the password in the outdated md5 form, which rests on MD5, so no password was sent. " +
						"Set the password of the user again with password_encryption = scram-sha-256 and move its entry in pg_hba.conf to scram-sha-256, or allow the old sign-in methods in this check."
					return l.a
				}
				if len(body) < 8 {
					return l.fail(errReplyUnreadable)
				}
				if err := l.pgSend('p', append([]byte(pgMD5Password(user, pass, body[4:8])), 0)); err != nil {
					return l.fail(err)
				}
			case pgAuthSASL:
				if !bytes.Contains(body[4:], []byte("SCRAM-SHA-256\x00")) {
					l.a.note = "The server wants a sign-in method this check does not speak (it offers " + serverWords(strings.ReplaceAll(strings.TrimRight(string(body[4:]), "\x00"), "\x00", ", "), pass) + "). Use a user with SCRAM-SHA-256."
					return l.a
				}
				scram = newSCRAM()
				first := scram.first()
				var msg bytes.Buffer
				msg.WriteString("SCRAM-SHA-256\x00")
				var n [4]byte
				binary.BigEndian.PutUint32(n[:], uint32(len(first)))
				msg.Write(n[:])
				msg.WriteString(first)
				if err := l.pgSend('p', msg.Bytes()); err != nil {
					return l.fail(err)
				}
			case pgAuthSASLCon:
				if scram == nil {
					return l.fail(errReplyUnreadable)
				}
				final, err := scram.final(pass, string(body[4:]))
				if err != nil {
					l.a.note = "The server's answer in the sign-in could not be used: " + err.Error() + "."
					return l.a
				}
				if err := l.pgSend('p', []byte(final)); err != nil {
					return l.fail(err)
				}
			case pgAuthSASLEnd:
				if scram == nil || !scram.verify(string(body[4:])) {
					l.a.note = "The server did not prove that it knows the password (its signature in the sign-in is wrong). Check that the check talks to the right server."
					return l.a
				}
			default:
				l.a.note = fmt.Sprintf("The server wants a sign-in method this check does not speak (code %d). Use a user with a SCRAM-SHA-256 password.", code)
				return l.a
			}
		case 'Z': // ready for the first query: the sign-in is done
			if m.depth() == DepthReject {
				l.a.settle(m, user, pass, false, "")
				return l.a
			}
			l.mark(StageLogin)
			if m.OpenMailbox {
				l.phase = "answer to the first query"
				if err := l.pgSend('Q', append([]byte("SELECT 1"), 0)); err != nil {
					return l.fail(err)
				}
				for {
					typ, body, err := l.pgRead()
					if err != nil {
						return l.fail(err)
					}
					if typ == 'E' {
						l.a.note = fmt.Sprintf("The sign-in worked, but the query failed (%s).", serverWords(parsePGError(body).message, pass))
						return l.a
					}
					if typ == 'Z' {
						break
					}
				}
				l.mark(StageWork)
			}
			_ = l.pgSend('X', nil)
			return l.finish()
		default: // parameter status, backend key data, notices
		}
	}
}

// pgFailure turns an ErrorResponse into the end of the attempt.
func pgFailure(l *lineAttempt, e pgError, user, pass, database string) attempt {
	m := l.m
	switch {
	case e.refused():
		if l.a.settle(m, user, pass, true, e.message) {
			l.mark(StageLogin)
			_ = l.pgSend('X', nil)
			return l.finish()
		}
		return l.a
	case strings.Contains(e.message, "pg_hba.conf"):
		l.a.note = fmt.Sprintf("The server has no rule that lets this machine sign in (%s). Add one to pg_hba.conf, or run the check from an address the server accepts.", serverWords(e.message, pass))
	case e.code == "3D000":
		l.a.note = fmt.Sprintf("The credentials were accepted, but the database %q does not exist. Name an existing database in the check.", database)
	case e.code == "42501":
		l.a.note = fmt.Sprintf("The credentials were accepted, but the user may not open the database %q (%s).", database, serverWords(e.message, pass))
	case strings.HasPrefix(e.code, "53") || e.code == "57P03":
		l.a.note = fmt.Sprintf("The server could not take the connection right now (%s).", serverWords(e.message, pass))
	default:
		l.a.note = fmt.Sprintf("The server turned the connection away (%s).", serverWords(e.message, pass))
	}
	return l.a
}

// pgMD5Password is the answer to the request for an md5 password: "md5" and the hash of the hash of the password and
// the user name, with the salt of the server. The server decides the method; a check that signs in has to speak it.
func pgMD5Password(user, pass string, salt []byte) string {
	inner := md5.Sum([]byte(pass + user))                                   //nolint:gosec // the protocol says so
	outer := md5.Sum(append([]byte(hex.EncodeToString(inner[:])), salt...)) //nolint:gosec // the protocol says so
	return "md5" + hex.EncodeToString(outer[:])
}

// scramClient holds one sign-in by SCRAM-SHA-256 (RFC 5802 and 7677) as PostgreSQL speaks it: the user name is the
// one of the start-up message, so the message carries an empty one.
type scramClient struct {
	nonce     string
	firstBare string
	serverSig []byte
}

func newSCRAM() *scramClient {
	buf := make([]byte, 18)
	_, _ = rand.Read(buf)
	return &scramClient{nonce: base64.StdEncoding.EncodeToString(buf)}
}

// first is the first message of the client.
func (c *scramClient) first() string {
	c.firstBare = "n=,r=" + c.nonce
	return "n,," + c.firstBare
}

// final answers the first message of the server and returns the final message of the client.
func (c *scramClient) final(password, serverFirst string) (string, error) {
	var nonce, salt string
	iter := 0
	for _, part := range strings.Split(serverFirst, ",") {
		switch {
		case strings.HasPrefix(part, "r="):
			nonce = part[2:]
		case strings.HasPrefix(part, "s="):
			salt = part[2:]
		case strings.HasPrefix(part, "i="):
			iter, _ = strconv.Atoi(part[2:])
		}
	}
	if !strings.HasPrefix(nonce, c.nonce) || len(nonce) == len(c.nonce) {
		return "", errors.New("its nonce does not extend the one of the check")
	}
	rawSalt, err := base64.StdEncoding.DecodeString(salt)
	if err != nil || len(rawSalt) == 0 {
		return "", errors.New("its salt is not readable")
	}
	if iter < 1 || iter > maxSCRAMIterations {
		return "", fmt.Errorf("it asks for %d rounds of key stretching, which is more than %d", iter, maxSCRAMIterations)
	}
	salted, err := pbkdf2.Key(sha256.New, password, rawSalt, iter, sha256.Size)
	if err != nil {
		return "", err
	}
	mac := func(key []byte, msg string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	clientKey := mac(salted, "Client Key")
	stored := sha256.Sum256(clientKey)
	withoutProof := "c=biws,r=" + nonce
	authMessage := c.firstBare + "," + serverFirst + "," + withoutProof
	sig := mac(stored[:], authMessage)
	proof := make([]byte, len(clientKey))
	for i := range proof {
		proof[i] = clientKey[i] ^ sig[i]
	}
	c.serverSig = mac(mac(salted, "Server Key"), authMessage)
	return withoutProof + ",p=" + base64.StdEncoding.EncodeToString(proof), nil
}

// verify checks the final message of the server: it proves that the server knows the password.
func (c *scramClient) verify(serverFinal string) bool {
	v := strings.TrimPrefix(serverFinal, "v=")
	got, err := base64.StdEncoding.DecodeString(v)
	return err == nil && hmac.Equal(got, c.serverSig)
}
