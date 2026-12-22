package scheduler

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/store"
)

func allKinds(f probe.Probe) map[string]probe.Probe {
	return map[string]probe.Probe{"icmp": f, "tcp": f, "http": f, "dns": f, "imap": f, "jmap": f, "pop3": f, "smtp": f, "ftp": f, "ssh": f, "sftp": f, "redis": f, "postgres": f, "mysql": f, "ldap": f, "ntp": f, "tls": f, "socket": f}
}

// addCheck adds a host with one check of the given kind and own settings.
func (e *env) addCheck(t *testing.T, kind, addr string, own map[string]any) store.Check {
	t.Helper()
	tg, err := e.st.CreateTarget(context.Background(), store.Target{Kind: "host", Name: "H-" + kind, Address: addr})
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.st.CreateCheck(context.Background(), store.Check{TargetID: tg.ID, Kind: kind, StepSeconds: 60, Enabled: true, Settings: own})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// oneRound runs the scheduler until the fake was called once.
func (e *env) oneRound(t *testing.T, f *probe.Fake) {
	t.Helper()
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "a round", func() bool { return f.Calls() >= 1 })
}

func TestPingOptionsAreUnchanged(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.icmp.packet_size": "100", "probe.icmp.packet_interval_ms": "300", "probe.icmp.timeout_ms": "1500"})
	e.addCheck(t, "icmp", "192.0.2.1", map[string]any{"count": 7})
	e.oneRound(t, f)
	o := f.LastOptions()
	if o.Count != 7 || o.PacketSize != 100 || o.PacketInterval != 300*time.Millisecond || o.Timeout != 1500*time.Millisecond {
		t.Errorf("options = %+v, want count 7, size 100, interval 300 ms, timeout 1.5 s", o)
	}
	if o.HTTP != nil || o.DNS != nil || o.Port != 0 {
		t.Errorf("a ping must not carry the request of another kind: %+v", o)
	}
}

func TestTCPOptionsComeFromSettingsAndOwnValues(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.tcp.count": "4", "probe.tcp.timeout_ms": "700", "probe.tcp.interval_ms": "150"})
	e.addCheck(t, "tcp", "192.0.2.2", map[string]any{"port": 22})
	e.oneRound(t, f)
	o := f.LastOptions()
	if o.Port != 22 || o.Count != 4 || o.Timeout != 700*time.Millisecond || o.PacketInterval != 150*time.Millisecond {
		t.Errorf("options = %+v, want port 22, count 4, timeout 700 ms, interval 150 ms", o)
	}

	g := &probe.Fake{Results: []probe.Result{ok3}}
	e2 := newEnv(t, allKinds(g), map[string]string{"probe.tcp.count": "4"})
	e2.addCheck(t, "tcp", "192.0.2.2", map[string]any{"port": 22, "count": 2})
	e2.oneRound(t, g)
	if n := g.LastOptions().Count; n != 2 {
		t.Errorf("count = %d, want the own 2", n)
	}
}

func TestHTTPOptionsCarryTheRequest(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.http.count": "2", "probe.http.max_body_kb": "32", "probe.http.follow_redirects": "5", "probe.http.verify_certificate": "off"})
	e.sched.SetVersion("1.2.3")
	e.addCheck(t, "http", "192.0.2.3", map[string]any{"scheme": "https", "path": "/health", "method": "POST", "body": "{}", "okStatus": "200", "expectText": "ok"})
	e.oneRound(t, f)
	o := f.LastOptions()
	h := o.HTTP
	if h == nil {
		t.Fatal("an HTTP check must carry its request")
	}
	if h.Scheme != "https" || h.Port != 443 || h.Path != "/health" || h.Method != "POST" || h.Body != "{}" || h.ExpectText != "ok" {
		t.Errorf("request = %+v", h)
	}
	if !probe.StatusOK(h.OKStatus, 200) || probe.StatusOK(h.OKStatus, 204) {
		t.Errorf("accepted statuses = %v, want exactly 200", h.OKStatus)
	}
	if h.UserAgent != "Smokeping-ng/1.2.3" || h.MaxBodyBytes != 32*1024 || h.FollowRedirects != 5 || h.VerifyCertificate || o.Count != 2 {
		t.Errorf("request = %+v count %d, want satellite Smokeping-ng/1.2.3, 32 KiB, 5 redirects, no certificate check, count 2", h, o.Count)
	}
}

func TestHTTPOptionsCarryTheApiEditorSettings(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.http.version": "2"})
	e.addCheck(t, "http", "192.0.2.3", map[string]any{
		"method": "PUT", "bodyType": "json", "body": `{"a":1}`, "expectRegex": "ok", "expectJson": []string{"data.ready=true"}, "expectHeader": []string{"X-Api"},
	})
	e.oneRound(t, f)
	o := f.LastOptions()
	h := o.HTTP
	if h.Method != "PUT" || h.BodyType != "json" || h.ExpectRegex != "ok" || len(h.ExpectJSON) != 1 || len(h.ExpectHeader) != 1 || h.Version != "2" {
		t.Errorf("request = %+v, want the new settings and the global HTTP version", h)
	}
	if o.Preview {
		t.Error("a saved check keeps nothing of the answers")
	}
	if _, err := e.sched.Test(context.Background(), "http", "192.0.2.3", map[string]any{"method": "GET"}); err != nil {
		t.Fatal(err)
	}
	if o := f.LastOptions(); !o.Preview || o.HTTP.Version != "2" {
		t.Errorf("a test round keeps the answer: %+v", o)
	}
}

func TestHTTPDefaultsMatchTheRegistry(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), nil)
	e.sched.SetVersion("9.9.9")
	e.addCheck(t, "http", "192.0.2.3", map[string]any{})
	e.oneRound(t, f)
	h := f.LastOptions().HTTP
	if h.MaxBodyBytes != 64*1024 || h.FollowRedirects != 3 || !h.VerifyCertificate || h.UserAgent != "Smokeping-ng/9.9.9" || h.Path != "/" || h.Method != "GET" {
		t.Errorf("request = %+v, want the defaults of the settings", h)
	}
}

type opener func(string) (string, error)

func (o opener) Open(s string) (string, error) { return o(s) }

func TestHTTPHeadersAreOpenedFromTheSealedForm(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), nil)
	e.sched.SetSecrets(opener(func(s string) (string, error) {
		if s != "sealed-1" {
			t.Errorf("opened %q, want the sealed text of the check", s)
		}
		return `["X-Token: abc"]`, nil
	}))
	e.addCheck(t, "http", "192.0.2.3", map[string]any{"headersSealed": "sealed-1"})
	e.oneRound(t, f)
	h := f.LastOptions().HTTP
	if len(h.Headers) != 1 || h.Headers[0] != "X-Token: abc" {
		t.Errorf("headers = %v, want the opened header", h.Headers)
	}
}

func TestUnreadableHeadersLeaveAGapAndExplainWhy(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), nil)
	e.sched.SetSecrets(opener(func(string) (string, error) { return "", errors.New("wrong key") }))
	c := e.addCheck(t, "http", "192.0.2.3", map[string]any{"headersSealed": "sealed-1"})
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "the problem is reported", func() bool { _, bad := e.sched.LastError(c.ID); return bad })
	msg, _ := e.sched.LastError(c.ID)
	if !strings.Contains(msg, "key file") {
		t.Errorf("message = %q, want it to name the key file", msg)
	}
	if f.Calls() != 0 || len(e.rounds(t, c.ID)) != 0 {
		t.Errorf("probe calls %d, rounds %d, want none: the check could not be set up", f.Calls(), len(e.rounds(t, c.ID)))
	}
}

func TestDNSOptions(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.dns.resolver": "10.0.0.53"})
	e.addCheck(t, "dns", "a.test", map[string]any{"type": "MX", "name": "a.test", "expect": "mx1"})
	e.oneRound(t, f)
	d := f.LastOptions().DNS
	if d == nil || d.Resolver != "10.0.0.53" || d.Type != "MX" || d.Name != "a.test" || d.Expect != "mx1" || d.Server != "" {
		t.Errorf("query = %+v, want type MX, name a.test, expect mx1 and the resolver of the setting", d)
	}
}

func TestGuardComesFromAllowedNetworks(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"target.allowed_networks": "10.0.0.0/8"})
	e.addCheck(t, "tcp", "10.1.1.1", map[string]any{"port": 80})
	e.oneRound(t, f)
	g := f.LastOptions().Guard
	if g == nil {
		t.Fatal("the guard must be set when target.allowed_networks is not empty")
	}
	if g(netip.MustParseAddr("127.0.0.1")) == nil || g(netip.MustParseAddr("10.2.3.4")) != nil {
		t.Error("the guard must refuse 127.0.0.1 and allow 10.2.3.4")
	}
}

func TestNoteOfALostRoundBecomesTheLastError(t *testing.T) {
	note := "The answer had status 503, which is not in 200-399."
	f := &probe.Fake{Results: []probe.Result{
		{Sent: 3, Note: note},
		ok3,
		{Sent: 3, RTTs: []time.Duration{time.Millisecond}, Note: "partly lost"},
	}}
	e := newEnv(t, allKinds(f), nil)
	c := e.addCheck(t, "http", "192.0.2.3", map[string]any{})
	e.run(t)
	e.idle(t, 2)

	e.clock.Advance(60 * time.Second)
	waitFor(t, "the first round", func() bool { return len(e.rounds(t, c.ID)) == 1 })
	if msg, ok := e.sched.LastError(c.ID); !ok || msg != note {
		t.Errorf("last error = %q, %v, want the note of the lost round", msg, ok)
	}
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "the second round", func() bool { return len(e.rounds(t, c.ID)) == 2 })
	if msg, ok := e.sched.LastError(c.ID); ok {
		t.Errorf("last error = %q, want it cleared by a round with answers", msg)
	}
	e.sched.setErr(c.ID, "old")
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "the third round", func() bool { return len(e.rounds(t, c.ID)) == 3 })
	if msg, ok := e.sched.LastError(c.ID); ok {
		t.Errorf("last error = %q, want it cleared by a partly lost round", msg)
	}
}

func TestCertExpiryIsKept(t *testing.T) {
	end := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	f := &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond}, CertExpires: end}}}
	e := newEnv(t, allKinds(f), nil)
	c := e.addCheck(t, "http", "192.0.2.3", map[string]any{})
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "a round", func() bool { return len(e.rounds(t, c.ID)) == 1 })
	if got := e.sched.Hints(c.ID).CertExpires; !got.Equal(end) {
		t.Errorf("CertExpires = %v, want %v", got, end)
	}
	if got := e.sched.Hints(c.ID + 99).CertExpires; !got.IsZero() {
		t.Errorf("an unknown check has no certificate hint, got %v", got)
	}
}

func TestChangedSettingsRestartTheLoop(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), nil)
	c := e.addCheck(t, "tcp", "192.0.2.2", map[string]any{"port": 22})
	e.run(t)
	e.idle(t, 2)
	if _, err := e.st.UpdateCheck(context.Background(), c.ID, store.CheckUpdate{Settings: &map[string]any{"port": 2222}}); err != nil {
		t.Fatal(err)
	}
	if err := e.sched.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "a round", func() bool { return f.Calls() >= 1 })
	if p := f.LastOptions().Port; p != 2222 {
		t.Errorf("port = %d, want the changed 2222", p)
	}
}

func TestTestRunsOneRoundWithoutStoring(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{{Sent: 4, RTTs: []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond}, Note: "Connection refused on port 22.", CertExpires: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}}}
	e := newEnv(t, allKinds(f), nil)
	res, err := e.sched.Test(context.Background(), "tcp", "127.0.0.1", map[string]any{"port": 22})
	if err != nil {
		t.Fatal(err)
	}
	if f.Calls() != 1 || res.Sent != 4 || len(res.RTTs) != 3 || res.RTTs[1] != 20 || res.LossPercent != 25 || res.Note != "Connection refused on port 22." || res.CertExpires.IsZero() {
		t.Errorf("calls %d result %+v, want one probe run and the numbers of the round", f.Calls(), res)
	}
	if f.LastOptions().Port != 22 {
		t.Errorf("options = %+v, want port 22", f.LastOptions())
	}
	cs, _ := e.st.ListChecks(context.Background())
	if len(cs) != 0 {
		t.Errorf("a test must not create anything, found %d checks", len(cs))
	}

	_, err = e.sched.Test(context.Background(), "gopher", "127.0.0.1", nil)
	if err == nil || !strings.Contains(err.Error(), "gopher") {
		t.Errorf("err = %v, want unknown_check_kind naming the kind", err)
	}
}

func TestTestReportsAnUnresolvableNameAsALostRound(t *testing.T) {
	f := &probe.Fake{Err: probe.ErrHostUnresolvable}
	e := newEnv(t, allKinds(f), nil)
	res, err := e.sched.Test(context.Background(), "tcp", "nowhere.invalid", map[string]any{"port": 22})
	if err != nil {
		t.Fatal(err)
	}
	if res.LossPercent != 100 || res.Note == "" {
		t.Errorf("result = %+v, want everything lost with the reason", res)
	}
}

func TestMailOptionsOpenThePassword(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.mail.pause_after_refusal_minutes": "7", "probe.imap.timeout_ms": "4000", "probe.imap.count": "2"})
	e.sched.SetVersion("9.9.9")
	e.sched.SetSecrets(opener(func(s string) (string, error) {
		if s != "sealed-pw" {
			t.Errorf("opened %q, want the sealed password of the check", s)
		}
		return "plain-pw", nil
	}))
	e.addCheck(t, "imap", "192.0.2.25", map[string]any{"username": "probe@example.org", "passwordSealed": "sealed-pw", "openMailbox": "on", "tls": "starttls", "port": 143.0})
	e.oneRound(t, f)
	o := f.LastOptions()
	m := o.Mail
	if m == nil || m.Password != "plain-pw" || m.Username != "probe@example.org" || m.TLS != "starttls" || m.Port != 143 || !m.OpenMailbox || !m.VerifyCertificate {
		t.Fatalf("sign-in = %+v, want the opened password and the own settings", m)
	}
	if m.PauseAfterRefusal != 7*time.Minute || o.Timeout != 4*time.Second || o.Count != 2 || m.UserAgent != "Smokeping-ng/9.9.9" {
		t.Errorf("options = %+v, sign-in = %+v, want the settings 7 min, 4 s, 2", o, m)
	}
}

func TestJMAPOptionsFollowTheSettings(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.jmap.path": "/jmap/session", "probe.http.max_body_kb": "8"})
	e.addCheck(t, "jmap", "mail.example.org", map[string]any{"auth": "bearer", "password": "tok"})
	e.oneRound(t, f)
	m := f.LastOptions().Mail
	if m == nil || m.Path != "/jmap/session" || m.Auth != "bearer" || m.Password != "tok" || m.Port != 443 || m.MaxBodyBytes != 8*1024 {
		t.Errorf("sign-in = %+v, want the path and the body limit of the settings", m)
	}
}

func TestEveryKindGetsTheDeniedNetworks(t *testing.T) {
	for _, kind := range []string{"icmp", "tcp", "http", "dns", "imap", "jmap"} {
		f := &probe.Fake{Results: []probe.Result{ok3}}
		e := newEnv(t, allKinds(f), map[string]string{"target.denied_networks": "198.51.100.0/24"})
		e.addCheck(t, kind, "192.0.2.9", map[string]any{"port": 80, "username": "probe", "password": "pw"})
		e.oneRound(t, f)
		g := f.LastOptions().Guard
		if g == nil {
			t.Errorf("%s: the guard must be set from target.denied_networks", kind)
			continue
		}
		if g(netip.MustParseAddr("198.51.100.4")) == nil || g(netip.MustParseAddr("192.0.2.9")) != nil {
			t.Errorf("%s: the guard must refuse 198.51.100.4 and allow 192.0.2.9", kind)
		}
	}
}

func TestTheDefaultKeepsChecksAwayFromLoopbackAndMetadata(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), nil)
	e.addCheck(t, "icmp", "192.0.2.9", nil)
	e.oneRound(t, f)
	g := f.LastOptions().Guard
	if g == nil {
		t.Fatal("the default of target.denied_networks must give a guard")
	}
	for _, a := range []string{"127.0.0.1", "169.254.169.254", "::1", "0.0.0.0", "fe80::1"} {
		if g(netip.MustParseAddr(a)) == nil {
			t.Errorf("%s must be refused by default", a)
		}
	}
	for _, a := range []string{"10.0.0.1", "192.168.1.1", "203.0.113.5"} {
		if err := g(netip.MustParseAddr(a)); err != nil {
			t.Errorf("%s must stay allowed by default: %v", a, err)
		}
	}
}

func TestNoListsGiveNoGuard(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"target.denied_networks": ""})
	e.addCheck(t, "icmp", "192.0.2.9", nil)
	e.oneRound(t, f)
	if f.LastOptions().Guard != nil {
		t.Error("without allowed and denied networks there is no guard")
	}
}

func TestTestRunsShareTheBudgetOfTheAddress(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3, ok3, ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"target.max_connections_per_second": "1", "target.rate_window_seconds": "5"})
	ctx := context.Background()
	if _, err := e.sched.Test(ctx, "tcp", "192.0.2.20", map[string]any{"port": 80, "count": 5}); err != nil {
		t.Fatalf("the first round fits into 5 connections: %v", err)
	}
	_, err := e.sched.Test(ctx, "tcp", "192.0.2.20", map[string]any{"port": 443, "count": 1})
	if err == nil || !strings.Contains(err.Error(), "target.max_connections_per_second") {
		t.Fatalf("err = %v, want the rate limit of the address", err)
	}
	if f.Calls() != 1 {
		t.Errorf("probe calls = %d, a refused round must not run", f.Calls())
	}
	if _, err := e.sched.Test(ctx, "tcp", "192.0.2.21", map[string]any{"port": 80, "count": 5}); err != nil {
		t.Errorf("another address has its own budget: %v", err)
	}
	e.sched.SetValues(settings(t, map[string]string{"target.max_connections_per_second": "0"}))
	if _, err := e.sched.Test(ctx, "tcp", "192.0.2.20", map[string]any{"port": 80, "count": 5}); err != nil {
		t.Errorf("0 switches the limit off at once: %v", err)
	}
}

func TestManyChecksOnOneAddressLeaveGapsWithTheReason(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3, ok3, ok3, ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"target.max_packets_per_second": "1", "target.rate_window_seconds": "20", "probe.icmp.count": "20"})
	a := e.addHost(t, "A", "192.0.2.30", 60)
	b := e.addHost(t, "B", "192.0.2.30", 60)
	e.run(t)
	e.idle(t, 3) // two checks plus the maintenance loop
	e.clock.Advance(60 * time.Second)
	reason := func() string {
		for _, c := range []store.Check{a, b} {
			if msg, ok := e.sched.LastError(c.ID); ok && strings.Contains(msg, "target.max_packets_per_second") {
				return msg
			}
		}
		return ""
	}
	waitFor(t, "a refused round", func() bool { return f.Calls() >= 1 && reason() != "" })
	if f.Calls() != 1 {
		t.Errorf("probe calls = %d, want 1: the second check finds the budget of the address used up", f.Calls())
	}
	if !strings.Contains(reason(), "192.0.2.30") {
		t.Errorf("reason = %q, want the address", reason())
	}
}

// A ping has no connection the guard could watch, so its options carry the guard for the probe to ask.
func TestAPingGetsTheAllowedNetworks(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"target.allowed_networks": "10.0.0.0/8"})
	e.addCheck(t, "icmp", "name.example", nil)
	e.oneRound(t, f)
	g := f.LastOptions().Guard
	if g == nil || g(netip.MustParseAddr("192.0.2.9")) == nil || g(netip.MustParseAddr("10.2.3.4")) != nil {
		t.Error("the guard of a ping must refuse 192.0.2.9 and allow 10.2.3.4")
	}
}

func TestTheStagesOfAProbeAreStored(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{30 * time.Millisecond}, Stages: map[string]time.Duration{
		probe.StageLookup: 10 * time.Millisecond, probe.StageConnect: 20 * time.Millisecond,
	}}}}
	e := newEnv(t, allKinds(f), nil)
	c := e.addCheck(t, "tcp", "192.0.2.2", map[string]any{"port": 22})
	e.oneRound(t, f)
	waitFor(t, "the breakdown", func() bool {
		s, err := e.st.StageSeries(context.Background(), c.ID, time.Unix(0, 0), time.Now().Add(100*24*time.Hour), 10)
		return err == nil && s.Median[probe.StageLookup] == 10 && s.Median[probe.StageConnect] == 20
	})
}

func TestTheLookupSettingReachesTheProbe(t *testing.T) {
	cases := []struct {
		name   string
		global map[string]string
		own    map[string]any
		want   bool
	}{
		{"default includes the lookup", nil, map[string]any{"port": 22}, false},
		{"the global setting excludes it", map[string]string{"probe.tcp.lookup": "exclude"}, map[string]any{"port": 22}, true},
		{"a check overrides the global setting", map[string]string{"probe.tcp.lookup": "exclude"}, map[string]any{"port": 22, "lookup": "include"}, false},
		{"a check can exclude on its own", nil, map[string]any{"port": 22, "lookup": "exclude"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &probe.Fake{Results: []probe.Result{ok3}}
			e := newEnv(t, allKinds(f), c.global)
			e.addCheck(t, "tcp", "192.0.2.2", c.own)
			e.oneRound(t, f)
			if got := f.LastOptions().ExcludeLookup; got != c.want {
				t.Errorf("ExcludeLookup = %v, want %v", got, c.want)
			}
		})
	}
}

func TestTheDepthAndTheWrongCredentialsReachTheProbe(t *testing.T) {
	cases := []struct {
		name   string
		kind   string
		global map[string]string
		own    map[string]any
		check  func(t *testing.T, m *probe.MailLogin, o probe.Options)
	}{
		{"a check without a depth signs in", "pop3", nil, map[string]any{"username": "u"}, func(t *testing.T, m *probe.MailLogin, o probe.Options) {
			if m.Depth != "login" || m.TLS != "implicit" || m.Port != 995 || o.Count != 3 {
				t.Errorf("mail = %+v, count %d", m, o.Count)
			}
		}},
		{"ready", "smtp", nil, map[string]any{"depth": "ready"}, func(t *testing.T, m *probe.MailLogin, o probe.Options) {
			if m.Depth != "ready" || m.HelloName != "smokeping-ng.invalid" || m.TLS != "starttls" {
				t.Errorf("mail = %+v", m)
			}
		}},
		{"wrong credentials with the settings", "ftp", map[string]string{
			"probe.login.reject_with": "wrong_password", "probe.login.invalid_username": "nobody", "probe.login.reject_min_interval_seconds": "120", "probe.login.reject_count": "2",
		}, map[string]any{"depth": "reject", "username": "u"}, func(t *testing.T, m *probe.MailLogin, o probe.Options) {
			if m.Depth != "reject" || m.RejectWith != "wrong_password" || m.InvalidUsername != "nobody" || m.RejectMinInterval != 2*time.Minute || o.Count != 2 {
				t.Errorf("mail = %+v, count %d", m, o.Count)
			}
		}},
		{"ssh carries the method and the pinned host key", "ssh", map[string]string{"probe.ssh.auth": "keyboard", "probe.ssh.port": "2222"},
			map[string]any{"username": "u", "hostKey": "SHA256:" + strings.Repeat("a", 43)}, func(t *testing.T, m *probe.MailLogin, o probe.Options) {
				if m.SSHAuth != "keyboard" || m.Port != 2222 || m.HostKey != "SHA256:"+strings.Repeat("a", 43) || m.TLS != "" {
					t.Errorf("mail = %+v", m)
				}
			}},
		{"ssh with its own method", "sftp", map[string]string{"probe.sftp.auth": "keyboard"}, map[string]any{"auth": "both", "openMailbox": "on"}, func(t *testing.T, m *probe.MailLogin, o probe.Options) {
			if m.SSHAuth != "both" || !m.OpenMailbox || m.Port != 22 {
				t.Errorf("mail = %+v", m)
			}
		}},
		{"wrong credentials with the defaults", "imap", nil, map[string]any{"depth": "reject"}, func(t *testing.T, m *probe.MailLogin, o probe.Options) {
			if m.RejectWith != "unknown_user" || m.InvalidUsername != "smokeping-ng-probe" || m.RejectMinInterval != 5*time.Minute || o.Count != 1 {
				t.Errorf("mail = %+v, count %d", m, o.Count)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &probe.Fake{Results: []probe.Result{ok3}}
			e := newEnv(t, allKinds(f), c.global)
			e.addCheck(t, c.kind, "192.0.2.2", c.own)
			e.oneRound(t, f)
			o := f.LastOptions()
			if o.Mail == nil {
				t.Fatal("the probe got no sign-in")
			}
			c.check(t, o.Mail, o)
		})
	}
}

func TestACheckThatSendsNoPasswordDoesNotHandItToTheProbe(t *testing.T) {
	own := func(depth, with string) map[string]any {
		return map[string]any{"depth": depth, "rejectWith": with, "username": "real-user", "password": "real-pw"}
	}
	for _, c := range []struct {
		name         string
		own          map[string]any
		user, passwd string
	}{
		{"login", own("login", ""), "real-user", "real-pw"},
		{"ready", own("ready", ""), "", ""},
		{"unknown user", own("reject", "unknown_user"), "", ""},
		{"wrong password", own("reject", "wrong_password"), "real-user", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &probe.Fake{Results: []probe.Result{ok3}}
			e := newEnv(t, allKinds(f), nil)
			e.addCheck(t, "pop3", "192.0.2.2", c.own)
			e.oneRound(t, f)
			m := f.LastOptions().Mail
			if m == nil || m.Username != c.user || m.Password != c.passwd {
				t.Errorf("mail = %+v, want user %q and password %q", m, c.user, c.passwd)
			}
		})
	}
}

func TestTLSOptionsCarryTheHandshake(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.tls.min_version": "1.3", "probe.tls.verify_certificate": "off", "probe.tls.timeout_ms": "900", "probe.tls.count": "2"})
	e.addCheck(t, "tls", "192.0.2.30", map[string]any{"starttls": "smtp", "port": 587, "alpn": "h2, http/1.1", "serverName": "mail.example.org"})
	e.oneRound(t, f)
	o := f.LastOptions()
	h := o.TLS
	if h == nil {
		t.Fatal("a TLS check must carry its handshake")
	}
	if h.StartTLS != "smtp" || h.Port != 587 || h.MinVersion != "1.3" || h.VerifyCertificate || h.ServerName != "mail.example.org" || len(h.ALPN) != 2 || h.ALPN[1] != "http/1.1" {
		t.Errorf("handshake = %+v", h)
	}
	if o.Count != 2 || o.Timeout != 900*time.Millisecond || o.Mail != nil || o.Socket != nil {
		t.Errorf("options = %+v", o)
	}
	// An own setting wins over the global one, and none means TLS from the first byte.
	g := &probe.Fake{Results: []probe.Result{ok3}}
	e2 := newEnv(t, allKinds(g), nil)
	e2.addCheck(t, "tls", "192.0.2.31", map[string]any{"starttls": "none", "minVersion": "1.0", "verifyCertificate": "off"})
	e2.oneRound(t, g)
	if h := g.LastOptions().TLS; h.StartTLS != "" || h.MinVersion != "1.0" || h.Port != 443 || h.VerifyCertificate {
		t.Errorf("handshake = %+v, want TLS from the first byte on port 443 with the own values", h)
	}
}

func TestSocketOptionsCarryTheExchange(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.socket.max_read_kb": "8", "probe.socket.count": "4", "probe.socket.timeout_ms": "1200"})
	e.addCheck(t, "socket", "192.0.2.32", map[string]any{"protocol": "udp", "port": 161, "send": `ping\r\n`, "expect": "pong"})
	e.oneRound(t, f)
	o := f.LastOptions()
	x := o.Socket
	if x == nil {
		t.Fatal("a socket check must carry its exchange")
	}
	if x.Protocol != "udp" || x.Port != 161 || x.Send != `ping\r\n` || x.Expect != "pong" || x.MaxReadBytes != 8*1024 {
		t.Errorf("exchange = %+v", x)
	}
	if o.Count != 4 || o.Timeout != 1200*time.Millisecond || o.Mail != nil || o.TLS != nil {
		t.Errorf("options = %+v", o)
	}
}

func TestDatabaseAndDirectoryOptionsCarryTheSignIn(t *testing.T) {
	for _, c := range []struct {
		kind string
		port int
		tls  string
	}{{"redis", 6379, "implicit"}, {"postgres", 5432, "starttls"}, {"mysql", 3306, "starttls"}, {"ldap", 389, "starttls"}} {
		t.Run(c.kind, func(t *testing.T) {
			f := &probe.Fake{Results: []probe.Result{ok3}}
			e := newEnv(t, allKinds(f), map[string]string{"probe." + c.kind + ".timeout_ms": "1500", "probe." + c.kind + ".count": "2"})
			own := map[string]any{"username": "probe", "password": "pw", "openMailbox": "on"}
			if c.kind == "postgres" || c.kind == "mysql" {
				own["database"] = "app"
			}
			e.addCheck(t, c.kind, "192.0.2.40", own)
			e.oneRound(t, f)
			o := f.LastOptions()
			m := o.Mail
			if m == nil {
				t.Fatalf("a %s check must carry its sign-in", c.kind)
			}
			if m.Port != c.port || m.TLS != c.tls || m.Username != "probe" || m.Password != "pw" || !m.OpenMailbox || m.Depth != "login" {
				t.Errorf("sign-in = %+v, want the usual way in with the own values", m)
			}
			if want := own["database"]; want != nil && m.Database != want {
				t.Errorf("database = %q, want %q", m.Database, want)
			} else if want == nil && m.Database != "" {
				t.Errorf("database = %q, a %s check has none", m.Database, c.kind)
			}
			if o.Count != 2 || o.Timeout != 1500*time.Millisecond || o.TLS != nil || o.Socket != nil || o.NTP != nil {
				t.Errorf("options = %+v", o)
			}
		})
	}
}

func TestTheDatabaseFollowsTheGlobalSetting(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.postgres.database": "monitoring"})
	e.addCheck(t, "postgres", "192.0.2.41", map[string]any{"username": "probe", "password": "pw"})
	e.oneRound(t, f)
	if got := f.LastOptions().Mail.Database; got != "monitoring" {
		t.Errorf("database = %q, want the global one", got)
	}
}

func TestTheOldLoginMethodsReachTheProbeOnlyWhenAllowed(t *testing.T) {
	for _, kind := range []string{"postgres", "mysql"} {
		f := &probe.Fake{Results: []probe.Result{ok3}}
		e := newEnv(t, allKinds(f), nil)
		e.addCheck(t, kind, "192.0.2.44", map[string]any{"username": "probe", "password": "pw"})
		e.oneRound(t, f)
		if f.LastOptions().Mail.LegacyLogin {
			t.Errorf("%s: the old methods must be off by default", kind)
		}
		g := &probe.Fake{Results: []probe.Result{ok3}}
		e2 := newEnv(t, allKinds(g), map[string]string{"probe." + kind + ".legacy_login": "on"})
		e2.addCheck(t, kind, "192.0.2.45", map[string]any{"username": "probe", "password": "pw"})
		e2.oneRound(t, g)
		if !g.LastOptions().Mail.LegacyLogin {
			t.Errorf("%s: the global setting must reach the probe", kind)
		}
	}
}

func TestNTPOptionsCarryTheQuery(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{ok3}}
	e := newEnv(t, allKinds(f), map[string]string{"probe.ntp.max_stratum": "4", "probe.ntp.count": "2", "probe.ntp.timeout_ms": "800", "probe.ntp.port": "1123"})
	e.addCheck(t, "ntp", "192.0.2.42", nil)
	e.oneRound(t, f)
	o := f.LastOptions()
	if o.NTP == nil || o.NTP.Port != 1123 || o.NTP.MaxStratum != 4 || o.Count != 2 || o.Timeout != 800*time.Millisecond || o.Mail != nil {
		t.Fatalf("options = %+v / %+v, want the global values", o, o.NTP)
	}
	g := &probe.Fake{Results: []probe.Result{ok3}}
	e2 := newEnv(t, allKinds(g), nil)
	e2.addCheck(t, "ntp", "192.0.2.43", map[string]any{"port": 124, "maxStratum": 2, "count": 1})
	e2.oneRound(t, g)
	if o := g.LastOptions(); o.NTP.Port != 124 || o.NTP.MaxStratum != 2 || o.Count != 1 {
		t.Errorf("options = %+v / %+v, want the own values", o, o.NTP)
	}
}

func TestEveryNewKindGetsTheDeniedNetworks(t *testing.T) {
	for _, kind := range []string{"redis", "postgres", "mysql", "ldap", "ntp"} {
		f := &probe.Fake{Results: []probe.Result{ok3}}
		e := newEnv(t, allKinds(f), map[string]string{"target.denied_networks": "198.51.100.0/24"})
		e.addCheck(t, kind, "192.0.2.9", map[string]any{"username": "probe", "password": "pw"})
		e.oneRound(t, f)
		g := f.LastOptions().Guard
		if g == nil || g(netip.MustParseAddr("198.51.100.4")) == nil || g(netip.MustParseAddr("192.0.2.9")) != nil {
			t.Errorf("%s: the guard must refuse 198.51.100.4 and allow 192.0.2.9", kind)
		}
	}
}

func TestTheNoticeOfARoundIsKeptUntilTheNextOne(t *testing.T) {
	f := &probe.Fake{Results: []probe.Result{
		{Sent: 3, RTTs: []time.Duration{time.Millisecond}, Notice: "The name server gives no answer."},
		ok3,
	}}
	e := newEnv(t, allKinds(f), nil)
	c := e.addCheck(t, "icmp", "192.0.2.3", map[string]any{})
	e.run(t)
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "the first round", func() bool { return len(e.rounds(t, c.ID)) == 1 })
	if got := e.sched.Hints(c.ID).Notice; got != "The name server gives no answer." {
		t.Errorf("notice = %q", got)
	}
	if msg, bad := e.sched.LastError(c.ID); bad {
		t.Errorf("last error = %q, a round with a notice did run", msg)
	}
	e.idle(t, 2)
	e.clock.Advance(60 * time.Second)
	waitFor(t, "the second round", func() bool { return len(e.rounds(t, c.ID)) == 2 })
	if got := e.sched.Hints(c.ID).Notice; got != "" {
		t.Errorf("notice = %q, want it gone after a round without one", got)
	}
}
