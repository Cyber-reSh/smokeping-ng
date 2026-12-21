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
