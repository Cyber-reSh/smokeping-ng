package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/brightcolor/spng/internal/apperr"
)

func TestNormalizeKeepsPingBehaviour(t *testing.T) {
	got, err := NormalizeCheckSettings("icmp", map[string]any{"count": 5.0, "packetSize": 100.0})
	if err != nil || got["count"] != 5 || got["packetSize"] != 100 || len(got) != 2 {
		t.Errorf("got %#v, %v", got, err)
	}
	if _, err := NormalizeCheckSettings("icmp", map[string]any{"port": 80.0}); err == nil || !strings.Contains(err.Error(), `no setting named "port"`) {
		t.Errorf("err = %v, want unknown setting", err)
	}
}

func TestTCPRequiresAPortInRange(t *testing.T) {
	for _, in := range []map[string]any{{}, {"port": 0.0}, {"port": 65536.0}, {"port": "x"}} {
		_, err := NormalizeCheckSettings("tcp", in)
		if err == nil || !strings.Contains(err.Error(), "port") {
			t.Errorf("%v: err = %v, want a port error", in, err)
		}
	}
	_, err := NormalizeCheckSettings("tcp", map[string]any{"port": 0.0})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "invalid_port" || ae.Hint != "Use a port from 1 to 65535." {
		t.Errorf("err = %v, want invalid_port with its hint", err)
	}
	got, err := NormalizeCheckSettings("tcp", map[string]any{"port": 443.0, "count": 3.0})
	if err != nil || got["port"] != 443 || got["count"] != 3 {
		t.Errorf("got %#v, %v", got, err)
	}
	if _, err := NormalizeCheckSettings("tcp", map[string]any{"port": 22.0, "count": 0.0}); err == nil || !strings.Contains(err.Error(), "between 1 and 100") {
		t.Errorf("count 0 must be refused with the bounds, got %v", err)
	}
}

func TestHTTPSettingsAreChecked(t *testing.T) {
	bad := []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"method": "TRACE"}, "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS"},
		{map[string]any{"path": "health"}, "must start with /"},
		{map[string]any{"headers": []any{"Authorization Bearer SECRET123"}}, "Header 1"},
		{map[string]any{"headers": []any{"X-A: b\r\nX-C: d"}}, "Header 1"},
		{map[string]any{"headers": []any{"X-A:"}}, "Header 1"},
		{map[string]any{"body": "x"}, "POST"},
		{map[string]any{"scheme": "ftp"}, "http, https"},
		{map[string]any{"port": 70000.0}, "1 to 65535"},
		{map[string]any{"followRedirects": 21.0}, "between 0 and 20"},
		{map[string]any{"serverName": "bad name!"}, "server name"},
		{map[string]any{"headers": "X-A: b"}, "list"},
	}
	for _, c := range bad {
		_, err := NormalizeCheckSettings("http", c.in)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want %q", c.in, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "SECRET123") {
			t.Errorf("the message repeats a header value: %v", err)
		}
	}
	got, err := NormalizeCheckSettings("http", map[string]any{
		"scheme": "HTTPS", "path": "/health", "method": "post", "body": "{}", "okStatus": "200-399, 401",
		"headers": []any{"Authorization: Bearer x", "  ", "Accept: application/json"}, "expectText": "ok",
		"verifyCertificate": false, "followRedirects": 0.0, "serverName": "api.example.org",
	})
	if err != nil {
		t.Fatal(err)
	}
	hs, _ := got["headers"].([]string)
	if got["scheme"] != "https" || got["method"] != "POST" || got["verifyCertificate"] != "off" || got["followRedirects"] != 0 ||
		len(hs) != 2 || hs[0] != "Authorization: Bearer x" || got["okStatus"] != "200-399, 401" {
		t.Errorf("normalized = %#v", got)
	}
}

func TestTheApiEditorSettingsAreChecked(t *testing.T) {
	bad := []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"method": "GET", "body": "x"}, "POST, PUT, PATCH, DELETE"},
		{map[string]any{"method": "PUT", "bodyType": "json", "body": "{nope"}, "no valid JSON"},
		{map[string]any{"bodyType": "json"}, "needs a body"},
		{map[string]any{"bodyType": "xml", "method": "POST", "body": "x"}, "raw, json, form"},
		{map[string]any{"httpVersion": "2", "scheme": "http"}, "needs the scheme https"},
		{map[string]any{"httpVersion": "3"}, "1.1, 2"},
		{map[string]any{"expectRegex": "(unclosed"}, "cannot be read"},
		{map[string]any{"expectJson": "data..x"}, "Line 1"},
		{map[string]any{"expectJson": "ok\n=nothing"}, "Line 2"},
		{map[string]any{"expectHeader": "bad name: x"}, "is no header name"},
		{map[string]any{"expectJson": strings.Repeat("a\n", 21)}, "more than 20 lines"},
	}
	for _, c := range bad {
		if _, err := NormalizeCheckSettings("http", c.in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want %q", c.in, err, c.want)
		}
	}
	got, err := NormalizeCheckSettings("http", map[string]any{
		"method": "patch", "bodyType": "JSON", "body": `{"a":1}`, "httpVersion": "2", "expectRegex": `"a":\s*1`,
		"expectJson": " data.items[0].name=x \n\n status ", "expectHeader": []any{"X-Api-Version: 2", "ETag"},
	})
	if err != nil {
		t.Fatal(err)
	}
	js, _ := got["expectJson"].([]string)
	hs, _ := got["expectHeader"].([]string)
	if got["method"] != "PATCH" || got["bodyType"] != "json" || got["httpVersion"] != "2" || len(js) != 2 || js[0] != "data.items[0].name=x" || js[1] != "status" || len(hs) != 2 {
		t.Errorf("normalized = %#v", got)
	}
	// the other kinds have none of these keys
	if _, err := NormalizeCheckSettings("tcp", map[string]any{"expectJson": "a", "port": 1.0}); err == nil {
		t.Error("a TCP check has no JSON checks")
	}
	own := map[string]any{"expectJson": []string{"a=b"}, "bodyType": "form"}
	v, err := Load("", noEnv, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := ResolveHTTP(own, v)
	if r.Version != "1.1" || r.BodyType != "form" || len(r.ExpectJSON) != 1 {
		t.Errorf("resolved = %+v", r)
	}
	v2, err := Load("", noEnv, map[string]string{"probe.http.version": "2"})
	if err != nil {
		t.Fatal(err)
	}
	r = ResolveHTTP(map[string]any{"httpVersion": "1.1"}, v2)
	if r.Version != "1.1" {
		t.Errorf("the check overrides the global setting: %+v", r)
	}
	if r = ResolveHTTP(nil, v2); r.Version != "2" {
		t.Errorf("the global setting applies when the check has none: %+v", r)
	}
}

func TestDNSSettingsAreChecked(t *testing.T) {
	bad := []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"type": "SPF"}, "A, AAAA, MX, TXT, CNAME, NS, SOA, SRV, PTR"},
		{map[string]any{"server": "example.org"}, "not the address of a DNS server"},
		{map[string]any{"name": "bad name!"}, "name"},
		{map[string]any{"count": 0.0}, "between 1 and 100"},
	}
	for _, c := range bad {
		if _, err := NormalizeCheckSettings("dns", c.in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want %q", c.in, err, c.want)
		}
	}
	got, err := NormalizeCheckSettings("dns", map[string]any{"type": "mx", "server": "10.0.0.53:5353", "name": "example.org", "expect": "mx1"})
	if err != nil || got["type"] != "MX" || got["server"] != "10.0.0.53:5353" || got["name"] != "example.org" {
		t.Errorf("got %#v, %v", got, err)
	}
}

func TestUnknownKindListsAllKinds(t *testing.T) {
	_, err := NormalizeCheckSettings("gopher", nil)
	if err == nil || !strings.Contains(err.Error(), "icmp, tcp, http, dns") {
		t.Errorf("err = %v, want the list of kinds", err)
	}
	if !ValidCheckKind("http") || ValidCheckKind("gopher") {
		t.Error("ValidCheckKind is wrong")
	}
}

func TestUnknownKeyNamesTheKeysOfTheKind(t *testing.T) {
	_, err := NormalizeCheckSettings("tcp", map[string]any{"path": "/"})
	if err == nil || !strings.Contains(err.Error(), "count, ipVersion, lookup, port, sourceAddress") {
		t.Errorf("err = %v", err)
	}
}

func TestResolveUsesOwnValuesThenSettings(t *testing.T) {
	v, err := Load("", noEnv, map[string]string{"probe.http.count": "7", "probe.tcp.ip_version": "6", "probe.dns.resolver": "10.0.0.53"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ResolveHTTP(nil, v).Count; got != 7 {
		t.Errorf("count = %d, want 7", got)
	}
	if got := ResolveHTTP(map[string]any{"count": 2.0}, v).Count; got != 2 {
		t.Errorf("own count = %d, want 2", got)
	}
	if h := ResolveHTTP(map[string]any{"scheme": "https"}, v); h.Port != 443 || h.Path != "/" || h.Method != "GET" || !h.VerifyCertificate || h.OKStatus != "200-399" {
		t.Errorf("https defaults = %+v", h)
	}
	if h := ResolveHTTP(map[string]any{"scheme": "http", "verifyCertificate": "off", "okStatus": "200"}, v); h.Port != 80 || h.VerifyCertificate || h.OKStatus != "200" {
		t.Errorf("http own = %+v", h)
	}
	if h := ResolveHTTP(map[string]any{"headers": []any{"X-A: b"}, "headersSealed": "abc"}, v); len(h.Headers) != 1 || h.HeadersSealed != "abc" {
		t.Errorf("headers = %+v", h)
	}
	tc := ResolveTCP(map[string]any{"port": 22.0}, v)
	if tc.Port != 22 || tc.Count != v.Int("probe.tcp.count") || tc.IPVersion != 6 {
		t.Errorf("tcp = %+v", tc)
	}
	if tc := ResolveTCP(map[string]any{"port": 22.0, "ipVersion": "auto"}, v); tc.IPVersion != 0 {
		t.Errorf("auto must override the setting 6, got %d", tc.IPVersion)
	}
	if d := ResolveDNS(map[string]any{"name": "a.test"}, v); d.Name != "a.test" || d.Type != "A" || d.Count != v.Int("probe.dns.count") {
		t.Errorf("dns = %+v", d)
	}
}

func TestCheckLabels(t *testing.T) {
	cases := []struct {
		kind, address, want string
		own                 map[string]any
	}{
		{"icmp", "h", "Ping", nil},
		{"tcp", "h", "TCP 443", map[string]any{"port": 443.0}},
		{"http", "h", "HTTPS /", nil},
		{"http", "h", "HTTPS /health", map[string]any{"path": "/health"}},
		{"http", "h", "HTTP :8080 /x", map[string]any{"scheme": "http", "port": 8080.0, "path": "/x"}},
		{"http", "h", "HTTPS /x", map[string]any{"port": 443.0, "path": "/x"}},
		{"dns", "example.org", "DNS A example.org", map[string]any{"type": "A"}},
		{"dns", "10.0.0.53", "DNS MX a.test", map[string]any{"name": "a.test", "type": "MX"}},
		{"ftp", "h", "FTP", nil},
	}
	for _, c := range cases {
		if got := CheckLabel(c.kind, c.own, c.address); got != c.want {
			t.Errorf("CheckLabel(%s, %v, %s) = %q, want %q", c.kind, c.own, c.address, got, c.want)
		}
	}
}

func TestOkStatusSettingIsChecked(t *testing.T) {
	if err := Validate("probe.http.ok_status", "200-399, 401"); err != nil {
		t.Errorf("a valid list was refused: %v", err)
	}
	for _, bad := range []string{"abc", "99", "300-200", "200,,300"} {
		if err := Validate("probe.http.ok_status", bad); err == nil {
			t.Errorf("probe.http.ok_status %q must be refused", bad)
		}
	}
	if _, err := NormalizeCheckSettings("http", map[string]any{"okStatus": "abc"}); err == nil || !strings.Contains(err.Error(), "200-399, 401") {
		t.Errorf("a check with okStatus abc must be refused with the form, got %v", err)
	}
}
