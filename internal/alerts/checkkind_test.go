package alerts

import (
	"context"
	"strings"
	"testing"

	"github.com/brightcolor/spng/internal/store"
)

// addCheck gives an existing host one more check.
func (f *fixture) addCheck(host store.Target, kind string, settings map[string]any) store.Check {
	f.t.Helper()
	c, err := f.st.CreateCheck(context.Background(), store.Check{TargetID: host.ID, Kind: kind, Enabled: true, Settings: settings})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.e.Reload(context.Background()); err != nil {
		f.t.Fatal(err)
	}
	return c
}

func lostAll(check int64) store.Round { return store.Round{CheckID: check, Sent: 10} }

func TestRuleForPingDoesNotFireOnAnHTTPCheckOfTheSameHost(t *testing.T) {
	f := newFixture(t)
	host, ping := f.host(0, "router")
	web := f.addCheck(host, "http", map[string]any{"path": "/health"})
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 50, RaiseRounds: 2, ClearBelow: 5, ClearRounds: 1, CheckKind: "icmp"})
	for i := 0; i < 4; i++ {
		f.observe(lostAll(web.ID))
	}
	if len(f.active()) != 0 || len(f.events()) != 0 {
		t.Fatalf("a rule for ping reacted to an HTTP check: %v", f.events())
	}
	f.observe(lostAll(ping.ID))
	f.observe(lostAll(ping.ID))
	if len(f.active()) != 1 {
		t.Errorf("the same rule must still watch the ping check, active = %v", f.active())
	}
}

func TestRuleForAnyKindFiresOnHTTP(t *testing.T) {
	f := newFixture(t)
	host, _ := f.host(0, "router")
	web := f.addCheck(host, "http", map[string]any{"path": "/health"})
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 50, RaiseRounds: 2, ClearBelow: 5, ClearRounds: 1})
	f.observe(lostAll(web.ID))
	f.observe(lostAll(web.ID))
	ev := f.events()
	if len(ev) != 1 || !strings.Contains(ev[0].Message, `"router / HTTPS /health"`) || ev[0].TargetName != "router / HTTPS /health" {
		t.Errorf("events = %+v, want the alarm to name the check", ev)
	}
}

func TestPingMessagesStayTheSame(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	f.rule(store.AlertRule{Metric: store.MetricMedian, RaiseAbove: 100, RaiseRounds: 3, ClearBelow: 80, ClearRounds: 1})
	for i := 0; i < 3; i++ {
		f.observe(lostAll(c.ID))
	}
	ev := f.events()
	want := `"router" gave no answer to any ping for 3 rounds in a row, so the median is above 100 ms.`
	if len(ev) != 1 || ev[0].Message != want || ev[0].TargetName != "router" {
		t.Errorf("events = %+v, want the old text %q for the host path", ev, want)
	}
}

func TestMessagesNameTheThingEachKindSends(t *testing.T) {
	for kind, noun := range map[string]string{"tcp": "connection", "http": "request", "dns": "query"} {
		f := newFixture(t)
		host, _ := f.host(0, "router")
		settings := map[string]any{"port": 22}
		if kind == "dns" {
			settings = map[string]any{"name": "a.test"}
		}
		c := f.addCheck(host, kind, settings)
		f.rule(store.AlertRule{Metric: store.MetricMedian, RaiseAbove: 100, RaiseRounds: 3, ClearBelow: 80, ClearRounds: 1, CheckKind: kind})
		for i := 0; i < 3; i++ {
			f.observe(lostAll(c.ID))
		}
		ev := f.events()
		if len(ev) != 1 || !strings.Contains(ev[0].Message, "gave no answer to any "+noun+" for 3 rounds in a row, so the median is above 100 ms.") {
			t.Errorf("%s: events = %+v, want the noun %q", kind, ev, noun)
		}
	}
}

func TestTCPMessageSaysConnection(t *testing.T) {
	f := newFixture(t)
	host, _ := f.host(0, "router")
	c := f.addCheck(host, "tcp", map[string]any{"port": 443})
	f.rule(store.AlertRule{Metric: store.MetricMedian, RaiseAbove: 100, RaiseRounds: 3, ClearBelow: 80, ClearRounds: 1})
	for i := 0; i < 3; i++ {
		f.observe(lostAll(c.ID))
	}
	want := `"router / TCP 443" gave no answer to any connection for 3 rounds in a row, so the median is above 100 ms.`
	if ev := f.events(); len(ev) != 1 || ev[0].Message != want {
		t.Errorf("events = %+v, want %q", ev, want)
	}
}

func TestChangingTheKindEndsTheAlarm(t *testing.T) {
	f := newFixture(t)
	host, _ := f.host(0, "router")
	web := f.addCheck(host, "http", map[string]any{})
	rule := f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 50, RaiseRounds: 2, ClearBelow: 5, ClearRounds: 1})
	f.observe(lostAll(web.ID))
	f.observe(lostAll(web.ID))
	if len(f.active()) != 1 {
		t.Fatalf("setup: active = %v", f.active())
	}
	rule.CheckKind = "icmp"
	if err := f.st.UpdateAlertRule(context.Background(), rule); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.active()) != 0 {
		t.Errorf("the alarm must end, active = %v", f.active())
	}
	ev := f.events()
	if len(ev) != 2 || ev[0].Kind != store.EventCleared || !strings.Contains(ev[0].Message, "the rule no longer applies to this kind of check") {
		t.Errorf("events = %+v, want a cleared entry with the reason", ev)
	}
}

func TestValidateChecksTheKindOfCheck(t *testing.T) {
	vals := values(t, nil)
	ok := store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 3}
	for _, kind := range []string{"", "icmp", "tcp", "http", "dns", "imap", "jmap", "pop3", "smtp", "ftp"} {
		r := ok
		r.CheckKind = kind
		if err := Validate(r, vals); err != nil {
			t.Errorf("kind %q must be accepted: %v", kind, err)
		}
	}
	ok.CheckKind = "gopher"
	err := Validate(ok, vals)
	if err == nil || !strings.Contains(err.Error(), "icmp, tcp, http, dns") {
		t.Errorf("err = %v, want it to list the kinds", err)
	}
}

func TestSentenceNamesTheScope(t *testing.T) {
	base := store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 3}
	for kind, want := range map[string]string{
		"icmp": "It looks at ping checks only.", "tcp": "It looks at TCP checks only.", "http": "It looks at HTTP checks only.",
		"dns": "It looks at DNS checks only.", "": "It looks at every kind of check.",
		"imap": "It looks at IMAP sign-in checks only.", "jmap": "It looks at JMAP sign-in checks only.",
		"redis": "It looks at Redis sign-in checks only.", "postgres": "It looks at PostgreSQL sign-in checks only.",
		"mysql": "It looks at MySQL sign-in checks only.", "ldap": "It looks at LDAP sign-in checks only.",
		"ntp": "It looks at NTP checks only.",
	} {
		r := base
		r.CheckKind = kind
		if got := Sentence(r); !strings.HasSuffix(got, want) {
			t.Errorf("kind %q: sentence %q lacks %q", kind, got, want)
		}
	}
}

func TestMailChecksSendSignIns(t *testing.T) {
	for _, kind := range []string{"imap", "jmap", "pop3", "smtp", "ftp", "ssh", "sftp", "redis", "postgres", "mysql", "ldap"} {
		if got := sentNoun(kind); got != "sign-in" {
			t.Errorf("%s: noun = %q, want sign-in", kind, got)
		}
	}
}

func TestNTPChecksSendRequests(t *testing.T) {
	if got := sentNoun("ntp"); got != "request" {
		t.Errorf("noun = %q, want request", got)
	}
}
