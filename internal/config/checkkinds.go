package config

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/probe"
)

// CheckKinds lists the kinds of checks in the order the interface offers them.
var CheckKinds = []string{"icmp", "tcp", "http", "dns", "imap", "jmap", "pop3", "smtp", "ftp"}

// ValidCheckKind reports whether kind is one of CheckKinds.
func ValidCheckKind(kind string) bool {
	for _, k := range CheckKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// DNSTypes lists the record types a DNS check can ask for.
var DNSTypes = probe.DNSTypes

// The keys of Check.Settings that only some kinds know.
const (
	CheckPort              = "port"
	CheckScheme            = "scheme"
	CheckPath              = "path"
	CheckMethod            = "method"
	CheckBody              = "body"
	CheckHeaders           = "headers"
	CheckHeadersSealed     = "headersSealed" // set by the server after it sealed the headers; never accepted as input
	CheckServerName        = "serverName"
	CheckOKStatus          = "okStatus"
	CheckExpectText        = "expectText"
	CheckFollowRedirects   = "followRedirects"
	CheckVerifyCertificate = "verifyCertificate"
	CheckName              = "name"
	CheckType              = "type"
	CheckServer            = "server"
	CheckExpect            = "expect"
	CheckTLS               = "tls"
	CheckAuth              = "auth"
	CheckUsername          = "username"
	CheckPassword          = "password"
	CheckPasswordSealed    = "passwordSealed" // set by the server after it sealed the password; never accepted as input
	CheckOpenMailbox       = "openMailbox"
	CheckLookup            = "lookup" // "include" or "exclude": whether the name lookup counts in the time
	CheckDepth             = "depth"  // how far a sign-in check goes: "ready", "login" or "reject"
	CheckRejectWith        = "rejectWith"
	CheckInvalidUsername   = "invalidUsername"
)

// The depths of a sign-in check. The depth decides what the check sends and what its time covers.
const (
	// DepthReady stops once the server is ready for a sign-in. No credentials are needed or sent.
	DepthReady = "ready"
	// DepthLogin signs in with the credentials of the check; the time ends when the server accepts. A check without
	// a depth is one of these.
	DepthLogin = "login"
	// DepthReject signs in with credentials that must fail; the time ends when the server refuses.
	DepthReject = "reject"
)

// Depths lists the depths in the order of their reach.
var Depths = []string{DepthReady, DepthLogin, DepthReject}

// LoginKinds are the kinds that can sign in to a service. Their password is sealed like the headers of an HTTP check.
var LoginKinds = []string{"imap", "jmap", "pop3", "smtp", "ftp"}

// IsLoginKind reports whether kind can sign in to a service.
func IsLoginKind(kind string) bool {
	for _, k := range LoginKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// The limits of free text fields. They keep a request or a stored entry to a sensible size; they are limits of
// the format, not behaviour a person would tune.
const (
	maxPathLength   = 2000
	maxBodyLength   = 64 * 1024
	maxExpectLength = 1000
	maxHeaderCount  = 30
	maxHostLength   = 253
	maxUserLength   = 320
	maxSecretLength = 1024
)

// keyDef says how one key of a check's own settings is checked: against a global setting (global), or with its
// own function (custom). whole marks numbers.
type keyDef struct {
	label  string
	global string
	whole  bool
	custom func(raw any) (any, error)
}

func commonKeys(kind, countLabel string) map[string]keyDef {
	return map[string]keyDef{
		CheckCount:         {label: countLabel, global: "probe." + kind + ".count", whole: true},
		CheckIPVersion:     {label: "The IP version", global: "probe." + kind + ".ip_version"},
		CheckSourceAddress: {label: "The source address", global: "probe." + kind + ".source_address"},
	}
}

var kindKeys = buildKindKeys()

func buildKindKeys() map[string]map[string]keyDef {
	icmp := commonKeys("icmp", "The number of pings")
	icmp[CheckPacketSize] = keyDef{label: "The packet size", global: "probe.icmp.packet_size", whole: true}

	tcp := commonKeys("tcp", "The number of connections")
	tcp[CheckLookup] = lookupKey("tcp")
	tcp[CheckPort] = keyDef{label: "The port", custom: portValue("The port")}

	http := commonKeys("http", "The number of requests")
	http[CheckLookup] = lookupKey("http")
	http[CheckPort] = keyDef{label: "The port", custom: portValue("The port")}
	http[CheckScheme] = keyDef{label: "The scheme", custom: enumValue("The scheme", "http", "https")}
	http[CheckPath] = keyDef{label: "The path", custom: pathValue}
	http[CheckMethod] = keyDef{label: "The method", custom: enumValue("The method", "GET", "HEAD", "POST")}
	http[CheckBody] = keyDef{label: "The body", custom: bodyValue}
	http[CheckHeaders] = keyDef{label: "The headers", custom: headersValue}
	http[CheckServerName] = keyDef{label: "The server name", custom: hostValue("The server name")}
	http[CheckOKStatus] = keyDef{label: "The accepted statuses", custom: okStatusValue}
	http[CheckExpectText] = keyDef{label: "The expected text", custom: textValue("The expected text", maxExpectLength)}
	http[CheckFollowRedirects] = keyDef{label: "The number of redirects", global: "probe.http.follow_redirects", whole: true}
	http[CheckVerifyCertificate] = keyDef{label: "The certificate check", custom: onOffValue}

	dns := commonKeys("dns", "The number of queries")
	dns[CheckName] = keyDef{label: "The name", custom: hostValue("The name")}
	dns[CheckType] = keyDef{label: "The record type", custom: enumValue("The record type", DNSTypes...)}
	dns[CheckServer] = keyDef{label: "The server", custom: serverValue}
	dns[CheckExpect] = keyDef{label: "The expected value", custom: textValue("The expected value", maxExpectLength)}

	imap := mailKeys("imap")
	imap[CheckTLS] = keyDef{label: "The TLS mode", custom: enumValue("The TLS mode", "implicit", "starttls")}
	imap[CheckOpenMailbox] = keyDef{label: "Open the mailbox", custom: onOffNamed("Open the mailbox")}

	jmap := mailKeys("jmap")
	jmap[CheckPath] = keyDef{label: "The path", custom: pathValue}
	jmap[CheckAuth] = keyDef{label: "The sign-in method", custom: enumValue("The sign-in method", "basic", "bearer")}
	jmap[CheckFollowRedirects] = keyDef{label: "The number of redirects", global: "probe.http.follow_redirects", whole: true}

	jmap[CheckOpenMailbox] = keyDef{label: "Open the mailbox", custom: onOffNamed("Open the mailbox")}

	kinds := map[string]map[string]keyDef{"icmp": icmp, "tcp": tcp, "http": http, "dns": dns, "imap": imap, "jmap": jmap}
	for _, k := range loginKinds {
		keys := mailKeys(k.kind)
		keys[CheckTLS] = keyDef{label: "The TLS mode", custom: enumValue("The TLS mode", "implicit", "starttls", "none")}
		if k.kind != "smtp" { // an SMTP check has nothing to open after the sign-in
			keys[CheckOpenMailbox] = keyDef{label: "The step after the sign-in", custom: onOffNamed("The step after the sign-in")}
		}
		kinds[k.kind] = keys
	}
	return kinds
}

// lookupKey is the key that says whether the name lookup counts in the time of a kind.
func lookupKey(kind string) keyDef {
	return keyDef{label: "The name lookup", global: "probe." + kind + ".lookup"}
}

// mailKeys are the keys both kinds of mail sign-in share.
func mailKeys(kind string) map[string]keyDef {
	keys := commonKeys(kind, "The number of sign-ins")
	keys[CheckLookup] = lookupKey(kind)
	keys[CheckPort] = keyDef{label: "The port", custom: portValue("The port")}
	keys[CheckUsername] = keyDef{label: "The user name", custom: userValue}
	keys[CheckPassword] = keyDef{label: "The password", custom: passwordValue}
	keys[CheckDepth] = keyDef{label: "The depth", custom: enumValue("The depth", Depths...)}
	keys[CheckRejectWith] = keyDef{label: "The wrong credentials", custom: enumValue("The wrong credentials", "unknown_user", "wrong_password")}
	keys[CheckInvalidUsername] = keyDef{label: "The unknown user name", custom: userValue}
	keys[CheckVerifyCertificate] = keyDef{label: "The certificate check", custom: onOffValue}
	keys[CheckServerName] = keyDef{label: "The server name", custom: hostValue("The server name")}
	return keys
}

// CheckSettingKeys returns the keys a check of this kind may set, sorted.
func CheckSettingKeys(kind string) []string {
	keys := make([]string, 0, len(kindKeys[kind]))
	for k := range kindKeys[kind] {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// NormalizeCheckSettings checks the own settings of a check of the given kind against the rules of the global
// settings and returns them in their stored form. A value that is null or empty is dropped, which makes the
// check follow the global setting again. The error is an *apperr.Error that names the key and what to do.
//
// Headers come out as a list of "Name: value" texts in plain form. The server seals them before saving; see
// CheckHeadersSealed.
func NormalizeCheckSettings(kind string, in map[string]any) (map[string]any, error) {
	keys, ok := kindKeys[kind]
	if !ok {
		return nil, apperr.New("unknown_check_kind",
			fmt.Sprintf("The check kind %q is not available.", kind),
			fmt.Sprintf("Use one of: %s.", strings.Join(CheckKinds, ", ")))
	}
	out := map[string]any{}
	for key, raw := range in {
		def, ok := keys[key]
		if !ok {
			return nil, apperr.New("unknown_check_setting",
				fmt.Sprintf("A check has no setting named %q.", key),
				fmt.Sprintf("Use one of: %s.", strings.Join(CheckSettingKeys(kind), ", ")))
		}
		if def.custom != nil {
			v, err := def.custom(raw)
			if err != nil {
				return nil, err
			}
			if v != nil {
				out[key] = v
			}
			continue
		}
		text, err := settingText(def.label, raw)
		if err != nil {
			return nil, err
		}
		if text == "" {
			continue
		}
		if err := Validate(def.global, text); err != nil {
			e := err.(*apperr.Error)
			return nil, apperr.New(e.Code, strings.Replace(e.Message, def.global, def.label, 1), e.Hint)
		}
		if n, err := strconv.Atoi(text); err == nil && def.whole {
			out[key] = n
		} else {
			out[key] = text
		}
	}
	if kind == "tcp" && out[CheckPort] == nil {
		return nil, portError("A TCP check needs a port.")
	}
	if out[CheckBody] != nil && out[CheckMethod] != "POST" {
		return nil, apperr.New("body_needs_post", "A body can only be sent with the method POST.", "Set the method to POST or remove the body.")
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func portError(message string) error {
	return apperr.New("invalid_port", message, "Use a port from 1 to 65535.")
}

func portValue(label string) func(any) (any, error) {
	return func(raw any) (any, error) {
		text, err := settingText(label, raw)
		if err != nil || text == "" {
			return nil, err
		}
		n, convErr := strconv.Atoi(text)
		if convErr != nil {
			return nil, portError(fmt.Sprintf("%s must be a whole number, got %q.", label, text))
		}
		if n < 1 || n > 65535 {
			return nil, portError(fmt.Sprintf("%s %d lies outside 1 to 65535.", label, n))
		}
		return n, nil
	}
}

func enumValue(label string, options ...string) func(any) (any, error) {
	return func(raw any) (any, error) {
		text, err := settingText(label, raw)
		if err != nil || text == "" {
			return nil, err
		}
		for _, o := range options {
			if strings.EqualFold(o, text) {
				return o, nil
			}
		}
		return nil, apperr.New("invalid_setting", fmt.Sprintf("%s must be one of: %s.", label, strings.Join(options, ", ")), "Choose one of the listed values.")
	}
}

func pathValue(raw any) (any, error) {
	text, err := settingText("The path", raw)
	if err != nil || text == "" {
		return nil, err
	}
	if !strings.HasPrefix(text, "/") {
		return nil, apperr.New("invalid_setting", "The path must start with /.", "Write the path as in the address bar, for example /health.")
	}
	if len(text) > maxPathLength || strings.IndexFunc(text, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0 {
		return nil, apperr.New("invalid_setting", "The path must not contain spaces or control characters.",
			fmt.Sprintf("Write the path as in the address bar, at most %d characters.", maxPathLength))
	}
	return text, nil
}

func bodyValue(raw any) (any, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case string:
		if v == "" {
			return nil, nil
		}
		if len(v) > maxBodyLength {
			return nil, apperr.New("invalid_setting", fmt.Sprintf("The body is longer than %d characters.", maxBodyLength), "Shorten the body.")
		}
		return v, nil
	}
	return nil, apperr.New("invalid_setting", "The body has a value of the wrong type.", "Use a text.")
}

func textValue(label string, max int) func(any) (any, error) {
	return func(raw any) (any, error) {
		text, err := settingText(label, raw)
		if err != nil || text == "" {
			return nil, err
		}
		if len(text) > max {
			return nil, apperr.New("invalid_setting", fmt.Sprintf("%s is longer than %d characters.", label, max), "Shorten the text.")
		}
		return text, nil
	}
}

var (
	headerNamePattern = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
	hostPattern       = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.-]*[A-Za-z0-9_.])?$`)
)

func headersValue(raw any) (any, error) {
	var lines []string
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case []string:
		lines = v
	case []any:
		for i, x := range v {
			s, ok := x.(string)
			if !ok {
				return nil, apperr.New("invalid_header", fmt.Sprintf("Header %d is not a text.", i+1), "Write each header as a text like Name: value.")
			}
			lines = append(lines, s)
		}
	default:
		return nil, apperr.New("invalid_header", "The headers must be a list.", "Send the headers as a list of texts like Name: value.")
	}
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		bad := apperr.New("invalid_header", fmt.Sprintf("Header %d is not written as \"Name: value\".", i+1),
			"Write one header per entry, for example Accept: application/json. The name may hold letters, digits and the characters of RFC 9110, and the value must not be empty or span lines.")
		if strings.ContainsAny(line, "\r\n\x00") {
			return nil, bad
		}
		name, value, ok := strings.Cut(line, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || !headerNamePattern.MatchString(name) || value == "" {
			return nil, bad
		}
		out = append(out, name+": "+value)
	}
	if len(out) > maxHeaderCount {
		return nil, apperr.New("invalid_header", fmt.Sprintf("A check may send at most %d headers, got %d.", maxHeaderCount, len(out)), "Remove the headers you do not need.")
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func hostValue(label string) func(any) (any, error) {
	return func(raw any) (any, error) {
		text, err := settingText(label, raw)
		if err != nil || text == "" {
			return nil, err
		}
		if len(text) > maxHostLength || !hostPattern.MatchString(text) {
			return nil, apperr.New("invalid_setting", fmt.Sprintf("%s %q is not a valid host name.", label, text), "Use letters, digits, hyphens and dots, for example api.example.org.")
		}
		return text, nil
	}
}

func okStatusValue(raw any) (any, error) {
	text, err := settingText("The accepted statuses", raw)
	if err != nil || text == "" {
		return nil, err
	}
	if re := ruleStatusList(text); re != nil {
		return nil, apperr.New("invalid_setting", re.message, re.hint)
	}
	return text, nil
}

func onOffValue(raw any) (any, error) { return onOffNamed("The certificate check")(raw) }

// onOffNamed reads a switch that is on or off; label names it in the error.
func onOffNamed(label string) func(any) (any, error) {
	return func(raw any) (any, error) { return onOff(label, raw) }
}

func onOff(label string, raw any) (any, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case bool:
		if v {
			return "on", nil
		}
		return "off", nil
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "":
			return nil, nil
		case "on":
			return "on", nil
		case "off":
			return "off", nil
		}
	}
	return nil, apperr.New("invalid_setting", label+" must be on or off.", "Choose on or off.")
}

// userValue checks the user name of a mail sign-in: one line of text.
func userValue(raw any) (any, error) {
	text, err := settingText("The user name", raw)
	if err != nil || text == "" {
		return nil, err
	}
	if len(text) > maxUserLength || strings.IndexFunc(text, func(r rune) bool { return r < ' ' || r == 0x7f }) >= 0 {
		return nil, apperr.New("invalid_setting", "The user name must be one line without control characters.",
			fmt.Sprintf("Enter the user name of the mailbox, at most %d characters.", maxUserLength))
	}
	return text, nil
}

// passwordValue checks the password of a mail sign-in. Spaces at the ends count: the value is taken as typed.
func passwordValue(raw any) (any, error) {
	text, ok := raw.(string)
	if raw == nil || (ok && text == "") {
		return nil, nil
	}
	if !ok {
		return nil, apperr.New("invalid_setting", "The password has a value of the wrong type.", "Enter the password as text.")
	}
	if len(text) > maxSecretLength || strings.ContainsAny(text, "\r\n\x00") {
		return nil, apperr.New("invalid_setting", "The password must be one line.",
			fmt.Sprintf("Enter the password without line breaks, at most %d characters.", maxSecretLength))
	}
	return text, nil
}

func serverValue(raw any) (any, error) {
	text, err := settingText("The server", raw)
	if err != nil || text == "" {
		return nil, err
	}
	if re := ruleResolverAddress(text); re != nil {
		return nil, apperr.New("invalid_setting", "The server: "+re.message, re.hint)
	}
	return text, nil
}

// ---- typed settings of a check, ready for a probe ----

// TCPCheck is what a TCP check measures with: its own settings where it has them, the global settings otherwise.
type TCPCheck struct {
	Port          int
	Count         int
	IPVersion     int // 0 (auto), 4 or 6
	SourceAddress string
}

// HTTPCheck is what an HTTP check measures with. Headers hold the plain headers (a test run); HeadersSealed
// holds the sealed form of a saved check, which the caller opens.
type HTTPCheck struct {
	Scheme            string
	Port              int
	Path              string
	Method            string
	Body              string
	Headers           []string
	HeadersSealed     string
	ServerName        string
	OKStatus          string
	ExpectText        string
	Count             int
	FollowRedirects   int
	VerifyCertificate bool
	IPVersion         int
	SourceAddress     string
}

// DNSCheck is what a DNS check measures with. Name is empty when the check asks for the name of its host.
type DNSCheck struct {
	Name          string
	Type          string
	Server        string
	Expect        string
	Count         int
	IPVersion     int
	SourceAddress string
}

// MailCheck is what a sign-in check (IMAP, JMAP, POP3, SMTP, FTP) measures with. Password holds the plain password
// (a test run); PasswordSealed holds the sealed form of a saved check, which the caller opens.
type MailCheck struct {
	Port              int
	TLS               string // IMAP, POP3, SMTP, FTP: implicit or starttls, and for the last three also none
	Path              string // JMAP: the path of the session resource
	Auth              string // JMAP: basic or bearer
	Username          string
	Password          string
	PasswordSealed    string
	ServerName        string
	OpenMailbox       bool
	VerifyCertificate bool
	FollowRedirects   int // JMAP
	Count             int
	IPVersion         int
	SourceAddress     string
	Depth             string // ready, login or reject
	RejectWith        string // reject: unknown_user or wrong_password
	InvalidUsername   string // reject: the user name of unknown_user
	HelloName         string // SMTP: the name in EHLO
}

// SendsPassword reports whether the check sends its password to the server: only at the depth login. A check that
// stops at ready or signs in with wrong credentials has no use for it, so it is not even handed to the probe.
func (m MailCheck) SendsPassword() bool { return m.Depth == DepthLogin }

// SendsUsername reports whether the check sends its user name: at the depth login and, with the wrong password of
// the user, at the depth reject.
func (m MailCheck) SendsUsername() bool {
	return m.Depth == DepthLogin || (m.Depth == DepthReject && m.RejectWith == "wrong_password")
}

// ResolveMail combines the own settings of a sign-in check with the global ones.
func ResolveMail(kind string, own map[string]any, v Values) MailCheck {
	prefix := "probe." + kind + "."
	m := MailCheck{
		Port:           firstPositive(ownInt(own, CheckPort), v.Int(prefix+"port")),
		Username:       ownString(own, CheckUsername),
		Password:       ownString(own, CheckPassword),
		PasswordSealed: ownString(own, CheckPasswordSealed),
		ServerName:     ownString(own, CheckServerName),
		OpenMailbox:    ownString(own, CheckOpenMailbox) == "on",
		Count:          firstPositive(ownInt(own, CheckCount), v.Int(prefix+"count")),
		IPVersion:      versionOf(firstNonEmpty(ownString(own, CheckIPVersion), v.String(prefix+"ip_version"))),
		SourceAddress:  firstNonEmpty(ownString(own, CheckSourceAddress), v.String(prefix+"source_address")),
	}
	m.VerifyCertificate = firstNonEmpty(ownString(own, CheckVerifyCertificate), v.String(prefix+"verify_certificate")) == "on"
	m.Depth = firstNonEmpty(ownString(own, CheckDepth), DepthLogin)
	m.RejectWith = firstNonEmpty(ownString(own, CheckRejectWith), v.String("probe.login.reject_with"))
	m.InvalidUsername = firstNonEmpty(ownString(own, CheckInvalidUsername), v.String("probe.login.invalid_username"))
	if m.Depth == DepthReject && ownInt(own, CheckCount) == 0 {
		m.Count = v.Int("probe.login.reject_count") // a wrong sign-in is a failed login in the log of the server
	}
	if kind != "jmap" {
		m.TLS = firstNonEmpty(ownString(own, CheckTLS), v.String(prefix+"tls"))
		m.HelloName = v.String("probe.smtp.ehlo_name")
		return m
	}
	m.Path = firstNonEmpty(ownString(own, CheckPath), v.String("probe.jmap.path"))
	m.Auth = firstNonEmpty(ownString(own, CheckAuth), "basic")
	if _, ok := own[CheckFollowRedirects]; ok {
		m.FollowRedirects = ownInt(own, CheckFollowRedirects)
	} else {
		m.FollowRedirects = v.Int("probe.http.follow_redirects")
	}
	return m
}

// ExcludesLookup reports whether a check of this kind leaves the time of the name lookup out of its time: its own
// setting, else probe.<kind>.lookup.
func ExcludesLookup(kind string, own map[string]any, v Values) bool {
	switch {
	case kind == "tcp" || kind == "http" || IsLoginKind(kind):
	default:
		return false // a ping and a DNS check have no lookup of their own to leave out
	}
	return firstNonEmpty(ownString(own, CheckLookup), v.String("probe."+kind+".lookup")) == "exclude"
}

func ownInt(m map[string]any, key string) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

func ownString(m map[string]any, key string) string { s, _ := m[key].(string); return s }

func ownStrings(m map[string]any, key string) []string {
	switch v := m[key].(type) {
	case []string:
		return append([]string(nil), v...)
	case []any:
		var out []string
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func versionOf(s string) int {
	switch s {
	case "4":
		return 4
	case "6":
		return 6
	}
	return 0
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func firstPositive(a, b int) int {
	if a > 0 {
		return a
	}
	return b
}

// ResolveTCP combines the own settings of a TCP check with the global ones.
func ResolveTCP(own map[string]any, v Values) TCPCheck {
	return TCPCheck{
		Port:          ownInt(own, CheckPort),
		Count:         firstPositive(ownInt(own, CheckCount), v.Int("probe.tcp.count")),
		IPVersion:     versionOf(firstNonEmpty(ownString(own, CheckIPVersion), v.String("probe.tcp.ip_version"))),
		SourceAddress: firstNonEmpty(ownString(own, CheckSourceAddress), v.String("probe.tcp.source_address")),
	}
}

// ResolveHTTP combines the own settings of an HTTP check with the global ones.
func ResolveHTTP(own map[string]any, v Values) HTTPCheck {
	h := HTTPCheck{
		Scheme:        firstNonEmpty(ownString(own, CheckScheme), "https"),
		Port:          ownInt(own, CheckPort),
		Path:          firstNonEmpty(ownString(own, CheckPath), "/"),
		Method:        firstNonEmpty(ownString(own, CheckMethod), "GET"),
		Body:          ownString(own, CheckBody),
		Headers:       ownStrings(own, CheckHeaders),
		HeadersSealed: ownString(own, CheckHeadersSealed),
		ServerName:    ownString(own, CheckServerName),
		OKStatus:      firstNonEmpty(ownString(own, CheckOKStatus), v.String("probe.http.ok_status")),
		ExpectText:    ownString(own, CheckExpectText),
		Count:         firstPositive(ownInt(own, CheckCount), v.Int("probe.http.count")),
		IPVersion:     versionOf(firstNonEmpty(ownString(own, CheckIPVersion), v.String("probe.http.ip_version"))),
		SourceAddress: firstNonEmpty(ownString(own, CheckSourceAddress), v.String("probe.http.source_address")),
	}
	if h.Port == 0 {
		h.Port = defaultHTTPPort(h.Scheme)
	}
	if _, ok := own[CheckFollowRedirects]; ok {
		h.FollowRedirects = ownInt(own, CheckFollowRedirects)
	} else {
		h.FollowRedirects = v.Int("probe.http.follow_redirects")
	}
	h.VerifyCertificate = firstNonEmpty(ownString(own, CheckVerifyCertificate), v.String("probe.http.verify_certificate")) == "on"
	return h
}

// ResolveDNS combines the own settings of a DNS check with the global ones.
func ResolveDNS(own map[string]any, v Values) DNSCheck {
	return DNSCheck{
		Name:          ownString(own, CheckName),
		Type:          firstNonEmpty(ownString(own, CheckType), "A"),
		Server:        ownString(own, CheckServer),
		Expect:        ownString(own, CheckExpect),
		Count:         firstPositive(ownInt(own, CheckCount), v.Int("probe.dns.count")),
		IPVersion:     versionOf(firstNonEmpty(ownString(own, CheckIPVersion), v.String("probe.dns.ip_version"))),
		SourceAddress: firstNonEmpty(ownString(own, CheckSourceAddress), v.String("probe.dns.source_address")),
	}
}

func defaultHTTPPort(scheme string) int {
	if scheme == "http" {
		return 80
	}
	return 443
}

// CheckLabel names a check for people: "Ping", "TCP 443", "HTTPS /health", "DNS A example.org". The label depends
// on the kind, the own settings and the address of the host only.
func CheckLabel(kind string, own map[string]any, address string) string {
	switch kind {
	case "icmp":
		return "Ping"
	case "tcp":
		return fmt.Sprintf("TCP %d", ownInt(own, CheckPort))
	case "http":
		scheme := firstNonEmpty(ownString(own, CheckScheme), "https")
		label := strings.ToUpper(scheme)
		if port := ownInt(own, CheckPort); port != 0 && port != defaultHTTPPort(scheme) {
			label += fmt.Sprintf(" :%d", port)
		}
		return label + " " + firstNonEmpty(ownString(own, CheckPath), "/")
	case "dns":
		return "DNS " + firstNonEmpty(ownString(own, CheckType), "A") + " " + firstNonEmpty(ownString(own, CheckName), address)
	case "imap", "jmap", "pop3", "smtp", "ftp":
		label := strings.ToUpper(kind)
		switch ownString(own, CheckDepth) {
		case DepthReady:
			return label + " ready"
		case DepthReject:
			return label + " wrong sign-in"
		}
		if user := ownString(own, CheckUsername); user != "" {
			label += " " + user
		}
		return label
	}
	return strings.ToUpper(kind)
}
