package config

import (
	"fmt"
	"strings"
)

// loginKind describes a check kind that signs in to a service, and the settings its checks start from.
type loginKind struct {
	kind  string // the kind of check, also the middle part of the keys probe.<kind>.*
	label string // the name for people, in the help texts
	port  int    // the port of the usual way in (see tls)
	tls   string // how the checks of this kind encrypt when nothing else is said
	ssh   bool   // an SSH based kind: encrypted by the protocol, no TLS mode and no certificate
	plain bool   // whether the kind may talk without encryption when it sends no secret
	help  string // what the protocol is, for the help texts of the TLS mode
	// modes are the TLS modes the protocol has; empty means implicit, starttls and none.
	modes    []string
	database bool   // the kind opens a database, which a check can name; such a kind also has outdated sign-in methods
	legacy   string // what the outdated sign-in methods of the kind are, for the help text
}

// tlsModes returns the TLS modes of the kind.
func (k loginKind) tlsModes() []string {
	if len(k.modes) > 0 {
		return k.modes
	}
	return []string{"implicit", "starttls", "none"}
}

// LoginKindLabel is the name of a sign-in kind for people: POP3, PostgreSQL, Redis.
func LoginKindLabel(kind string) string {
	for _, k := range loginKinds {
		if k.kind == kind {
			return k.label
		}
	}
	return strings.ToUpper(kind)
}

// kindTLSModes returns the TLS modes of a sign-in kind (SSH based kinds have none).
func kindTLSModes(kind string) []string {
	for _, k := range loginKinds {
		if k.kind == kind {
			return k.tlsModes()
		}
	}
	return nil
}

// loginKinds are the kinds that came after IMAP and JMAP. They share one way of working (see probe.MailLogin), so
// their settings are made from one description.
var loginKinds = []loginKind{
	{kind: "pop3", label: "POP3", port: 995, tls: "implicit", plain: true,
		help: "implicit starts TLS right away (port 995), starttls upgrades a plain connection with STLS (port 110)"},
	{kind: "smtp", label: "SMTP", port: 587, tls: "starttls", plain: true,
		help: "implicit starts TLS right away (port 465), starttls upgrades a plain connection with STARTTLS (ports 587 and 25)"},
	{kind: "ftp", label: "FTP", port: 21, tls: "starttls", plain: true,
		help: "implicit starts TLS right away (FTPS, port 990), starttls upgrades the connection with AUTH TLS (port 21)"},
	{kind: "ssh", label: "SSH", port: 22, ssh: true},
	{kind: "sftp", label: "SFTP", port: 22, ssh: true},
	{kind: "redis", label: "Redis", port: 6379, tls: "implicit", modes: []string{"implicit", "none"}, plain: true,
		help: "implicit starts TLS right away (the usual way for Redis, port 6379 or 6380); Redis has no STARTTLS"},
	{kind: "postgres", label: "PostgreSQL", port: 5432, tls: "starttls", modes: []string{"starttls", "none"}, plain: true, database: true,
		legacy: "the md5 password, which rests on MD5",
		help:   "starttls asks the server for TLS with the request of the protocol (the usual way, port 5432)"},
	{kind: "mysql", label: "MySQL", port: 3306, tls: "starttls", modes: []string{"starttls", "none"}, plain: true, database: true,
		legacy: "mysql_native_password, which rests on SHA-1 and is the default of MariaDB",
		help:   "starttls asks the server for TLS in the handshake (the usual way for MySQL and MariaDB, port 3306)"},
	{kind: "ldap", label: "LDAP", port: 389, tls: "starttls", plain: true,
		help: "implicit starts TLS right away (LDAPS, port 636), starttls upgrades the connection with StartTLS (port 389)"},
}

// loginSettings are the global settings of the kinds above and of the depths of all sign-in checks.
func loginSettings() []Setting {
	var out []Setting
	for _, k := range loginKinds {
		p := "probe." + k.kind + "."
		out = append(out,
			Setting{Key: p + "count", Default: "3", Kind: KindInt, Min: bound(1), Max: bound(10),
				Help: fmt.Sprintf("Number of sign-ins per round of a %s check. Every sign-in is a real login, so keep this low. A refused sign-in ends the round.", k.label)},
			Setting{Key: p + "interval_ms", Default: "1000", Kind: KindInt, Unit: "ms", Min: bound(10), Max: bound(60000),
				Help: fmt.Sprintf("Pause between two sign-ins of one round of a %s check in milliseconds.", k.label)},
			Setting{Key: p + "timeout_ms", Default: "10000", Kind: KindInt, Unit: "ms", Min: bound(100), Max: bound(60000),
				Help: fmt.Sprintf("How long one sign-in of a %s check may take in milliseconds, connection and TLS included, before it counts as lost.", k.label)},
			Setting{Key: p + "port", Default: fmt.Sprint(k.port), Kind: KindInt, Min: bound(1), Max: bound(65535),
				Help: fmt.Sprintf("The port a %s check connects to. Single checks can override this.", k.label)},
			Setting{Key: p + "ip_version", Default: "auto", Kind: KindString, Options: []string{"auto", "4", "6"},
				Help: fmt.Sprintf("Which IP version %s checks use. auto takes the first address the name resolves to. Single checks can override this.", k.label)},
			Setting{Key: p + "source_address", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleIPAddress,
				Help: fmt.Sprintf("IP address of this machine that %s checks leave from. Empty lets the system choose. Single checks can override this.", k.label)},
			Setting{Key: p + "lookup", Default: "include", Kind: KindString, Options: []string{"include", "exclude"},
				Help: fmt.Sprintf("Whether the time of the name lookup counts in the time of %s checks. include counts it. exclude leaves it out, so that a slow name server does not move the graph; the breakdown of the time still shows it. Single checks can override this.", k.label)},
		)
		if k.ssh {
			out = append(out, Setting{Key: p + "auth", Default: "password", Kind: KindString, Options: []string{"password", "keyboard", "both"},
				Help: fmt.Sprintf("How %s checks prove who they are. password offers the password method. keyboard offers keyboard-interactive, which some servers use instead. both offers both, and a server that refuses the credentials then counts two failed logins. Single checks can override this.", k.label)})
			continue
		}
		out = append(out,
			Setting{Key: p + "tls", Default: k.tls, Kind: KindString, Options: k.tlsModes(),
				Help: fmt.Sprintf("How %s checks encrypt: %s. none talks without encryption and is only allowed for checks that send no password (the depth ready, or wrong credentials of an unknown user). Single checks can override this.", k.label, k.help)},
			Setting{Key: p + "verify_certificate", Default: "on", Kind: KindString, Options: []string{"on", "off"},
				Help: fmt.Sprintf("Checks the certificate of the %s server. An invalid certificate counts as a lost sign-in with the reason, and the password is not sent. Single checks can override this.", k.label)},
		)
		if k.database {
			out = append(out,
				Setting{Key: p + "database", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleDatabaseName,
					Help: fmt.Sprintf("The database a %s check opens when the sign-in works. Empty takes the user name for PostgreSQL and opens none for MySQL. Single checks can override this.", k.label)},
				Setting{Key: p + "legacy_login", Default: "off", Kind: KindString, Options: []string{"on", "off"},
					Help: fmt.Sprintf("Whether %s checks may use the outdated sign-in method: %s. off refuses it before any password is sent, and the note of the check says how to move the user to the modern method. Turn it on for a server that cannot do better. Single checks can override this.", k.label, k.legacy)})
		}
	}
	out = append(out, moreSettings()...)
	out = append(out,
		Setting{Key: "probe.smtp.ehlo_name", Default: "smokeping-ng.invalid", Kind: KindString, rule: ruleHostName,
			Help: "The name an SMTP check gives the server in its greeting (EHLO). Some servers refuse a greeting without a name that looks like a host name."},
		Setting{Key: "probe.login.reject_with", Default: "unknown_user", Kind: KindString, Options: []string{"unknown_user", "wrong_password"},
			Help: "How a check of the depth reject chooses its wrong credentials. unknown_user signs in as a user that does not exist, so that no real account can be locked. wrong_password signs in as the user of the check with a wrong password, which counts as a failed login for that user: a server may lock the account after a few. Single checks can override this."},
		Setting{Key: "probe.login.invalid_username", Default: "smokeping-ng-probe", Kind: KindString, rule: ruleUserName,
			Help: "The user name a check of the depth reject signs in as when it uses an unknown user. Choose a name that does not exist at the server. Single checks can override this."},
		Setting{Key: "probe.login.reject_count", Default: "1", Kind: KindInt, Min: bound(1), Max: bound(5),
			Help: "Number of wrong sign-ins per round of a check of the depth reject. Every one is a failed login in the log of the server and may count towards a block of this machine, so keep this at 1."},
		Setting{Key: "probe.login.reject_min_interval_seconds", Default: "300", Kind: KindInt, Unit: "s", Min: bound(0), Max: bound(86400),
			Help: "The shortest time between two rounds of a check of the depth reject, and so the shortest step such a check accepts. A server or a tool such as fail2ban may block an address that fails to sign in too often. 0 sets no limit."},
	)
	return out
}

func ruleHostName(value string) *ruleError {
	if len(value) <= maxHostLength && hostNamePattern.MatchString(value) {
		return nil
	}
	return &ruleError{fmt.Sprintf("%q is not a valid host name.", value), "Use letters, digits, hyphens and dots, for example smokeping-ng.example.org."}
}

func ruleDatabaseName(value string) *ruleError {
	if value == "" || (len(value) <= maxDatabaseLength && strings.IndexFunc(value, func(r rune) bool { return r < ' ' || r == 0x7f }) < 0) {
		return nil
	}
	return &ruleError{"The database name must be one line of text.", fmt.Sprintf("Enter a name without control characters, at most %d characters.", maxDatabaseLength)}
}

func ruleUserName(value string) *ruleError {
	if value != "" && len(value) <= maxUserLength && strings.IndexFunc(value, func(r rune) bool { return r < ' ' || r == 0x7f }) < 0 {
		return nil
	}
	return &ruleError{"The user name must be one line of text.", fmt.Sprintf("Enter a name without control characters, at most %d characters.", maxUserLength)}
}

// moreSettings are the global settings of the TLS and the socket checks.
func moreSettings() []Setting {
	var out []Setting
	for _, k := range []struct{ kind, label, noun, count, interval, timeout string }{
		{"tls", "TLS", "handshakes", "3", "500", "5000"},
		{"socket", "socket", "exchanges", "3", "500", "3000"},
		{"ntp", "NTP", "requests", "3", "1000", "3000"},
	} {
		p := "probe." + k.kind + "."
		out = append(out,
			Setting{Key: p + "count", Default: k.count, Kind: KindInt, Min: bound(1), Max: bound(20),
				Help: fmt.Sprintf("Number of %s per round of a %s check. Each one that succeeds gives one value in the graph.", k.noun, k.label)},
			Setting{Key: p + "interval_ms", Default: k.interval, Kind: KindInt, Unit: "ms", Min: bound(10), Max: bound(60000),
				Help: fmt.Sprintf("Pause between two %s of one round of a %s check in milliseconds.", k.noun, k.label)},
			Setting{Key: p + "timeout_ms", Default: k.timeout, Kind: KindInt, Unit: "ms", Min: bound(100), Max: bound(60000),
				Help: fmt.Sprintf("How long one of the %s of a %s check may take in milliseconds before it counts as lost.", k.noun, k.label)},
			Setting{Key: p + "ip_version", Default: "auto", Kind: KindString, Options: []string{"auto", "4", "6"},
				Help: fmt.Sprintf("Which IP version %s checks use. auto takes the first address the name resolves to. Single checks can override this.", k.label)},
			Setting{Key: p + "source_address", Default: "", Kind: KindString, AllowEmpty: true, rule: ruleIPAddress,
				Help: fmt.Sprintf("IP address of this machine that %s checks leave from. Empty lets the system choose. Single checks can override this.", k.label)},
			Setting{Key: p + "lookup", Default: "include", Kind: KindString, Options: []string{"include", "exclude"},
				Help: fmt.Sprintf("Whether the time of the name lookup counts in the time of %s checks. include counts it. exclude leaves it out, so that a slow name server does not move the graph; the breakdown of the time still shows it. Single checks can override this.", k.label)},
		)
	}
	return append(out,
		Setting{Key: "probe.tls.port", Default: "443", Kind: KindInt, Min: bound(1), Max: bound(65535),
			Help: "The port a TLS check connects to. Single checks can override this."},
		Setting{Key: "probe.tls.min_version", Default: "1.2", Kind: KindString, Options: []string{"1.0", "1.1", "1.2", "1.3"},
			Help: "The oldest TLS version a TLS check accepts. A server that speaks only an older version counts as lost with the reason. Single checks can override this."},
		Setting{Key: "probe.tls.verify_certificate", Default: "on", Kind: KindString, Options: []string{"on", "off"},
			Help: "Checks the certificate of the server. An invalid certificate counts as a lost handshake with the reason. Single checks can override this."},
		Setting{Key: "probe.ntp.port", Default: "123", Kind: KindInt, Min: bound(1), Max: bound(65535),
			Help: "The UDP port an NTP check asks. Single checks can override this."},
		Setting{Key: "probe.ntp.max_stratum", Default: "15", Kind: KindInt, Min: bound(1), Max: bound(15),
			Help: "The highest stratum of a server that an NTP check accepts. Stratum 1 is a server with its own clock, every hop to a time source adds one. A server above the limit counts as lost with the reason; a server at stratum 16 has no time source and always does. Single checks can override this."},
		Setting{Key: "probe.socket.max_read_kb", Default: "64", Kind: KindInt, Unit: "KiB", Min: bound(1), Max: bound(4096),
			Help: "How many kilobytes of an answer a socket check reads while it looks for the expected text."},
	)
}
