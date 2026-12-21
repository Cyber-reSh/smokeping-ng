package notify

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/store"
)

func pathAlarm(path string, kind string) store.AlertEvent {
	return store.AlertEvent{At: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC), Kind: kind, RuleID: 4, RuleName: "Host is down",
		TargetName: "router via " + path, Message: `Loss on "router via ` + path + `" is 100 %.`, CheckID: int64(len(path)),
		PathName: path, PathGroup: 7, PathCount: 3}
}

// fakeAfter hands out channels that the test fires itself and remembers the asked durations.
type fakeAfter struct {
	mu    sync.Mutex
	asked []time.Duration
	chans []chan time.Time
}

func (a *fakeAfter) after(d time.Duration) <-chan time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := make(chan time.Time, 1)
	a.asked, a.chans = append(a.asked, d), append(a.chans, c)
	return c
}

func (a *fakeAfter) fireAll() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.chans {
		select {
		case c <- time.Now():
		default:
		}
	}
}

func (a *fakeAfter) durations() []time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]time.Duration(nil), a.asked...)
}

func TestPathAlarmsOfOneCheckBecomeOneMessage(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "0", "alerts.place_settle_seconds": "1"})
	f.channel("A", "ntfy://ntfy.sh/a")
	defer f.run()()
	for _, p := range []string{"Server", "Uplink B", "Office"} {
		f.svc.Event(pathAlarm(p, store.EventRaised))
	}
	f.waitSent(1)
	time.Sleep(200 * time.Millisecond)
	if f.fs.count() != 1 {
		t.Fatalf("sent %d messages, want one for the check", f.fs.count())
	}
	m := f.fs.sent[0]
	if m.title != "Alarm started: router" || !strings.HasPrefix(m.body, "On every place.\n") {
		t.Errorf("message = %q / %q", m.title, m.body)
	}
	for _, p := range []string{"Server", "Uplink B", "Office"} {
		if !strings.Contains(m.body, `Loss on "router via `+p+`" is 100 %.`) {
			t.Errorf("body misses the path %s: %q", p, m.body)
		}
	}
}

func TestOnePathDownSaysOnlyThatPath(t *testing.T) {
	joined := joinPaths([]store.AlertEvent{pathAlarm("Uplink B", store.EventRaised)})
	if len(joined) != 1 || !strings.HasPrefix(joined[0].Message, "Only on place Uplink B.\n") || joined[0].TargetName != "router" {
		t.Errorf("joined = %+v", joined)
	}
	two := joinPaths([]store.AlertEvent{pathAlarm("Uplink B", store.EventRaised), pathAlarm("Office", store.EventRaised), pathAlarm("Office", store.EventCleared)})
	if len(two) != 2 || !strings.HasPrefix(two[0].Message, "Only on places Office, Uplink B.\n") || !strings.HasPrefix(two[1].Message, "Only on place Office.\n") {
		t.Errorf("joined = %+v, want the started and the ended alarms apart", two)
	}
	plain := store.AlertEvent{Kind: store.EventRaised, Message: "m", TargetName: "x"}
	if got := joinPaths([]store.AlertEvent{plain}); len(got) != 1 || got[0].Message != "m" {
		t.Errorf("an alarm without paths = %+v, want it unchanged", got)
	}
}

func TestSettleZeroStillJoinsOneBatch(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "1", "alerts.place_settle_seconds": "0"})
	f.channel("A", "ntfy://ntfy.sh/a")
	defer f.run()()
	f.svc.Event(pathAlarm("Server", store.EventRaised))
	f.svc.Event(pathAlarm("Office", store.EventRaised))
	f.waitSent(1)
	time.Sleep(200 * time.Millisecond)
	if f.fs.count() != 1 || !strings.HasPrefix(f.fs.sent[0].body, "Only on places Office, Server.\n") {
		t.Errorf("sent = %+v, want one message for both paths", f.fs.sent)
	}
}

func TestSettleUsesTheSetting(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "0", "alerts.place_settle_seconds": "5"})
	a := &fakeAfter{}
	f.svc.after = a.after
	f.channel("A", "ntfy://ntfy.sh/a")
	defer f.run()()
	f.svc.Event(pathAlarm("Server", store.EventRaised))
	deadline := time.Now().Add(5 * time.Second)
	for len(a.durations()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if d := a.durations(); len(d) != 1 || d[0] != 5*time.Second {
		t.Fatalf("waits = %v, want one of 5 s", d)
	}
	f.svc.Event(pathAlarm("Office", store.EventRaised))
	time.Sleep(100 * time.Millisecond)
	if f.fs.count() != 0 {
		t.Fatal("nothing is sent before the wait is over")
	}
	a.fireAll()
	f.waitSent(1)
	if !strings.HasPrefix(f.fs.sent[0].body, "Only on places Office, Server.\n") {
		t.Errorf("body = %q", f.fs.sent[0].body)
	}
}
