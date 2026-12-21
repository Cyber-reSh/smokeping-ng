package probe

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

type ldapProbe struct{ loginState }

// NewLDAP returns the probe of LDAP and LDAPS sign-in checks (a simple bind). Every sign-in opens a new connection,
// starts TLS when the check says so (at once for LDAPS, with StartTLS otherwise) and, by the depth of the check,
// reads the root of the directory without a bind (ready), binds with the credentials of the check or binds with
// credentials that must fail. The time runs until the server answers the bind; the unbind comes after the clock stops.
func NewLDAP() Probe { return newLDAP(time.Now) }

func newLDAP(now func() time.Time) *ldapProbe { return &ldapProbe{loginState{now: now}} }

// Run implements Probe.
func (p *ldapProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := checkLoginSetup("LDAP", o.Mail); err != nil {
		return Result{}, err
	}
	if o.Mail.depth() == DepthLogin && o.Mail.Password == "" {
		return Result{}, apperr.New("invalid_setting", "An LDAP sign-in check needs a password.",
			"A bind with a name and no password is an anonymous bind, which many servers accept, so it would prove nothing. Enter the password, or choose the depth ready.")
	}
	return p.run(ctx, "ldap", address, o, func(ctx context.Context, d *net.Dialer) attempt { return ldapSignIn(ctx, d, address, o) })
}

// The numbers of the protocol (RFC 4511): they are part of the format.
const (
	berInteger     = 0x02
	berOctetString = 0x04
	berEnumerated  = 0x0a
	berSequence    = 0x30

	ldapBindRequest    = 0x60
	ldapBindResponse   = 0x61
	ldapUnbindRequest  = 0x42
	ldapSearchRequest  = 0x63
	ldapSearchEntry    = 0x64
	ldapSearchDone     = 0x65
	ldapSearchRef      = 0x73
	ldapExtendedReq    = 0x77
	ldapExtendedResp   = 0x78
	ldapStartTLSOID    = "1.3.6.1.4.1.1466.20037"
	ldapVersion3       = 3
	ldapSimpleAuth     = 0x80
	ldapPresentFilter  = 0x87
	ldapExtensionName  = 0x80
	ldapMaxSearchReply = 64 // the most entries a read of the root of the directory may bring: it brings one
)

// The result codes a note names.
const (
	ldapSuccess               = 0
	ldapStrongerAuthRequired  = 8
	ldapNoSuchObject          = 32
	ldapInvalidDNSyntax       = 34
	ldapInappropriateAuth     = 48
	ldapInvalidCredentials    = 49
	ldapInsufficientAccess    = 50
	ldapBusy                  = 51
	ldapUnavailable           = 52
	ldapUnwillingToPerform    = 53
	ldapConfidentialityNeeded = 13
)

func berLength(n int) []byte {
	switch {
	case n < 0x80:
		return []byte{byte(n)}
	case n < 0x100:
		return []byte{0x81, byte(n)}
	}
	return []byte{0x82, byte(n >> 8), byte(n)}
}

func berTLV(tag byte, content []byte) []byte {
	out := append([]byte{tag}, berLength(len(content))...)
	return append(out, content...)
}

func berInt(tag byte, v int) []byte {
	var b []byte
	for {
		b = append([]byte{byte(v)}, b...)
		v >>= 8
		if v == 0 {
			break
		}
	}
	if b[0]&0x80 != 0 { // a positive number has no sign bit
		b = append([]byte{0}, b...)
	}
	return berTLV(tag, b)
}

func berBool(v bool) []byte {
	if v {
		return berTLV(0x01, []byte{0xff})
	}
	return berTLV(0x01, []byte{0})
}

func ldapMessage(id int, op []byte) []byte {
	return berTLV(berSequence, append(berInt(berInteger, id), op...))
}

// ldapRead reads one LDAPMessage and returns its id, the tag of the operation and the content of the operation.
func (l *lineAttempt) ldapRead() (id int, tag byte, op []byte, err error) {
	var head [2]byte
	if _, err = io.ReadFull(l.r, head[:]); err != nil {
		return 0, 0, nil, err
	}
	if head[0] != berSequence {
		return 0, 0, nil, errReplyUnreadable
	}
	n := int(head[1])
	if n&0x80 != 0 {
		count := n & 0x7f
		if count < 1 || count > 3 {
			return 0, 0, nil, errReplyUnreadable
		}
		raw := make([]byte, count)
		if _, err = io.ReadFull(l.r, raw); err != nil {
			return 0, 0, nil, err
		}
		n = 0
		for _, b := range raw {
			n = n<<8 | int(b)
		}
	}
	if n > maxReplyBytes {
		return 0, 0, nil, errReplyTooLong
	}
	body := make([]byte, n)
	if _, err = io.ReadFull(l.r, body); err != nil {
		return 0, 0, nil, err
	}
	idTag, idBody, rest, ok := berNext(body)
	if !ok || idTag != berInteger || len(idBody) == 0 || len(idBody) > 4 {
		return 0, 0, nil, errReplyUnreadable
	}
	for _, b := range idBody {
		id = id<<8 | int(b)
	}
	tag, op, _, ok = berNext(rest)
	if !ok {
		return 0, 0, nil, errReplyUnreadable
	}
	return id, tag, op, nil
}

// berNext splits the first element from b.
func berNext(b []byte) (tag byte, content, rest []byte, ok bool) {
	if len(b) < 2 {
		return 0, nil, nil, false
	}
	tag = b[0]
	n := int(b[1])
	off := 2
	if n&0x80 != 0 {
		count := n & 0x7f
		if count < 1 || count > 3 || len(b) < 2+count {
			return 0, nil, nil, false
		}
		n = 0
		for _, c := range b[2 : 2+count] {
			n = n<<8 | int(c)
		}
		off = 2 + count
	}
	if len(b) < off+n {
		return 0, nil, nil, false
	}
	return tag, b[off : off+n], b[off+n:], true
}

// ldapResult is the LDAPResult that closes most operations.
type ldapResult struct {
	code    int
	message string
}

func parseLDAPResult(op []byte) (ldapResult, bool) {
	tag, code, rest, ok := berNext(op)
	if !ok || tag != berEnumerated || len(code) != 1 {
		return ldapResult{}, false
	}
	r := ldapResult{code: int(code[0])}
	if _, _, rest, ok = berNext(rest); !ok { // the matched name
		return r, true
	}
	if _, diag, _, ok := berNext(rest); ok {
		r.message = string(diag)
	}
	return r, true
}

// ldapExchange sends one request and reads the answer of the operation with the tag want.
func (l *lineAttempt) ldapExchange(id int, request []byte, want byte) (ldapResult, error) {
	if _, err := l.conn.Write(ldapMessage(id, request)); err != nil {
		return ldapResult{}, err
	}
	for i := 0; i < ldapMaxSearchReply; i++ {
		rid, tag, op, err := l.ldapRead()
		if err != nil {
			return ldapResult{}, err
		}
		if rid == 0 && tag == ldapExtendedResp { // the notice of disconnection: the server ends the connection
			notice, _ := parseLDAPResult(op)
			return ldapResult{}, fmt.Errorf("the server ended the connection (%s)", ldapWords(notice))
		}
		if rid != id {
			return ldapResult{}, errReplyUnreadable
		}
		if tag == ldapSearchEntry || tag == ldapSearchRef {
			continue
		}
		if tag != want {
			return ldapResult{}, errReplyUnreadable
		}
		r, ok := parseLDAPResult(op)
		if !ok {
			return ldapResult{}, errReplyUnreadable
		}
		return r, nil
	}
	return ldapResult{}, errReplyTooLong
}

func ldapBind(user, pass string) []byte {
	var b []byte
	b = append(b, berInt(berInteger, ldapVersion3)...)
	b = append(b, berTLV(berOctetString, []byte(user))...)
	b = append(b, berTLV(ldapSimpleAuth, []byte(pass))...)
	return berTLV(ldapBindRequest, b)
}

// ldapRootDSE asks for the root of the directory: the one entry every server answers without a bind and that
// names what the server holds.
func ldapRootDSE() []byte {
	var b []byte
	b = append(b, berTLV(berOctetString, nil)...) // the base object: the root
	b = append(b, berInt(berEnumerated, 0)...)    // only the base object
	b = append(b, berInt(berEnumerated, 0)...)    // never follow aliases
	b = append(b, berInt(berInteger, 0)...)       // no limit on the number of entries
	b = append(b, berInt(berInteger, 0)...)       // no limit on the time
	b = append(b, berBool(false)...)              // attributes with their values
	b = append(b, berTLV(ldapPresentFilter, []byte("objectClass"))...)
	attrs := append(berTLV(berOctetString, []byte("namingContexts")), berTLV(berOctetString, []byte("supportedLDAPVersion"))...)
	b = append(b, berTLV(berSequence, attrs)...)
	return berTLV(ldapSearchRequest, b)
}

func ldapStartTLS() []byte {
	return berTLV(ldapExtendedReq, berTLV(ldapExtensionName, []byte(ldapStartTLSOID)))
}

func ldapUnbind() []byte { return ldapMessage(0, []byte{ldapUnbindRequest, 0}) }

// ldapUnknownUser gives the name of an unknown user the shape of the name of the real one, because a server reads
// a name as a DN or as user@domain, and a name that does not fit that shape is a different error than a wrong
// user. A name the check carries in that shape itself is used as it is.
func ldapUnknownUser(real, unknown string) string {
	if strings.ContainsAny(unknown, "=@\\") {
		return unknown
	}
	switch {
	case strings.Contains(real, "="): // uid=alice,ou=people,dc=example,dc=org
		attr, rest, _ := strings.Cut(real, "=")
		_, tail, hasTail := strings.Cut(rest, ",")
		if !hasTail {
			return attr + "=" + unknown
		}
		return attr + "=" + unknown + "," + tail
	case strings.Contains(real, "@"):
		_, domain, _ := strings.Cut(real, "@")
		return unknown + "@" + domain
	case strings.Contains(real, "\\"):
		domain, _, _ := strings.Cut(real, "\\")
		return domain + "\\" + unknown
	}
	return unknown
}

func ldapSignIn(ctx context.Context, d *net.Dialer, address string, o Options) attempt {
	m := o.Mail
	l, failed := openLine(ctx, d, address, o)
	if l == nil {
		return failed
	}
	defer l.close()
	id := 0
	next := func() int { id++; return id }
	if m.TLS == TLSImplicit {
		if err := l.startTLS(); err != nil {
			return l.fail(err)
		}
	}
	if m.TLS == TLSStart {
		l.phase = "answer to StartTLS"
		r, err := l.ldapExchange(next(), ldapStartTLS(), ldapExtendedResp)
		if err != nil {
			return l.fail(err)
		}
		if r.code != ldapSuccess {
			l.a.note = fmt.Sprintf("The server refused StartTLS (%s), so no password was sent. Turn StartTLS on at the server, or use LDAPS (the TLS mode implicit, usually port 636).", ldapWords(r))
			return l.a
		}
		l.mark(StageSetup)
		if err := l.startTLS(); err != nil {
			return l.fail(err)
		}
	}

	if m.depth() == DepthReady {
		l.phase = "answer to the read of the root"
		if _, err := l.ldapExchange(next(), ldapRootDSE(), ldapSearchDone); err != nil {
			return l.fail(err)
		}
		// Whatever the server answers, it is ready: it has spoken LDAP back.
		l.mark(StageSetup)
		_, _ = l.conn.Write(ldapUnbind())
		return l.finish()
	}

	user, pass, _ := m.credentials()
	if m.depth() == DepthReject && m.RejectWith != RejectWrongPassword {
		user = ldapUnknownUser(m.Username, user)
	}
	l.password = pass
	l.phase = "answer to the bind"
	r, err := l.ldapExchange(next(), ldapBind(user, pass), ldapBindResponse)
	if err != nil {
		return l.fail(err)
	}
	switch r.code {
	case ldapSuccess:
		if !l.a.settle(m, user, pass, false, "") {
			return l.a
		}
	case ldapInvalidCredentials, ldapNoSuchObject, ldapInappropriateAuth:
		if !l.a.settle(m, user, pass, true, r.message) {
			return l.a
		}
	case ldapInvalidDNSyntax:
		l.a.note = fmt.Sprintf("The server cannot read %q as a name (%s). Write the user name the way the server expects it, as a DN such as uid=probe,ou=people,dc=example,dc=org or as user@example.org.", user, ldapWords(r))
		return l.a
	case ldapConfidentialityNeeded, ldapStrongerAuthRequired:
		l.a.note = fmt.Sprintf("The server wants an encrypted connection for the bind (%s). Choose the TLS mode implicit or starttls.", ldapWords(r))
		return l.a
	case ldapBusy, ldapUnavailable:
		l.a.note = fmt.Sprintf("The server could not take the bind right now (%s).", ldapWords(r))
		return l.a
	case ldapUnwillingToPerform, ldapInsufficientAccess:
		l.a.note = fmt.Sprintf("The server will not bind this user (%s).", ldapWords(r))
		return l.a
	default:
		l.a.note = fmt.Sprintf("The server answered the bind with an error (%s).", ldapWords(r))
		return l.a
	}
	l.mark(StageLogin)

	if m.OpenMailbox && m.depth() == DepthLogin {
		l.phase = "answer to the read of the root"
		if _, err := l.ldapExchange(next(), ldapRootDSE(), ldapSearchDone); err != nil {
			return l.fail(err)
		}
		l.mark(StageWork)
	}
	_, _ = l.conn.Write(ldapUnbind())
	return l.finish()
}

// ldapWords says what the server answered: the code with its name and the message of the server.
func ldapWords(r ldapResult) string {
	text := fmt.Sprintf("code %d", r.code)
	if name := ldapCodeName(r.code); name != "" {
		text += ", " + name
	}
	if msg := serverWords(r.message, ""); msg != "" {
		text += ": " + msg
	}
	return text
}

func ldapCodeName(code int) string {
	switch code {
	case 1:
		return "operations error"
	case ldapStrongerAuthRequired:
		return "stronger authentication required"
	case ldapConfidentialityNeeded:
		return "confidentiality required"
	case ldapNoSuchObject:
		return "no such object"
	case ldapInvalidDNSyntax:
		return "invalid DN syntax"
	case ldapInappropriateAuth:
		return "inappropriate authentication"
	case ldapInvalidCredentials:
		return "invalid credentials"
	case ldapInsufficientAccess:
		return "insufficient access"
	case ldapBusy:
		return "busy"
	case ldapUnavailable:
		return "unavailable"
	case ldapUnwillingToPerform:
		return "unwilling to perform"
	}
	return ""
}
