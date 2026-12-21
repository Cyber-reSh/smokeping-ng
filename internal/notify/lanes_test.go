package notify

import (
	"context"
	"strings"
	"testing"
	"time"
)

// slowSender holds every message to addresses that contain "slow" until the test ends.
type slowSender struct {
	*fakeSender
	release chan struct{}
}

func (s slowSender) Send(ctx context.Context, u, title, body string) error {
	if strings.Contains(u, "slow") {
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.fakeSender.Send(ctx, u, title, body)
}

func TestASlowChannelDoesNotDelayTheOthers(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "0", "trace.notification_wait_seconds": "0"})
	f.channel("Slow", "ntfy://ntfy.sh/slow")
	f.channel("Fast", "ntfy://ntfy.sh/fast")
	release := make(chan struct{})
	f.svc.sender = slowSender{f.fs, release}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { f.svc.Run(ctx); close(stopped) }()
	f.svc.Event(raised)
	f.svc.Event(raised)
	for deadline := time.Now().Add(10 * time.Second); f.fs.count() < 2 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if got := f.fs.count(); got != 2 {
		t.Errorf("the fast channel got %d messages while the slow one hangs, want 2", got)
	}
	close(release)
	cancel()
	<-stopped
	if got := f.fs.count(); got != 4 {
		t.Errorf("sent %d in all, want 4", got)
	}
}

func TestRunSendsWhatIsWaitingWhenItStops(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "60", "trace.notification_wait_seconds": "0"})
	f.channel("A", "ntfy://ntfy.sh/a")
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { f.svc.Run(ctx); close(stopped) }()
	f.svc.Event(raised) // Run collects it for a minute
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-stopped
	if got := f.fs.count(); got != 1 {
		t.Errorf("messages sent during the stop = %d, want 1", got)
	}
}

// crashingSender has a bug that shows for one address.
type crashingSender struct{ *fakeSender }

func (s crashingSender) Send(ctx context.Context, u, title, body string) error {
	if strings.Contains(u, "bad") {
		panic("bug")
	}
	return s.fakeSender.Send(ctx, u, title, body)
}

func TestACrashInOneChannelKeepsTheOthersGoing(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "0", "trace.notification_wait_seconds": "0"})
	f.channel("Bad", "ntfy://ntfy.sh/bad")
	f.channel("Good", "ntfy://ntfy.sh/good")
	f.svc.sender = crashingSender{f.fs}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { f.svc.Run(ctx); close(stopped) }()
	f.svc.Event(raised)
	f.svc.Event(raised)
	for deadline := time.Now().Add(10 * time.Second); f.fs.count() < 2 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-stopped
	if got := f.fs.count(); got != 2 {
		t.Errorf("the good channel got %d messages, want 2", got)
	}
}
