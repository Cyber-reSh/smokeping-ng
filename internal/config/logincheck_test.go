package config

import (
	"strings"
	"testing"
)

func TestSignInKindsStartFromTheirUsualWayIn(t *testing.T) {
	v, err := Load("", noEnv, nil)
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]struct {
		port int
		tls  string
	}{"pop3": {995, "implicit"}, "smtp": {587, "starttls"}, "ftp": {21, "starttls"}} {
		m := ResolveMail(kind, nil, v)
		if m.Port != want.port || m.TLS != want.tls || m.Count != 3 || !m.VerifyCertificate || m.Depth != DepthLogin {
			t.Errorf("%s defaults = %+v, want port %d and %s", kind, m, want.port, want.tls)
		}
	}
	if m := ResolveMail("smtp", nil, v); m.HelloName != "smokeping-ng.invalid" {
		t.Errorf("EHLO name = %q", m.HelloName)
	}
}

func TestSignInKindsFollowChangedSettings(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{
		"probe.pop3.port": "110", "probe.pop3.tls": "none", "probe.smtp.ehlo_name": "probe.example.org",
		"probe.login.reject_with": "wrong_password", "probe.login.invalid_username": "nobody", "probe.login.reject_count": "2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if m := ResolveMail("pop3", nil, v); m.Port != 110 || m.TLS != "none" {
		t.Errorf("pop3 = %+v, want the changed port and TLS mode", m)
	}
	if m := ResolveMail("smtp", nil, v); m.HelloName != "probe.example.org" {
		t.Errorf("EHLO name = %q", m.HelloName)
	}
	m := ResolveMail("ftp", map[string]any{"depth": "reject"}, v)
	if m.Depth != DepthReject || m.RejectWith != "wrong_password" || m.InvalidUsername != "nobody" || m.Count != 2 {
		t.Errorf("reject = %+v, want the global way of choosing wrong credentials and its count", m)
	}
	own := map[string]any{"depth": "reject", "rejectWith": "unknown_user", "invalidUsername": "someone-else", "count": 1.0}
	if m := ResolveMail("ftp", own, v); m.RejectWith != "unknown_user" || m.InvalidUsername != "someone-else" || m.Count != 1 {
		t.Errorf("own reject = %+v, want the own settings to win", m)
	}
	if m := ResolveMail("imap", map[string]any{"depth": "ready"}, v); m.Depth != DepthReady || m.Count != 3 {
		t.Errorf("ready = %+v, want the usual count", m)
	}
}

func TestNormalizeSignInSettings(t *testing.T) {
	out, err := NormalizeCheckSettings("smtp", map[string]any{"tls": "NONE", "depth": "READY", "port": 25})
	if err != nil || out["tls"] != "none" || out["depth"] != "ready" {
		t.Fatalf("normalized = %v, err = %v", out, err)
	}
	for _, c := range []struct {
		kind string
		in   map[string]any
		want string
	}{
		{"pop3", map[string]any{"depth": "deep"}, "ready, login, reject"},
		{"ftp", map[string]any{"rejectWith": "guess"}, "unknown_user, wrong_password"},
		{"imap", map[string]any{"tls": "none"}, "implicit, starttls"},
		{"smtp", map[string]any{"openMailbox": true}, "no setting named"},
		{"jmap", map[string]any{"depth": "reject", "invalidUsername": "a\nb"}, "one line"},
	} {
		_, err := NormalizeCheckSettings(c.kind, c.in)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %v: err = %v, want it to name %q", c.kind, c.in, err, c.want)
		}
	}
}

func TestLabelsShowTheDepth(t *testing.T) {
	for _, c := range []struct {
		kind string
		own  map[string]any
		want string
	}{
		{"pop3", nil, "POP3"},
		{"pop3", map[string]any{"username": "u"}, "POP3 u"},
		{"smtp", map[string]any{"depth": "ready"}, "SMTP ready"},
		{"ftp", map[string]any{"depth": "reject", "username": "u"}, "FTP wrong sign-in"},
		{"imap", map[string]any{"depth": "login", "username": "u"}, "IMAP u"},
	} {
		if got := CheckLabel(c.kind, c.own, "h"); got != c.want {
			t.Errorf("label of %s %v = %q, want %q", c.kind, c.own, got, c.want)
		}
	}
}

func TestTheLoginSettingsHaveLimits(t *testing.T) {
	for key, bad := range map[string][]string{
		"probe.login.reject_count":                {"0", "6"},
		"probe.login.reject_with":                 {"both"},
		"probe.login.reject_min_interval_seconds": {"-1", "86401"},
		"probe.pop3.tls":                          {"ssl"},
		"probe.smtp.ehlo_name":                    {"not a name", ""},
		"probe.login.invalid_username":            {"a\nb", ""},
	} {
		for _, v := range bad {
			if err := Validate(key, v); err == nil {
				t.Errorf("%s = %q must be refused", key, v)
			}
		}
	}
	for key, good := range map[string][]string{
		"probe.login.reject_count":                {"1", "5"},
		"probe.login.reject_min_interval_seconds": {"0", "60", "86400"},
		"probe.ftp.tls":                           {"implicit", "starttls", "none"},
		"probe.smtp.ehlo_name":                    {"probe.example.org"},
	} {
		for _, v := range good {
			if err := Validate(key, v); err != nil {
				t.Errorf("%s = %q is fine: %v", key, v, err)
			}
		}
	}
}

func TestLookupFollowsTheSettingOfEverySignInKind(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{"probe.pop3.lookup": "exclude"})
	if err != nil {
		t.Fatal(err)
	}
	if !ExcludesLookup("pop3", nil, v) || ExcludesLookup("smtp", nil, v) || !ExcludesLookup("smtp", map[string]any{"lookup": "exclude"}, v) {
		t.Error("the lookup must follow the setting of its kind and the own setting of the check")
	}
}

func TestSSHAndSFTPHaveNoTLSSettings(t *testing.T) {
	v, err := Load("", noEnv, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"ssh", "sftp"} {
		m := ResolveMail(kind, nil, v)
		if m.Port != 22 || m.SSHAuth != "password" || m.Count != 3 || m.TLS != "" || m.Depth != DepthLogin {
			t.Errorf("%s defaults = %+v", kind, m)
		}
		for _, key := range []string{"tls", "verify_certificate"} {
			if _, ok := Lookup("probe." + kind + "." + key); ok {
				t.Errorf("probe.%s.%s must not exist: the protocol encrypts by itself", kind, key)
			}
		}
		if _, err := NormalizeCheckSettings(kind, map[string]any{"tls": "implicit"}); err == nil {
			t.Errorf("%s: a TLS mode must be refused", kind)
		}
	}
	if _, err := NormalizeCheckSettings("ssh", map[string]any{"openMailbox": "on"}); err == nil {
		t.Error("an SSH check has no step after the sign-in")
	}
	if out, err := NormalizeCheckSettings("sftp", map[string]any{"openMailbox": "on", "auth": "BOTH"}); err != nil || out["auth"] != "both" {
		t.Errorf("sftp = %v, %v", out, err)
	}
}

func TestHostKeyMustBeAFingerprint(t *testing.T) {
	good := "SHA256:" + strings.Repeat("Ab+/", 10) + "Ab+"
	if out, err := NormalizeCheckSettings("ssh", map[string]any{"hostKey": " " + good + " "}); err != nil || out["hostKey"] != good {
		t.Fatalf("a fingerprint must pass: %v, %v", out, err)
	}
	for _, bad := range []string{"SHA256:short", "MD5:aa:bb", "ssh-ed25519 AAAA", good + "x"} {
		_, err := NormalizeCheckSettings("ssh", map[string]any{"hostKey": bad})
		if err == nil || !strings.Contains(err.Error(), "fingerprint") {
			t.Errorf("%q: want an error that says what a fingerprint looks like, got %v", bad, err)
		}
	}
}

func TestTLSCheckSettings(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{"probe.tls.port": "8443", "probe.tls.min_version": "1.3", "probe.tls.count": "2"})
	if err != nil {
		t.Fatal(err)
	}
	c := ResolveTLS(nil, v)
	if c.Port != 8443 || c.MinVersion != "1.3" || c.Count != 2 || !c.VerifyCertificate || c.StartTLS != "" || len(c.ALPN) != 0 {
		t.Errorf("global = %+v", c)
	}
	c = ResolveTLS(map[string]any{"port": 465, "starttls": "none", "minVersion": "1.2", "alpn": "h2,http/1.1", "verifyCertificate": "off", "count": 5.0}, v)
	if c.Port != 465 || c.StartTLS != "" || c.MinVersion != "1.2" || c.VerifyCertificate || c.Count != 5 || len(c.ALPN) != 2 {
		t.Errorf("own = %+v", c)
	}
	out, err := NormalizeCheckSettings("tls", map[string]any{"alpn": " h2 , ,http/1.1 ", "starttls": "SMTP", "minVersion": "1.3"})
	if err != nil || out["alpn"] != "h2,http/1.1" || out["starttls"] != "smtp" {
		t.Errorf("normalized = %v, %v", out, err)
	}
	for name, in := range map[string]map[string]any{
		"alpn name":   {"alpn": "h2,bad name"},
		"many alpn":   {"alpn": "a,b,c,d,e,f,g,h,i"},
		"version":     {"minVersion": "2.0"},
		"starttls":    {"starttls": "gopher"},
		"unknown key": {"send": "x"},
	} {
		if _, err := NormalizeCheckSettings("tls", in); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}

func TestSocketCheckSettings(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{"probe.socket.max_read_kb": "16"})
	if err != nil {
		t.Fatal(err)
	}
	c := ResolveSocket(map[string]any{"port": 6379, "send": `PING\r\n`, "expect": "+PONG"}, v)
	if c.Protocol != "tcp" || c.Port != 6379 || c.MaxReadBytes != 16*1024 || c.Count != 3 {
		t.Errorf("socket = %+v", c)
	}
	if _, err := NormalizeCheckSettings("socket", map[string]any{"send": "x"}); err == nil || !strings.Contains(err.Error(), "port") {
		t.Errorf("a socket check needs a port, got %v", err)
	}
	if _, err := NormalizeCheckSettings("socket", map[string]any{"port": 161, "protocol": "udp"}); err == nil || !strings.Contains(err.Error(), "UDP") {
		t.Errorf("a UDP check needs a text, got %v", err)
	}
	if _, err := NormalizeCheckSettings("socket", map[string]any{"port": 161, "protocol": "udp", "send": `\x01\x02`}); err != nil {
		t.Errorf("a UDP check with a text must pass: %v", err)
	}
	for _, bad := range []string{`abc\`, `\q`, `\xZZ`} {
		if _, err := NormalizeCheckSettings("socket", map[string]any{"port": 1, "send": bad}); err == nil || !strings.Contains(err.Error(), "cannot be read") {
			t.Errorf("%q: want an error that explains the notation, got %v", bad, err)
		}
	}
}

func TestLabelsOfTheNewKinds(t *testing.T) {
	for _, c := range []struct {
		kind string
		own  map[string]any
		want string
	}{
		{"ssh", map[string]any{"username": "root"}, "SSH root"},
		{"sftp", map[string]any{"depth": "reject"}, "SFTP wrong sign-in"},
		{"ssh", map[string]any{"depth": "ready"}, "SSH ready"},
		{"tls", nil, "TLS 443"},
		{"tls", map[string]any{"port": 587, "starttls": "smtp"}, "TLS 587 SMTP"},
		{"socket", map[string]any{"port": 6379}, "Socket TCP 6379"},
		{"socket", map[string]any{"port": 161, "protocol": "udp"}, "Socket UDP 161"},
	} {
		if got := CheckLabel(c.kind, c.own, "192.0.2.1"); got != c.want {
			t.Errorf("%s %v: label = %q, want %q", c.kind, c.own, got, c.want)
		}
	}
	v, _ := Load("", noEnv, map[string]string{"probe.socket.lookup": "exclude"})
	if !ExcludesLookup("socket", nil, v) || ExcludesLookup("tls", nil, v) {
		t.Error("the lookup setting of each kind must apply to that kind only")
	}
}

func TestDatabaseAndDirectoryKindsStartFromTheirUsualWayIn(t *testing.T) {
	v, err := Load("", noEnv, nil)
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]struct {
		port  int
		tls   string
		modes []string
	}{
		"redis":    {6379, "implicit", []string{"implicit", "none"}},
		"postgres": {5432, "starttls", []string{"starttls", "none"}},
		"mysql":    {3306, "starttls", []string{"starttls", "none"}},
		"ldap":     {389, "starttls", []string{"implicit", "starttls", "none"}},
	} {
		m := ResolveMail(kind, nil, v)
		if m.Port != want.port || m.TLS != want.tls || m.Count != 3 || !m.VerifyCertificate || m.Depth != DepthLogin {
			t.Errorf("%s defaults = %+v, want port %d and %s", kind, m, want.port, want.tls)
		}
		for _, mode := range []string{"implicit", "starttls", "none"} {
			_, err := NormalizeCheckSettings(kind, map[string]any{"tls": mode})
			has := false
			for _, w := range want.modes {
				has = has || w == mode
			}
			if has != (err == nil) {
				t.Errorf("%s with the TLS mode %s: err = %v, want it accepted only for %v", kind, mode, err, want.modes)
			}
		}
		if _, ok := Lookup("probe." + kind + ".tls"); !ok {
			t.Errorf("probe.%s.tls is missing", kind)
		}
		if _, err := NormalizeCheckSettings(kind, map[string]any{"openMailbox": "on", "depth": "login"}); err != nil {
			t.Errorf("%s: the step after the sign-in must be accepted: %v", kind, err)
		}
	}
	// A global TLS mode the protocol does not have is refused.
	if _, err := Load("", noEnv, map[string]string{"probe.redis.tls": "starttls"}); err == nil {
		t.Error("probe.redis.tls=starttls must be refused: Redis has no STARTTLS")
	}
	if _, err := Load("", noEnv, map[string]string{"probe.postgres.tls": "implicit"}); err == nil {
		t.Error("probe.postgres.tls=implicit must be refused")
	}
}

func TestDatabaseKinds(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{"probe.postgres.database": "monitoring"})
	if err != nil {
		t.Fatal(err)
	}
	if m := ResolveMail("postgres", nil, v); m.Database != "monitoring" {
		t.Errorf("database = %q, want the global one", m.Database)
	}
	if m := ResolveMail("postgres", map[string]any{"database": "app"}, v); m.Database != "app" {
		t.Errorf("database = %q, want the own one to win", m.Database)
	}
	if m := ResolveMail("mysql", nil, v); m.Database != "" {
		t.Errorf("database = %q, MySQL opens none by default", m.Database)
	}
	if m := ResolveMail("ldap", map[string]any{"database": "x"}, v); m.Database != "" {
		t.Errorf("database = %q, an LDAP check has no database", m.Database)
	}
	if _, err := NormalizeCheckSettings("ldap", map[string]any{"database": "x"}); err == nil {
		t.Error("an LDAP check must refuse the setting database")
	}
	for _, bad := range []string{"line\nbreak", strings.Repeat("d", 200)} {
		if _, err := NormalizeCheckSettings("postgres", map[string]any{"database": bad}); err == nil {
			t.Errorf("database %q must be refused", bad)
		}
	}
	if _, err := Load("", noEnv, map[string]string{"probe.mysql.database": strings.Repeat("d", 200)}); err == nil {
		t.Error("a global database name longer than the limit must be refused")
	}
}

func TestMySQLRefusesTheDepthReadyWithTheReason(t *testing.T) {
	_, err := NormalizeCheckSettings("mysql", map[string]any{"depth": "ready"})
	if err == nil || !strings.Contains(err.Error(), "max_connect_errors") {
		t.Fatalf("err = %v, want the reason why MySQL has no depth ready", err)
	}
	for _, kind := range []string{"postgres", "redis", "ldap"} {
		if _, err := NormalizeCheckSettings(kind, map[string]any{"depth": "ready"}); err != nil {
			t.Errorf("%s must offer the depth ready: %v", kind, err)
		}
	}
	for _, depth := range []string{"login", "reject"} {
		if _, err := NormalizeCheckSettings("mysql", map[string]any{"depth": depth}); err != nil {
			t.Errorf("mysql with the depth %s: %v", depth, err)
		}
	}
}

func TestNTPCheckSettings(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{"probe.ntp.max_stratum": "4", "probe.ntp.port": "1123"})
	if err != nil {
		t.Fatal(err)
	}
	c := ResolveNTP(nil, v)
	if c.Port != 1123 || c.MaxStratum != 4 || c.Count != 3 {
		t.Errorf("ntp = %+v, want the global values", c)
	}
	c = ResolveNTP(map[string]any{"port": 124.0, "maxStratum": 2.0, "count": 1.0}, v)
	if c.Port != 124 || c.MaxStratum != 2 || c.Count != 1 {
		t.Errorf("ntp = %+v, want the own values to win", c)
	}
	if d, _ := Load("", noEnv, nil); ResolveNTP(nil, d).Port != 123 || ResolveNTP(nil, d).MaxStratum != 15 {
		t.Error("the defaults of an NTP check are port 123 and stratum 15")
	}
	for _, bad := range []map[string]any{{"maxStratum": 0}, {"maxStratum": 16}, {"port": 0}, {"port": 70000}, {"count": 0}, {"depth": "ready"}} {
		if _, err := NormalizeCheckSettings("ntp", bad); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
	for _, bad := range []string{"0", "16", "x"} {
		if _, err := Load("", noEnv, map[string]string{"probe.ntp.max_stratum": bad}); err == nil {
			t.Errorf("probe.ntp.max_stratum=%s must be refused", bad)
		}
	}
	v2, _ := Load("", noEnv, map[string]string{"probe.ntp.lookup": "exclude"})
	if !ExcludesLookup("ntp", nil, v2) || ExcludesLookup("socket", nil, v2) {
		t.Error("the lookup setting of NTP must apply to NTP checks only")
	}
}

func TestLabelsOfTheDatabaseAndDirectoryKinds(t *testing.T) {
	for _, c := range []struct {
		kind string
		own  map[string]any
		want string
	}{
		{"redis", nil, "Redis"},
		{"redis", map[string]any{"depth": "ready"}, "Redis ready"},
		{"postgres", map[string]any{"username": "probe"}, "PostgreSQL probe"},
		{"postgres", map[string]any{"depth": "reject"}, "PostgreSQL wrong sign-in"},
		{"mysql", map[string]any{"username": "root"}, "MySQL root"},
		{"ldap", map[string]any{"depth": "ready"}, "LDAP ready"},
		{"ntp", nil, "NTP"},
		{"imap", map[string]any{"depth": "ready"}, "IMAP ready"},
	} {
		if got := CheckLabel(c.kind, c.own, "192.0.2.1"); got != c.want {
			t.Errorf("%s %v: label = %q, want %q", c.kind, c.own, got, c.want)
		}
	}
	for _, kind := range []string{"redis", "postgres", "mysql", "ldap"} {
		if !IsLoginKind(kind) || !ValidCheckKind(kind) {
			t.Errorf("%s must be a kind that signs in", kind)
		}
	}
	if IsLoginKind("ntp") || !ValidCheckKind("ntp") {
		t.Error("ntp is a check kind that does not sign in")
	}
}

func TestTheOldLoginMethodsAreOffUnlessSettingOrCheckAllowThem(t *testing.T) {
	v, err := Load("", noEnv, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"postgres", "mysql"} {
		if m := ResolveMail(kind, nil, v); m.LegacyLogin {
			t.Errorf("%s: the old methods must be off by default", kind)
		}
		if m := ResolveMail(kind, map[string]any{"legacyLogin": "on"}, v); !m.LegacyLogin {
			t.Errorf("%s: the check must be able to allow the old methods", kind)
		}
	}
	on, err := Load("", noEnv, map[string]string{"probe.mysql.legacy_login": "on"})
	if err != nil {
		t.Fatal(err)
	}
	if m := ResolveMail("mysql", nil, on); !m.LegacyLogin {
		t.Error("mysql: the global setting must allow the old methods")
	}
	if m := ResolveMail("mysql", map[string]any{"legacyLogin": "off"}, on); m.LegacyLogin {
		t.Error("mysql: a check must be able to turn the old methods off again")
	}
	if m := ResolveMail("postgres", nil, on); m.LegacyLogin {
		t.Error("postgres: the setting of MySQL must not reach PostgreSQL")
	}
	for _, kind := range []string{"redis", "ldap", "imap"} {
		if _, err := NormalizeCheckSettings(kind, map[string]any{"legacyLogin": "on"}); err == nil {
			t.Errorf("%s has no old sign-in methods and must refuse the setting", kind)
		}
	}
	if _, err := NormalizeCheckSettings("postgres", map[string]any{"legacyLogin": "maybe"}); err == nil {
		t.Error("a value other than on and off must be refused")
	}
	if _, err := Load("", noEnv, map[string]string{"probe.postgres.legacy_login": "sometimes"}); err == nil {
		t.Error("a global value other than on and off must be refused")
	}
}
