package notify

import (
	"context"
	"strings"
	"testing"
	"time"
)

// ownFixture reports the problems of the list and announces them after 5 minutes.
func ownFixture(t *testing.T, kv map[string]string) (*fixture, *fakeClock, *[]string) {
	t.Helper()
	base := map[string]string{"health.notify_after_minutes": "5"}
	for k, v := range kv {
		base[k] = v
	}
	f, clock := waitingFixture(t, base)
	f.channel("Phone", topic)
	problems := &[]string{}
	f.svc.SetHealth(func() []string { return *problems })
	return f, clock, problems
}

func TestAProblemOfTheServerThatStaysIsAnnouncedOnce(t *testing.T) {
	f, clock, problems := ownFixture(t, nil)
	ctx := context.Background()
	*problems = []string{"Finished rounds cannot be saved: disk full.", "3 of 19 checks started late."}
	f.svc.checkOwn(ctx)
	clock.add(4*time.Minute + 59*time.Second)
	f.svc.checkOwn(ctx)
	if f.fs.count() != 0 {
		t.Fatal("the problem was announced before health.notify_after_minutes was over")
	}
	clock.add(time.Second)
	f.svc.checkOwn(ctx)
	clock.add(time.Hour)
	f.svc.checkOwn(ctx)
	if f.fs.count() != 1 {
		t.Fatalf("sent %d messages, want one", f.fs.count())
	}
	m := f.fs.sent[0]
	if m.title != "Smokeping-ng has a problem" || !strings.Contains(m.body, "- Finished rounds cannot be saved: disk full.\n- 3 of 19 checks started late.") || !strings.Contains(m.body, "Time: 2026-12-22T06:05:00Z") {
		t.Errorf("message = %q / %q", m.title, m.body)
	}

	*problems = nil
	f.svc.checkOwn(ctx)
	clock.add(4 * time.Minute)
	f.svc.checkOwn(ctx)
	if f.fs.count() != 1 {
		t.Fatal("the end was announced before the server was well for health.notify_after_minutes")
	}
	clock.add(time.Minute)
	f.svc.checkOwn(ctx)
	clock.add(time.Hour)
	f.svc.checkOwn(ctx)
	if f.fs.count() != 2 || f.fs.sent[1].title != "Smokeping-ng works normally again" {
		t.Errorf("sent = %+v, want one message about the end", f.fs.sent)
	}
}

func TestAShortProblemOfTheServerStaysSilent(t *testing.T) {
	f, clock, problems := ownFixture(t, nil)
	ctx := context.Background()
	*problems = []string{"2 checks missed a round."}
	f.svc.checkOwn(ctx)
	clock.add(3 * time.Minute)
	*problems = nil
	f.svc.checkOwn(ctx)
	clock.add(3 * time.Minute)
	*problems = []string{"2 checks missed a round."}
	f.svc.checkOwn(ctx) // the count starts again
	clock.add(3 * time.Minute)
	f.svc.checkOwn(ctx)
	if f.fs.count() != 0 {
		t.Errorf("sent = %+v, want nothing for problems that last 3 minutes", f.fs.sent)
	}
}

func TestOwnProblemsStaySilentWhenSwitchedOff(t *testing.T) {
	f, clock, problems := ownFixture(t, map[string]string{"health.notify_after_minutes": "0"})
	*problems = []string{"Finished rounds cannot be saved."}
	f.svc.checkOwn(context.Background())
	clock.add(24 * time.Hour)
	f.svc.checkOwn(context.Background())
	if f.fs.count() != 0 {
		t.Errorf("sent = %+v, want nothing with health.notify_after_minutes = 0", f.fs.sent)
	}
}

func TestRunWatchesTheServerItself(t *testing.T) {
	f, clock, problems := ownFixture(t, map[string]string{"health.notify_after_minutes": "1"})
	ticks := &fakeTick{}
	f.svc.tick = ticks.tick
	*problems = []string{"Finished rounds cannot be saved."}
	defer f.run()()
	deadline := time.Now().Add(5 * time.Second)
	for f.fs.count() < 1 && time.Now().Before(deadline) {
		ticks.fire()
		time.Sleep(10 * time.Millisecond)
		clock.add(31 * time.Second)
	}
	f.waitSent(1)
}
