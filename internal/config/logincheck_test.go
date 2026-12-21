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
