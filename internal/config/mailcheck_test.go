package config

import (
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

func TestResolveMailUsesOwnThenGlobalValues(t *testing.T) {
	v, err := Load("", noEnv, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := ResolveMail("imap", nil, v)
	if m.Port != 993 || m.TLS != "implicit" || m.Count != 3 || !m.VerifyCertificate || m.OpenMailbox {
		t.Errorf("imap defaults = %+v", m)
	}
	j := ResolveMail("jmap", nil, v)
	if j.Port != 443 || j.Path != "/.well-known/jmap" || j.Auth != "basic" || j.Count != 3 || j.FollowRedirects != 3 {
		t.Errorf("jmap defaults = %+v", j)
	}

	v, err = Load("", noEnv, map[string]string{
		"probe.imap.port": "1993", "probe.imap.count": "2", "probe.imap.tls": "starttls", "probe.imap.verify_certificate": "off",
		"probe.jmap.port": "8443", "probe.jmap.path": "/jmap/session", "probe.http.follow_redirects": "1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if m := ResolveMail("imap", nil, v); m.Port != 1993 || m.Count != 2 || m.TLS != "starttls" || m.VerifyCertificate {
		t.Errorf("imap from settings = %+v", m)
	}
	own := map[string]any{"port": 143.0, "tls": "implicit", "username": "probe@example.org", "passwordSealed": "s", "openMailbox": "on", "verifyCertificate": "on", "count": 1.0}
	if m := ResolveMail("imap", own, v); m.Port != 143 || m.TLS != "implicit" || m.Username != "probe@example.org" || m.PasswordSealed != "s" || !m.OpenMailbox || !m.VerifyCertificate || m.Count != 1 {
		t.Errorf("imap own = %+v", m)
	}
	if j := ResolveMail("jmap", map[string]any{"auth": "bearer", "followRedirects": 0.0}, v); j.Port != 8443 || j.Path != "/jmap/session" || j.Auth != "bearer" || j.FollowRedirects != 0 {
		t.Errorf("jmap own = %+v", j)
	}
}

func TestNormalizeMailSettingsRefusesBadValues(t *testing.T) {
	cases := []struct {
		kind string
		in   map[string]any
		want string
	}{
		{"imap", map[string]any{"tls": "none"}, "TLS"},
		{"jmap", map[string]any{"auth": "digest"}, "sign-in method"},
		{"imap", map[string]any{"username": "a\r\nb"}, "user name"},
		{"imap", map[string]any{"password": strings.Repeat("x", 1025)}, "password"},
		{"jmap", map[string]any{"password": "a\nb"}, "password"},
		{"imap", map[string]any{"passwordSealed": "x"}, "passwordSealed"},
		{"imap", map[string]any{"path": "/"}, "path"},
		{"imap", map[string]any{"count": 11}, "sign-ins"},
	}
	for _, c := range cases {
		_, err := NormalizeCheckSettings(c.kind, c.in)
		var ae *apperr.Error
		if err == nil || !asAppErr(err, &ae) || !strings.Contains(ae.Message, c.want) {
			t.Errorf("%s %v: err = %v, want a message naming %q", c.kind, c.in, err, c.want)
		}
	}
	out, err := NormalizeCheckSettings("imap", map[string]any{"tls": "STARTTLS", "port": 143, "username": "u", "password": "p\"w", "openMailbox": true})
	if err != nil {
		t.Fatal(err)
	}
	if out["tls"] != "starttls" || out["port"] != 143 || out["password"] != "p\"w" || out["openMailbox"] != "on" {
		t.Errorf("normalized = %v", out)
	}
}

func TestCheckLabelOfMailKinds(t *testing.T) {
	if got := CheckLabel("imap", map[string]any{"username": "probe@example.org"}, "h"); got != "IMAP probe@example.org" {
		t.Errorf("imap label = %q", got)
	}
	if got := CheckLabel("jmap", nil, "h"); got != "JMAP" {
		t.Errorf("jmap label = %q", got)
	}
	if !ValidCheckKind("imap") || !ValidCheckKind("jmap") {
		t.Error("imap and jmap must be check kinds")
	}
}

func asAppErr(err error, target **apperr.Error) bool {
	e, ok := err.(*apperr.Error)
	if ok {
		*target = e
	}
	return ok
}

func TestThePauseAfterARefusalCannotBeSwitchedOff(t *testing.T) {
	for _, v := range []string{"0", "4"} {
		if err := Validate("probe.mail.pause_after_refusal_minutes", v); err == nil {
			t.Errorf("a pause of %s minutes must be refused: a check without a pause could try passwords", v)
		}
	}
	for _, v := range []string{"5", "30", "1440"} {
		if err := Validate("probe.mail.pause_after_refusal_minutes", v); err != nil {
			t.Errorf("a pause of %s minutes is fine: %v", v, err)
		}
	}
}

func TestDeniedNetworksAreCIDRs(t *testing.T) {
	if err := Validate("target.denied_networks", "127.0.0.1"); err == nil {
		t.Error("an address without prefix length must be refused")
	}
	def, _ := Lookup("target.denied_networks")
	for _, v := range []string{"", "10.0.0.0/8, fd00::/8", def.Default} {
		if err := Validate("target.denied_networks", v); err != nil {
			t.Errorf("%q must be accepted: %v", v, err)
		}
	}
}
