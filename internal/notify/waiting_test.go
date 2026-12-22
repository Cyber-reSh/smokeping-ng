package notify

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/store"
)

// fakeClock is a clock the test moves by hand.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// waitingFixture has a clock of its own and tries a waiting message again after 60 s, then 120 s, at most 600 s.
func waitingFixture(t *testing.T, kv map[string]string) (*fixture, *fakeClock) {
	t.Helper()
	base := map[string]string{"trace.notification_wait_seconds": "0", "notify.group_window_seconds": "0",
		"notify.waiting_retry_seconds": "60", "notify.waiting_retry_max_seconds": "600"}
	for k, v := range kv {
		base[k] = v
	}
	f := newFixture(t, base)
	clock := &fakeClock{t: time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)}
	f.svc.now = clock.now
	return f, clock
}

func (f *fixture) waiting(channelID int64) []store.WaitingMessage {
	f.t.Helper()
	rows, err := f.st.WaitingFor(context.Background(), channelID)
	if err != nil {
		f.t.Fatal(err)
	}
	return rows
}

func (f *fixture) failuresLeft(u string) int {
	f.fs.mu.Lock()
	defer f.fs.mu.Unlock()
	return f.fs.failures[u]
}

const topic = "ntfy://ntfy.sh/topic"

func TestAMessageWaitsWhileItsChannelCannotBeReached(t *testing.T) {
	f, clock := waitingFixture(t, nil)
	ch := f.channel("Phone", topic)
	f.fs.failures[topic] = 2
	ctx := context.Background()

	f.svc.deliver(ctx, raised) // the first attempt fails
	if f.fs.count() != 0 || len(f.waiting(ch.ID)) != 1 {
		t.Fatalf("sent %d, waiting %d: the failed message has to wait", f.fs.count(), len(f.waiting(ch.ID)))
	}
	clock.add(59 * time.Second)
	f.svc.sendWaiting(ctx, false)
	if f.failuresLeft(topic) != 1 {
		t.Fatal("the message was tried again before notify.waiting_retry_seconds was over")
	}
	clock.add(time.Second)
	f.svc.sendWaiting(ctx, false) // the second attempt fails; the next wait is twice as long
	if f.failuresLeft(topic) != 0 || f.fs.count() != 0 {
		t.Fatalf("after 60 s the message has to be tried again: failures left %d, sent %d", f.failuresLeft(topic), f.fs.count())
	}
	clock.add(119 * time.Second)
	f.svc.sendWaiting(ctx, false)
	if f.fs.count() != 0 {
		t.Fatal("the second wait has to be 120 s")
	}
	clock.add(time.Second)
	f.svc.sendWaiting(ctx, false)
	if f.fs.count() != 1 || len(f.waiting(ch.ID)) != 0 {
		t.Fatalf("sent %d, waiting %d: the message has to arrive once the channel works", f.fs.count(), len(f.waiting(ch.ID)))
	}
	body := f.fs.sent[0].body
	if !strings.HasPrefix(body, Body(raised)) || !strings.Contains(body, "Sent late: it has waited since 2026-12-22T06:00:00Z") {
		t.Errorf("body = %q, want the alarm and a line that says since when it waited", body)
	}
}

func TestAMessageThatArrivesAtOnceCarriesNoNote(t *testing.T) {
	f, _ := waitingFixture(t, nil)
	ch := f.channel("Phone", topic)
	f.svc.deliver(context.Background(), raised)
	if f.fs.count() != 1 || f.fs.sent[0].body != Body(raised) || len(f.waiting(ch.ID)) != 0 {
		t.Errorf("sent = %+v, waiting %d", f.fs.sent, len(f.waiting(ch.ID)))
	}
}

func TestTheWaitBetweenTriesStopsGrowingAtItsMaximum(t *testing.T) {
	f, clock := waitingFixture(t, map[string]string{"notify.waiting_retry_seconds": "100", "notify.waiting_retry_max_seconds": "250"})
	ch := f.channel("Phone", topic)
	f.fs.failures[topic] = 100
	ctx := context.Background()
	f.svc.deliver(ctx, raised)
	for i, want := range []time.Duration{100 * time.Second, 200 * time.Second, 250 * time.Second, 250 * time.Second} {
		rows := f.waiting(ch.ID)
		if got := rows[0].NextAt.Sub(clock.now()); got != want {
			t.Fatalf("wait %d = %v, want %v", i+1, got, want)
		}
		clock.add(want)
		f.svc.sendWaiting(ctx, false)
	}
}

func TestWaitingMessagesLeaveOldestFirstOnceTheChannelWorks(t *testing.T) {
	f, clock := waitingFixture(t, nil)
	f.channel("Phone", topic)
	f.fs.failures[topic] = 2
	ctx := context.Background()
	first, second := raised, raised
	first.TargetName, second.TargetName = "first", "second"
	f.svc.deliver(ctx, first)
	clock.add(10 * time.Second)
	f.svc.deliver(ctx, second) // the first is not due yet, so only the second is tried
	if f.fs.count() != 0 {
		t.Fatalf("sent %d while the channel is down", f.fs.count())
	}
	clock.add(51 * time.Second) // the first is due, the second not yet
	f.svc.sendWaiting(ctx, false)
	if f.fs.count() != 2 || f.fs.sent[0].title != "Alarm started: first" || f.fs.sent[1].title != "Alarm started: second" {
		t.Errorf("sent = %+v, want both, the older one first", f.fs.sent)
	}
}

// pickySender refuses every message whose body holds "refused".
type pickySender struct{ *fakeSender }

func (s pickySender) Send(ctx context.Context, u, title, body string) error {
	if strings.Contains(body, "refused") {
		return errors.New("the service answered 400")
	}
	return s.fakeSender.Send(ctx, u, title, body)
}

func TestAMessageTheServiceRefusesDoesNotHoldBackTheOthers(t *testing.T) {
	f, clock := waitingFixture(t, nil)
	ch := f.channel("Phone", topic)
	f.svc.sender = pickySender{f.fs}
	ctx := context.Background()
	bad := raised
	bad.Message = "refused"
	f.svc.deliver(ctx, bad)
	clock.add(5 * time.Second)
	f.svc.deliver(ctx, raised)
	if f.fs.count() != 1 || f.fs.sent[0].body != Body(raised) {
		t.Fatalf("sent = %+v, want the second message although the first one fails", f.fs.sent)
	}
	if rows := f.waiting(ch.ID); len(rows) != 1 || rows[0].Tries != 2 {
		t.Errorf("waiting = %+v, want the refused message alone, tried twice", rows)
	}
}

func TestAMessageIsGivenUpAfterTheKeepTime(t *testing.T) {
	f, clock := waitingFixture(t, map[string]string{"notify.waiting_keep_hours": "2"})
	ch := f.channel("Phone", topic)
	f.fs.failures[topic] = 1
	ctx := context.Background()
	f.svc.deliver(ctx, raised)
	clock.add(2*time.Hour + time.Second)
	f.svc.sendWaiting(ctx, false)
	if f.fs.count() != 0 || len(f.waiting(ch.ID)) != 0 {
		t.Fatalf("sent %d, waiting %d: after 2 hours the message is given up", f.fs.count(), len(f.waiting(ch.ID)))
	}
	got, _ := f.st.GetChannel(ctx, ch.ID)
	if got.LastOK == nil || *got.LastOK || !strings.Contains(got.LastError, "given up after 2 hours") || !strings.Contains(got.LastError, "Alarm started: Core / router") {
		t.Errorf("channel = %+v, want a note that names the message and the time", got)
	}
}

func TestMessagesForASwitchedOffChannelAreDropped(t *testing.T) {
	f, clock := waitingFixture(t, nil)
	ch := f.channel("Phone", topic)
	f.fs.failures[topic] = 1
	ctx := context.Background()
	f.svc.deliver(ctx, raised)
	if _, err := f.svc.Save(ctx, ch.ID, ChannelInput{Enabled: yes(false)}); err != nil {
		t.Fatal(err)
	}
	clock.add(time.Hour)
	f.svc.sendWaiting(ctx, false)
	if f.fs.count() != 0 || len(f.waiting(ch.ID)) != 0 {
		t.Errorf("sent %d, waiting %d: a switched off channel gets nothing", f.fs.count(), len(f.waiting(ch.ID)))
	}
}

func TestAMessageStillLeavesWhenTheDatabaseCannotKeepIt(t *testing.T) {
	f, _ := waitingFixture(t, nil)
	f.channel("Phone", topic)
	f.st.DB().SetMaxOpenConns(1)
	if _, err := f.st.DB().Exec("PRAGMA query_only = 1"); err != nil {
		t.Fatal(err)
	}
	f.svc.deliver(context.Background(), raised)
	if f.fs.count() != 1 {
		t.Errorf("sent %d, want 1: a database that takes no rows must not swallow the alarm", f.fs.count())
	}
}

func TestTheListShowsHowManyMessagesWait(t *testing.T) {
	f, _ := waitingFixture(t, nil)
	f.channel("Phone", topic)
	f.channel("Mail", "ntfy://ntfy.sh/other")
	f.fs.failures[topic] = 1
	f.svc.deliver(context.Background(), raised)
	views, err := f.svc.List(context.Background())
	if err != nil || len(views) != 2 || views[0].Waiting != 1 || views[1].Waiting != 0 {
		t.Errorf("views = %+v, %v: want one waiting message on the first channel", views, err)
	}
}

// fakeTick hands out one channel per wait, which the test fires.
type fakeTick struct {
	mu sync.Mutex
	cs []chan time.Time
}

func (a *fakeTick) tick(time.Duration) <-chan time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := make(chan time.Time, 1)
	a.cs = append(a.cs, c)
	return c
}

func (a *fakeTick) fire() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.cs {
		select {
		case c <- time.Time{}:
		default:
		}
	}
}

func TestRunLooksAfterWaitingMessages(t *testing.T) {
	f, clock := waitingFixture(t, nil)
	ch := f.channel("Phone", topic)
	ticks := &fakeTick{}
	f.svc.tick = ticks.tick
	f.fs.failures[topic] = 1
	defer f.run()()
	f.svc.Event(raised)
	deadline := time.Now().Add(5 * time.Second)
	for (f.failuresLeft(topic) != 0 || len(f.waiting(ch.ID)) != 1 || f.waiting(ch.ID)[0].Tries != 1) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	ticks.fire()
	time.Sleep(50 * time.Millisecond)
	if f.fs.count() != 0 {
		t.Fatal("the message was sent again before its wait was over")
	}
	clock.add(61 * time.Second)
	ticks.fire()
	f.waitSent(1)
}

func TestWaitingMessagesAreSentAfterARestart(t *testing.T) {
	f, _ := waitingFixture(t, nil)
	ch := f.channel("Phone", topic)
	f.fs.failures[topic] = 1
	f.svc.deliver(context.Background(), raised) // fails, and then the server stops

	second := New(f.st, f.fs, f.svc.cipher, f.svc.values(), f.svc.now)
	f.svc = second
	defer f.run()()
	f.waitSent(1) // the start does not wait for notify.waiting_retry_seconds
	deadline := time.Now().Add(5 * time.Second)
	for len(f.waiting(ch.ID)) != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := len(f.waiting(ch.ID)); n != 0 {
		t.Errorf("waiting = %d after the delivery", n)
	}
}
