package notify

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

func values(t *testing.T, kv map[string]string) config.Values {
	t.Helper()
	base := map[string]string{"notify.retry_wait_seconds": "1", "notify.retries": "0"}
	for k, v := range kv {
		base[k] = v
	}
	v, err := config.Load("", func(string) string { return "" }, base)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// fakeSender records what it is asked to send and fails on demand.
type fakeSender struct {
	mu       sync.Mutex
	sent     []sent
	failures map[string]int // address -> number of attempts that fail
	invalid  map[string]error
}

type sent struct{ url, title, body string }

func (f *fakeSender) Validate(u string) error { return f.invalid[u] }
func (f *fakeSender) Schemes() []string       { return []string{"ntfy", "smtp", "telegram"} }
func (f *fakeSender) Send(_ context.Context, u, title, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failures[u] > 0 {
		f.failures[u]--
		return errors.New(`Post "https://api.telegram.org/bot` + "123456:SECRETTOKEN" + `/sendMessage": connection refused`)
	}
	f.sent = append(f.sent, sent{u, title, body})
	return nil
}
func (f *fakeSender) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }

type fixture struct {
	t   *testing.T
	st  *store.Store
	fs  *fakeSender
	svc *Service
}

func newFixture(t *testing.T, kv map[string]string) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c, err := LoadOrCreateKey("secret.key", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fs := &fakeSender{failures: map[string]int{}, invalid: map[string]error{}}
	return &fixture{t: t, st: st, fs: fs, svc: New(st, fs, c, values(t, kv), time.Now)}
}

func str(s string) *string { return &s }
func yes(b bool) *bool     { return &b }

func (f *fixture) channel(name, url string) store.Channel {
	f.t.Helper()
	v, err := f.svc.Save(context.Background(), 0, ChannelInput{Name: str(name), URL: str(url)})
	if err != nil {
		f.t.Fatal(err)
	}
	return v.Channel
}

var raised = store.AlertEvent{At: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC), Kind: store.EventRaised, RuleName: "Host is down", TargetName: "Core / router", Message: `Loss on "Core / router" is 100 %.`}

func TestCipherSealsAndOpensAndNeverRepeats(t *testing.T) {
	c, err := LoadOrCreateKey("secret.key", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := c.Seal("ntfy://ntfy.sh/topic")
	b, _ := c.Seal("ntfy://ntfy.sh/topic")
	if a == b || strings.Contains(a, "ntfy") {
		t.Errorf("sealed text %q must differ per call and hide the content", a)
	}
	if got, err := c.Open(a); err != nil || got != "ntfy://ntfy.sh/topic" {
		t.Errorf("Open = %q, %v", got, err)
	}
	if _, err := c.Open("not base64 !"); err == nil {
		t.Error("damaged text must be refused")
	}
}

func TestKeyFileIsCreatedOnceAndReused(t *testing.T) {
	dir := t.TempDir()
	c1, err := LoadOrCreateKey("my.key", dir)
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := c1.Seal("secret")
	c2, err := LoadOrCreateKey("my.key", dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c2.Open(sealed); err != nil || got != "secret" {
		t.Errorf("a second load must read the same key: %q, %v", got, err)
	}
	other, _ := LoadOrCreateKey("other.key", dir)
	if _, err := other.Open(sealed); err == nil {
		t.Error("another key must not open the text, and the message must say so")
	}
}

func TestDamagedKeyFileIsExplained(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadOrCreateKey("k", dir); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(dir, "k"), "zz"); err != nil {
		t.Fatal(err)
	}
	_, err := LoadOrCreateKey("k", dir)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "key_file_damaged" || ae.Hint == "" {
		t.Errorf("err = %v, want key_file_damaged with a hint", err)
	}
}

func TestSavedAddressIsSealedAndHiddenInTheView(t *testing.T) {
	f := newFixture(t, nil)
	ch := f.channel("Phone", "ntfy://ntfy.sh/very-secret-topic")
	raw, _ := f.st.GetChannel(context.Background(), ch.ID)
	if strings.Contains(raw.URLSealed, "very-secret") || raw.Scheme != "ntfy" {
		t.Errorf("stored %+v: the address must be sealed and the scheme readable", raw)
	}
	views, _ := f.svc.List(context.Background())
	if len(views) != 1 || views[0].Address != "ntfy://…" {
		t.Errorf("views = %+v", views)
	}
}

func TestSaveExplainsWhatIsWrongWithoutRepeatingSecrets(t *testing.T) {
	f := newFixture(t, nil)
	f.fs.invalid["telegram://123456:SECRETTOKEN@telegram"] = errors.New("missing chats for 123456:SECRETTOKEN")
	cases := []struct{ url, code, mention, not string }{
		{"just text", "channel_address_invalid", "service", ""},
		{"gopher://x/y", "channel_service_unknown", "ntfy, smtp, telegram", ""},
		{"telegram://123456:SECRETTOKEN@telegram", "channel_address_invalid", "chats", "SECRETTOKEN"},
	}
	for _, c := range cases {
		_, err := f.svc.Save(context.Background(), 0, ChannelInput{URL: str(c.url)})
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != c.code {
			t.Errorf("%q: err = %v, want code %s", c.url, err, c.code)
			continue
		}
		text := ae.Message + " " + ae.Hint
		if !strings.Contains(text, c.mention) || (c.not != "" && strings.Contains(text, c.not)) || ae.Hint == "" {
			t.Errorf("%q: message %q must mention %q, hide %q and give a hint", c.url, text, c.mention, c.not)
		}
	}
	if _, err := f.svc.Save(context.Background(), 0, ChannelInput{Name: str("x")}); err == nil {
		t.Error("a new channel without address must be refused")
	}
}

func TestChangingNameOrSwitchLeavesTheAddress(t *testing.T) {
	f := newFixture(t, nil)
	ch := f.channel("Phone", "ntfy://ntfy.sh/topic")
	if _, err := f.svc.Save(context.Background(), ch.ID, ChannelInput{Name: str("Mobile"), Enabled: yes(false)}); err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.GetChannel(context.Background(), ch.ID)
	if got.Name != "Mobile" || got.Enabled || got.URLSealed != ch.URLSealed {
		t.Errorf("got %+v, want new name, off, same sealed address", got)
	}
}

func TestAlarmGoesToEveryEnabledChannelWithTitleAndBody(t *testing.T) {
	f := newFixture(t, nil)
	f.channel("A", "ntfy://ntfy.sh/a")
	off := f.channel("B", "ntfy://ntfy.sh/b")
	f.svc.Save(context.Background(), off.ID, ChannelInput{Enabled: yes(false)})
	f.svc.deliver(context.Background(), raised)
	if f.fs.count() != 1 {
		t.Fatalf("sent %d, want 1 (the disabled channel gets nothing)", f.fs.count())
	}
	m := f.fs.sent[0]
	if m.url != "ntfy://ntfy.sh/a" || m.title != "Alarm started: Core / router" ||
		!strings.Contains(m.body, "Host is down") || !strings.Contains(m.body, "2026-12-14T12:00:00Z") {
		t.Errorf("message = %+v", m)
	}
	list, _ := f.st.ListChannels(context.Background())
	if list[0].LastOK == nil || !*list[0].LastOK || list[0].LastAt == nil {
		t.Errorf("the result of the delivery must be recorded: %+v", list[0])
	}
}

func TestEndedAlarmsRespectTheChannelSwitch(t *testing.T) {
	f := newFixture(t, nil)
	f.channel("Both", "ntfy://ntfy.sh/both")
	quiet := f.channel("Only starts", "ntfy://ntfy.sh/quiet")
	f.svc.Save(context.Background(), quiet.ID, ChannelInput{SendEnded: yes(false)})
	ended := raised
	ended.Kind = store.EventCleared
	f.svc.deliver(context.Background(), ended)
	if f.fs.count() != 1 || f.fs.sent[0].url != "ntfy://ntfy.sh/both" || f.fs.sent[0].title != "Alarm ended: Core / router" {
		t.Errorf("sent = %+v", f.fs.sent)
	}
}

func TestRetriesFollowTheSettingAndFailureIsRecordedWithoutSecrets(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.retries": "2", "notify.retry_wait_seconds": "1"})
	f.channel("Bot", "telegram://123456:SECRETTOKEN@telegram?chats=1")
	f.fs.failures["telegram://123456:SECRETTOKEN@telegram?chats=1"] = 2
	start := time.Now()
	f.svc.deliver(context.Background(), raised)
	if f.fs.count() != 1 {
		t.Fatalf("two failures and 2 retries must end in a delivery, sent %d", f.fs.count())
	}
	if time.Since(start) < time.Second {
		t.Error("the wait between tries must apply")
	}

	g := newFixture(t, nil) // retries 0: one attempt, then the failure is recorded
	g.channel("Bot", "telegram://123456:SECRETTOKEN@telegram?chats=1")
	g.fs.failures["telegram://123456:SECRETTOKEN@telegram?chats=1"] = 5
	g.svc.deliver(context.Background(), raised)
	list, _ := g.st.ListChannels(context.Background())
	if list[0].LastOK == nil || *list[0].LastOK {
		t.Fatalf("the failure must be recorded: %+v", list[0])
	}
	if strings.Contains(list[0].LastError, "SECRETTOKEN") || !strings.Contains(list[0].LastError, "telegram") || !strings.Contains(list[0].LastError, "connection refused") {
		t.Errorf("last error = %q, want the service and the cause but no secret", list[0].LastError)
	}
}

func TestMailTestCarriesTheSpamHint(t *testing.T) {
	f := newFixture(t, nil)
	res, err := f.svc.Test(context.Background(), 0, "smtp://user:pw@mail.example.org:587/?from=a@example.org&to=b@example.org")
	if err != nil || !res.OK || !strings.Contains(strings.ToLower(res.Hint), "spam") {
		t.Errorf("mail test = %+v, %v; the result must tell to check the spam folder", res, err)
	}
	res, _ = f.svc.Test(context.Background(), 0, "ntfy://ntfy.sh/topic")
	if !res.OK || res.Hint != "" {
		t.Errorf("a push test needs no spam hint: %+v", res)
	}
}

func TestTestReportsAFailureInPlainWords(t *testing.T) {
	f := newFixture(t, nil)
	f.fs.failures["telegram://123456:SECRETTOKEN@telegram?chats=1"] = 1
	res, err := f.svc.Test(context.Background(), 0, "telegram://123456:SECRETTOKEN@telegram?chats=1")
	if err != nil || res.OK || strings.Contains(res.Message, "SECRETTOKEN") || res.Hint == "" {
		t.Errorf("res = %+v, err = %v", res, err)
	}
}

func TestTestOfASavedChannelUsesTheStoredAddressAndRecordsTheResult(t *testing.T) {
	f := newFixture(t, nil)
	ch := f.channel("Phone", "ntfy://ntfy.sh/topic")
	if res, err := f.svc.Test(context.Background(), ch.ID, ""); err != nil || !res.OK {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if f.fs.sent[0].url != "ntfy://ntfy.sh/topic" {
		t.Errorf("sent to %q", f.fs.sent[0].url)
	}
	if _, err := f.svc.Test(context.Background(), 999, ""); err == nil {
		t.Error("an unknown channel must be reported")
	}
}

func TestFullQueueDropsTheNewestWithoutBlocking(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.queue_size": "10"})
	done := make(chan struct{})
	go func() {
		for i := 0; i < 25; i++ {
			f.svc.Event(raised)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Event blocked on a full queue")
	}
	if len(f.svc.queue) != 10 {
		t.Errorf("queue holds %d, want 10 (the setting)", len(f.svc.queue))
	}
}

func TestRunDeliversQueuedEventsUntilStopped(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "0"})
	f.channel("A", "ntfy://ntfy.sh/a")
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { f.svc.Run(ctx); close(stopped) }()
	f.svc.Event(raised)
	deadline := time.Now().Add(3 * time.Second)
	for f.fs.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-stopped
	if f.fs.count() != 1 {
		t.Errorf("sent %d, want 1", f.fs.count())
	}
}

func TestRedactAndFailure(t *testing.T) {
	raw := "telegram://123456:SECRETTOKEN@telegram?chats=987654321&parse=md"
	got := Redact("Post https://api.telegram.org/bot123456:SECRETTOKEN/send chat=987654321 port 587 md", raw)
	if strings.Contains(got, "SECRETTOKEN") || strings.Contains(got, "987654321") || !strings.Contains(got, "587") || !strings.Contains(got, " md") {
		t.Errorf("Redact = %q: secrets must go, short harmless words stay", got)
	}
	if msg := Failure("generic+https://hook.example.org/abcdefgh", errors.New("status 500 from /abcdefgh.")); strings.Contains(msg, "abcdefgh") || !strings.HasPrefix(msg, "The message could not be delivered to generic:") {
		t.Errorf("Failure = %q", msg)
	}
}

func TestSchemeOfAndDescribe(t *testing.T) {
	for in, want := range map[string]string{"ntfy://x": "ntfy", "Generic+HTTPS://h/p": "generic", "nope": "", "://x": ""} {
		if got := SchemeOf(in); got != want {
			t.Errorf("SchemeOf(%q) = %q, want %q", in, got, want)
		}
	}
	if Describe("telegram://tok@telegram") != "telegram://…" || Describe("x") != "" {
		t.Error("Describe must show the service only")
	}
}

func TestShoutrrrAcceptsKnownAddressesAndRefusesIncompleteOnes(t *testing.T) {
	s := Shoutrrr{}
	for _, ok := range []string{"ntfy://ntfy.sh/my-topic", "mattermost://mm.example.org/tokentokentokentoken"} {
		if err := s.Validate(ok); err != nil {
			t.Errorf("Validate(%q) = %v, want nil", ok, err)
		}
	}
	if err := s.Validate("telegram://telegram"); err == nil {
		t.Error("a telegram address without token and chats must be refused")
	}
	have := strings.Join(s.Schemes(), " ")
	for _, want := range []string{"ntfy", "telegram", "mattermost", "smtp", "generic"} {
		if !strings.Contains(have, want) {
			t.Errorf("the supported services %q miss %s", have, want)
		}
	}
}

// run starts the delivery loop and returns a function that stops it.
func (f *fixture) run() func() {
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { f.svc.Run(ctx); close(stopped) }()
	return func() { cancel(); <-stopped }
}

func (f *fixture) waitSent(n int) {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for f.fs.count() < n && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if f.fs.count() != n {
		f.t.Fatalf("sent %d messages, want %d: %+v", f.fs.count(), n, f.fs.sent)
	}
}

func alarm(kind string, i int) store.AlertEvent {
	return store.AlertEvent{At: time.Date(2026, 12, 14, 12, 0, i, 0, time.UTC), Kind: kind, RuleName: "Host is down", TargetName: "Branch / host-" + strings.Repeat("x", i%3) + string(rune('a'+i%26)), Message: "m"}
}

func TestManyAlarmsBecomeOneSummary(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "1"})
	f.channel("A", "ntfy://ntfy.sh/a")
	defer f.run()()
	for i := 0; i < 12; i++ {
		f.svc.Event(alarm(store.EventRaised, i))
	}
	f.waitSent(1)
	time.Sleep(300 * time.Millisecond)
	if f.fs.count() != 1 {
		t.Fatalf("the twelve alarms must produce one message, got %d", f.fs.count())
	}
	m := f.fs.sent[0]
	if m.title != "12 alarms started" || !strings.Contains(m.body, "12 alarms started at about the same time.") ||
		!strings.Contains(m.body, "... and 2 more.") || strings.Count(m.body, "\n- ") != 10 {
		t.Errorf("summary = %q / %q", m.title, m.body)
	}
	if !strings.Contains(m.body, "Time: 2026-12-14T12:00:00Z to 2026-12-14T12:00:11Z") {
		t.Errorf("the body must name the time span: %q", m.body)
	}
}

func TestFewAlarmsStayIndividualAfterTheWindow(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "1"})
	f.channel("A", "ntfy://ntfy.sh/a")
	defer f.run()()
	for i := 0; i < 3; i++ {
		f.svc.Event(alarm(store.EventRaised, i))
	}
	time.Sleep(300 * time.Millisecond)
	if f.fs.count() != 0 {
		t.Fatal("the alarms must wait for the end of the window")
	}
	f.waitSent(3)
	for _, m := range f.fs.sent {
		if !strings.HasPrefix(m.title, "Alarm started: ") {
			t.Errorf("title = %q", m.title)
		}
	}
}

func TestGroupingFollowsTheSettings(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "1", "notify.group_threshold": "1", "notify.group_list_max": "2"})
	f.channel("A", "ntfy://ntfy.sh/a")
	defer f.run()()
	f.svc.Event(alarm(store.EventRaised, 0))
	f.svc.Event(alarm(store.EventRaised, 1))
	f.svc.Event(alarm(store.EventRaised, 2))
	f.waitSent(1)
	if m := f.fs.sent[0]; m.title != "3 alarms started" || strings.Count(m.body, "\n- ") != 2 || !strings.Contains(m.body, "... and 1 more.") {
		t.Errorf("summary = %q / %q", m.title, m.body)
	}
}

func TestStartedAndEndedAlarmsGetTheirOwnSummary(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_window_seconds": "1"})
	f.channel("All", "ntfy://ntfy.sh/all")
	quiet, err := f.svc.Save(context.Background(), 0, ChannelInput{Name: str("Quiet"), URL: str("ntfy://ntfy.sh/quiet"), SendEnded: yes(false)})
	if err != nil {
		t.Fatal(err)
	}
	_ = quiet
	defer f.run()()
	for i := 0; i < 5; i++ {
		f.svc.Event(alarm(store.EventRaised, i))
	}
	for i := 0; i < 4; i++ {
		f.svc.Event(alarm(store.EventCleared, i))
	}
	f.waitSent(3) // All: started and ended summary, Quiet: started summary only
	time.Sleep(300 * time.Millisecond)
	if f.fs.count() != 3 {
		t.Fatalf("sent %d, want 3", f.fs.count())
	}
	titles := map[string]int{}
	for _, m := range f.fs.sent {
		titles[m.url+" "+m.title]++
	}
	for _, want := range []string{"ntfy://ntfy.sh/all 5 alarms started", "ntfy://ntfy.sh/all 4 alarms ended", "ntfy://ntfy.sh/quiet 5 alarms started"} {
		if titles[want] != 1 {
			t.Errorf("missing %q in %v", want, titles)
		}
	}
}

func TestSummaryBodyCountsWhatItDoesNotName(t *testing.T) {
	group := []store.AlertEvent{alarm(store.EventCleared, 0), alarm(store.EventCleared, 0), alarm(store.EventCleared, 0)}
	body := SummaryBody(group, 1)
	if !strings.Contains(body, "3 alarms ended at about the same time.") || !strings.Contains(body, "... and 2 more.") || strings.Contains(body, " to ") {
		t.Errorf("body = %q", body)
	}
}

// fakePaths records what the service asks for and answers with fixed texts per alarm number.
type fakePaths struct {
	mu    sync.Mutex
	texts map[int64]string
	asked []int64
	waits []time.Duration
}

func (p *fakePaths) Summary(_ context.Context, eventID int64, wait time.Duration) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, eventID)
	p.waits = append(p.waits, wait)
	return p.texts[eventID]
}

func (p *fakePaths) askedCount() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.asked) }

func TestRaisedAlarmCarriesThePath(t *testing.T) {
	f := newFixture(t, map[string]string{"trace.notification_wait_seconds": "3"})
	f.channel("A", "ntfy://ntfy.sh/a")
	p := &fakePaths{texts: map[int64]string{42: "Path to 10.0.0.1: 3 hops, no problem on the way."}}
	f.svc.SetPaths(p)
	ev := raised
	ev.ID = 42
	f.svc.deliver(context.Background(), ev)
	if f.fs.count() != 1 {
		t.Fatalf("sent %d, want 1", f.fs.count())
	}
	if want := Body(ev) + "\nPath to 10.0.0.1: 3 hops, no problem on the way."; f.fs.sent[0].body != want {
		t.Errorf("body = %q, want %q", f.fs.sent[0].body, want)
	}
	if len(p.asked) != 1 || p.asked[0] != 42 || p.waits[0] != 3*time.Second {
		t.Errorf("the service asks for alarm 42 and waits as long as the setting says: %v %v", p.asked, p.waits)
	}
}

func TestWaitFollowsTheSettingAlsoWhenZero(t *testing.T) {
	f := newFixture(t, map[string]string{"trace.notification_wait_seconds": "0"})
	f.channel("A", "ntfy://ntfy.sh/a")
	p := &fakePaths{texts: map[int64]string{}}
	f.svc.SetPaths(p)
	ev := raised
	ev.ID = 7
	f.svc.deliver(context.Background(), ev)
	if len(p.waits) != 1 || p.waits[0] != 0 {
		t.Fatalf("a wait of 0 seconds is passed on as 0: %v", p.waits)
	}
}

func TestEmptyPathChangesNothing(t *testing.T) {
	f := newFixture(t, nil)
	f.channel("A", "ntfy://ntfy.sh/a")
	f.svc.SetPaths(&fakePaths{texts: map[int64]string{}})
	ev := raised
	ev.ID = 5
	f.svc.deliver(context.Background(), ev)
	if f.fs.sent[0].body != Body(ev) {
		t.Errorf("without a path the message stays as it was: %q", f.fs.sent[0].body)
	}
}

func TestEndedAlarmHasNoPath(t *testing.T) {
	f := newFixture(t, nil)
	f.channel("A", "ntfy://ntfy.sh/a")
	p := &fakePaths{texts: map[int64]string{9: "Path to x: y"}}
	f.svc.SetPaths(p)
	ended := raised
	ended.Kind, ended.ID = store.EventCleared, 9
	f.svc.deliver(context.Background(), ended)
	if p.askedCount() != 0 || f.fs.sent[0].body != Body(ended) {
		t.Errorf("an alarm that ends is announced without a path: asked %d, body %q", p.askedCount(), f.fs.sent[0].body)
	}
}

func TestGroupedSummaryHasNoPath(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_threshold": "3"})
	f.channel("A", "ntfy://ntfy.sh/a")
	p := &fakePaths{texts: map[int64]string{}}
	for i := 0; i < 10; i++ {
		p.texts[int64(i+1)] = "Path to somewhere"
	}
	f.svc.SetPaths(p)
	var batch []store.AlertEvent
	for i := 0; i < 5; i++ {
		ev := alarm(store.EventRaised, i)
		ev.ID = int64(i + 1)
		batch = append(batch, ev)
	}
	f.svc.deliverBatch(context.Background(), batch)
	if f.fs.count() != 1 || p.askedCount() != 0 || strings.Contains(f.fs.sent[0].body, "Path to") {
		t.Errorf("five alarms over the threshold of three become one summary without paths: sent %d, asked %d, %q", f.fs.count(), p.askedCount(), f.fs.sent[0].body)
	}
}

func TestIndividualAlarmsOfABatchEachGetTheirPath(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_threshold": "3"})
	f.channel("A", "ntfy://ntfy.sh/a")
	p := &fakePaths{texts: map[int64]string{1: "Path to one", 2: "Path to two"}}
	f.svc.SetPaths(p)
	a, b := alarm(store.EventRaised, 0), alarm(store.EventRaised, 1)
	a.ID, b.ID = 1, 2
	f.svc.deliverBatch(context.Background(), []store.AlertEvent{a, b})
	if f.fs.count() != 2 || !strings.HasSuffix(f.fs.sent[0].body, "\nPath to one") || !strings.HasSuffix(f.fs.sent[1].body, "\nPath to two") {
		t.Errorf("each alarm carries its own path: %+v", f.fs.sent)
	}
}

func TestNoPathSourceMeansNoPath(t *testing.T) {
	f := newFixture(t, nil)
	f.channel("A", "ntfy://ntfy.sh/a")
	f.svc.deliver(context.Background(), raised)
	if f.fs.sent[0].body != Body(raised) {
		t.Errorf("body = %q", f.fs.sent[0].body)
	}
}

// slowPaths stands for traces that are not ready: every question waits for the whole time it may wait.
type slowPaths struct {
	mu    sync.Mutex
	waits []time.Duration
}

func (p *slowPaths) Summary(ctx context.Context, _ int64, wait time.Duration) string {
	p.mu.Lock()
	p.waits = append(p.waits, wait)
	p.mu.Unlock()
	select {
	case <-time.After(wait):
	case <-ctx.Done():
	}
	return ""
}

func TestAWholeBatchWaitsOnlyOnceForTheTraces(t *testing.T) {
	f := newFixture(t, map[string]string{"notify.group_threshold": "5", "trace.notification_wait_seconds": "1"})
	f.channel("A", "ntfy://ntfy.sh/a")
	p := &slowPaths{}
	f.svc.SetPaths(p)
	var batch []store.AlertEvent
	for i := 0; i < 4; i++ {
		ev := alarm(store.EventRaised, i)
		ev.ID = int64(i + 1)
		batch = append(batch, ev)
	}
	start := time.Now()
	f.svc.deliverBatch(context.Background(), batch)
	if took := time.Since(start); took > 1800*time.Millisecond {
		t.Errorf("four alarms with slow traces took %v; the batch may wait for the traces once (trace.notification_wait_seconds = 1)", took)
	}
	if f.fs.count() != 4 {
		t.Errorf("every alarm is still announced: sent %d", f.fs.count())
	}
}
