package alerts

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

var t0 = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

type fixture struct {
	t     *testing.T
	st    *store.Store
	e     *Engine
	clock time.Time
}

func values(t *testing.T, kv map[string]string) config.Values {
	t.Helper()
	v, err := config.Load("", func(string) string { return "" }, kv)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &fixture{t: t, st: st, clock: t0}
	f.e = New(st, values(t, nil), func() time.Time { return f.clock })
	return f
}

func (f *fixture) host(parent int64, name string) (store.Target, store.Check) {
	f.t.Helper()
	tg, err := f.st.CreateTarget(context.Background(), store.Target{ParentID: parent, Kind: store.KindHost, Name: name, Address: "192.0.2.1"})
	if err != nil {
		f.t.Fatal(err)
	}
	c, err := f.st.CreateCheck(context.Background(), store.Check{TargetID: tg.ID, Kind: "icmp", Enabled: true})
	if err != nil {
		f.t.Fatal(err)
	}
	return tg, c
}

func (f *fixture) folder(parent int64, name string) store.Target {
	f.t.Helper()
	tg, err := f.st.CreateTarget(context.Background(), store.Target{ParentID: parent, Kind: store.KindFolder, Name: name})
	if err != nil {
		f.t.Fatal(err)
	}
	return tg
}

func (f *fixture) rule(r store.AlertRule) store.AlertRule {
	f.t.Helper()
	if r.Name == "" {
		r.Name = "rule"
	}
	r.Enabled = true
	saved, err := f.st.CreateAlertRule(context.Background(), r)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.e.Reload(context.Background()); err != nil {
		f.t.Fatal(err)
	}
	return saved
}

// lossy is a round of 10 packets of which lost are lost.
func lossy(check int64, lost int) store.Round {
	rtts := make([]float64, 10-lost)
	for i := range rtts {
		rtts[i] = 20
	}
	return store.Round{CheckID: check, Sent: 10, RTTs: rtts}
}

func (f *fixture) observe(r store.Round) {
	f.clock = f.clock.Add(30 * time.Second)
	r.At = f.clock
	f.e.Observe(r)
}

func (f *fixture) events() []store.AlertEvent {
	f.t.Helper()
	ev, err := f.st.ListAlertEvents(context.Background(), 100)
	if err != nil {
		f.t.Fatal(err)
	}
	return ev
}

func (f *fixture) active() []store.AlertState {
	f.t.Helper()
	st, err := f.st.ListAlertStates(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return st
}

func TestAlarmStartsAfterTheRoundsInARowAndEndsAfterTheClearingRounds(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 25, RaiseRounds: 4, ClearBelow: 5, ClearRounds: 2})

	for i := 0; i < 3; i++ {
		f.observe(lossy(c.ID, 5)) // 50 % loss
	}
	if len(f.active()) != 0 {
		t.Fatal("3 rounds are not enough when the rule asks for 4")
	}
	f.observe(lossy(c.ID, 5))
	if got := f.active(); len(got) != 1 {
		t.Fatalf("active alarms = %d, want 1 after the 4th round", len(got))
	}
	ev := f.events()
	if len(ev) != 1 || ev[0].Kind != store.EventRaised || !strings.Contains(ev[0].Message, `"router"`) || !strings.Contains(ev[0].Message, "50 %") {
		t.Fatalf("history = %+v, want one raised entry that names the endpoint and the loss", ev)
	}

	f.observe(lossy(c.ID, 0))
	if len(f.active()) != 1 {
		t.Fatal("1 good round is not enough when the rule asks for 2")
	}
	f.observe(lossy(c.ID, 0))
	if len(f.active()) != 0 {
		t.Fatal("the alarm should have ended after 2 good rounds")
	}
	ev = f.events()
	if len(ev) != 2 || ev[0].Kind != store.EventCleared {
		t.Fatalf("history = %+v, want the cleared entry first (newest first)", ev)
	}
}

func TestRoundsBetweenTheLimitsKeepTheAlarmWithoutFlapping(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 30, RaiseRounds: 1, ClearBelow: 10, ClearRounds: 2})
	f.observe(lossy(c.ID, 5)) // 50 %: alarm
	for i := 0; i < 6; i++ {
		f.observe(lossy(c.ID, 2)) // 20 %: below the starting limit, above the ending limit
	}
	if len(f.active()) != 1 || len(f.events()) != 1 {
		t.Fatalf("active=%d events=%d, want the alarm to stay without new entries", len(f.active()), len(f.events()))
	}
}

func TestOneGoodRoundRestartsTheCountOfBadRounds(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 1})
	for _, lost := range []int{5, 5, 0, 5, 5} {
		f.observe(lossy(c.ID, lost))
	}
	if len(f.active()) != 0 {
		t.Fatal("bad rounds must follow each other without a good round between them")
	}
}

func TestMedianRuleCountsRoundsWithoutAnswerAsAboveAndNeverAsBelow(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	f.rule(store.AlertRule{Metric: store.MetricMedian, RaiseAbove: 80, RaiseRounds: 2, ClearBelow: 60, ClearRounds: 2})
	f.observe(store.Round{CheckID: c.ID, Sent: 10})
	f.observe(store.Round{CheckID: c.ID, Sent: 10})
	if len(f.active()) != 1 {
		t.Fatal("two rounds without any answer must start a median alarm")
	}
	if msg := f.active()[0].Message; !strings.Contains(msg, "no answer") {
		t.Errorf("message = %q, want it to say that nothing answered", msg)
	}
	f.observe(store.Round{CheckID: c.ID, Sent: 10}) // still no answers
	f.observe(store.Round{CheckID: c.ID, Sent: 10, RTTs: []float64{30, 40, 50}})
	if len(f.active()) != 1 {
		t.Fatal("one good round after silence must not end the alarm yet")
	}
	f.observe(store.Round{CheckID: c.ID, Sent: 10, RTTs: []float64{30, 40, 50}})
	if len(f.active()) != 0 {
		t.Fatal("two good rounds end the alarm")
	}
}

func TestMedianIsTheMiddleOfAnEvenNumberOfAnswers(t *testing.T) {
	v, ok := valueOf(store.MetricMedian, store.Round{Sent: 4, RTTs: []float64{40, 10, 20, 100}})
	if !ok || v != 30 {
		t.Errorf("median = %v (%v), want 30", v, ok)
	}
}

func TestRuleOnAFolderCoversTheHostsBelowIt(t *testing.T) {
	f := newFixture(t)
	berlin := f.folder(0, "Berlin")
	core := f.folder(berlin.ID, "Core")
	_, deep := f.host(core.ID, "deep")
	_, outside := f.host(0, "outside")
	f.rule(store.AlertRule{TargetID: berlin.ID, Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})

	f.observe(lossy(outside.ID, 9))
	if len(f.active()) != 0 {
		t.Fatal("a host outside the folder must not alarm")
	}
	f.observe(lossy(deep.ID, 9))
	if got := f.active(); len(got) != 1 || got[0].CheckID != deep.ID {
		t.Fatalf("active = %+v, want the host below the folder", got)
	}
	if ev := f.events(); !strings.Contains(ev[0].TargetName, "Berlin / Core / deep") {
		t.Errorf("target name = %q, want the full path", ev[0].TargetName)
	}
}

func TestRuleWithoutTargetCoversEveryHost(t *testing.T) {
	f := newFixture(t)
	_, a := f.host(0, "a")
	_, b := f.host(0, "b")
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lossy(a.ID, 9))
	f.observe(lossy(b.ID, 9))
	if len(f.active()) != 2 {
		t.Fatalf("active = %d, want both hosts", len(f.active()))
	}
}

func TestActiveAlarmSurvivesARestartAndEndsLater(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lossy(c.ID, 9))
	since := f.active()[0].Since

	again := New(f.st, values(t, nil), func() time.Time { return f.clock })
	if err := again.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(30 * time.Second)
	again.Observe(lossy(c.ID, 9))
	if len(f.events()) != 1 {
		t.Fatalf("events = %d, want no second start for an alarm that was already active", len(f.events()))
	}
	again.Observe(lossy(c.ID, 0))
	if len(f.active()) != 0 {
		t.Fatal("the restored alarm must end with good rounds")
	}
	if got := f.events(); len(got) != 2 || got[1].At.After(since) {
		t.Errorf("events = %+v", got)
	}
}

func TestTurningARuleOffEndsItsAlarmsWithANote(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	r := f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lossy(c.ID, 9))
	r.Enabled = false
	if err := f.st.UpdateAlertRule(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.active()) != 0 {
		t.Fatal("the alarm must end when its rule is turned off")
	}
	ev := f.events()
	if len(ev) != 2 || ev[0].Kind != store.EventCleared || !strings.Contains(ev[0].Message, "turned off") {
		t.Fatalf("events = %+v, want a cleared entry that says the rule was turned off", ev)
	}
}

func TestDeletingARuleEndsItsAlarmsAndKeepsTheHistoryReadable(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	r := f.rule(store.AlertRule{Name: "Loss rule", Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lossy(c.ID, 9))
	if err := f.st.DeleteAlertRule(context.Background(), r.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	ev := f.events()
	if len(ev) != 2 || ev[0].RuleName != "Loss rule" || !strings.Contains(ev[0].Message, "removed") {
		t.Fatalf("events = %+v, want a cleared entry that keeps the rule name and says it was removed", ev)
	}
}

func TestChangedLimitsStartCountingAgain(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	r := f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 1})
	f.observe(lossy(c.ID, 9))
	f.observe(lossy(c.ID, 9))
	r.RaiseAbove = 15
	if err := f.st.UpdateAlertRule(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.observe(lossy(c.ID, 9))
	if len(f.active()) != 0 {
		t.Fatal("after a change of the limits the earlier bad rounds must not count")
	}
}

func TestRoundWithoutPacketsIsIgnored(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 0, RaiseRounds: 1, ClearBelow: 0, ClearRounds: 1})
	f.observe(store.Round{CheckID: c.ID})
	if len(f.active()) != 0 {
		t.Fatal("a round in which nothing was sent says nothing")
	}
}

func TestMaintainDeletesOldHistoryAccordingToTheSetting(t *testing.T) {
	f := newFixture(t)
	f.e.SetValues(values(t, map[string]string{"alerts.history_days": "7"}))
	_, c := f.host(0, "router")
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lossy(c.ID, 9))
	f.e.Maintain(context.Background(), f.clock.Add(6*24*time.Hour))
	if len(f.events()) != 1 {
		t.Fatal("an entry younger than 7 days must stay")
	}
	f.e.Maintain(context.Background(), f.clock.Add(8*24*time.Hour))
	if len(f.events()) != 0 {
		t.Fatal("an entry older than 7 days must go")
	}
}

func TestValidateGivesReadableAdvice(t *testing.T) {
	vals := values(t, map[string]string{"alerts.max_rounds": "10"})
	good := store.AlertRule{Name: "x", Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 3}
	if err := Validate(good, vals); err != nil {
		t.Fatalf("a good rule was refused: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*store.AlertRule)
		want   string
	}{
		{"loss over 100", func(r *store.AlertRule) { r.RaiseAbove = 120 }, "between 0 and 100"},
		{"clear above raise", func(r *store.AlertRule) { r.ClearBelow = 30 }, "end at once and start again"},
		{"too many rounds", func(r *store.AlertRule) { r.RaiseRounds = 11 }, "alerts.max_rounds"},
		{"no rounds", func(r *store.AlertRule) { r.ClearRounds = 0 }, "from 1 to 10"},
		{"unknown metric", func(r *store.AlertRule) { r.Metric = "jitter" }, "loss or median"},
		{"median zero", func(r *store.AlertRule) { r.Metric = store.MetricMedian; r.RaiseAbove = 0; r.ClearBelow = 0 }, "milliseconds"},
	}
	for _, c := range cases {
		r := good
		c.mutate(&r)
		err := Validate(r, vals)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want a message with %q", c.name, err, c.want)
		}
	}
}

func TestSentenceDescribesTheRule(t *testing.T) {
	got := Sentence(store.AlertRule{Metric: store.MetricMedian, RaiseAbove: 100, RaiseRounds: 3, ClearBelow: 80, ClearRounds: 1})
	for _, want := range []string{"Median above 100 ms", "3 rounds in a row", "80 ms", "1 round in a row"} {
		if !strings.Contains(got, want) {
			t.Errorf("sentence %q lacks %q", got, want)
		}
	}
}

func TestSinkHearsEveryStartAndEndAfterItIsSaved(t *testing.T) {
	f := newFixture(t)
	var heard []store.AlertEvent
	f.e.SetSink(func(ev store.AlertEvent) { heard = append(heard, ev) })
	_, c := f.host(0, "router")
	r := f.rule(store.AlertRule{Name: "Loss rule", Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lossy(c.ID, 9))
	f.observe(lossy(c.ID, 0))
	if len(heard) != 2 || heard[0].Kind != store.EventRaised || heard[1].Kind != store.EventCleared || heard[0].TargetName != "router" {
		t.Fatalf("heard = %+v, want raised then cleared", heard)
	}
	f.observe(lossy(c.ID, 9)) // a third alarm that ends because its rule is deleted
	if err := f.st.DeleteAlertRule(context.Background(), r.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(heard) != 4 || heard[3].Kind != store.EventCleared || !strings.Contains(heard[3].Message, "removed") {
		t.Fatalf("heard = %+v, want the ending by removal announced as well", heard)
	}
}

func TestSinkReceivesTheNumberOfTheHistoryEntry(t *testing.T) {
	f := newFixture(t)
	var heard []store.AlertEvent
	f.e.SetSink(func(ev store.AlertEvent) { heard = append(heard, ev) })
	_, c := f.host(0, "router")
	r := f.rule(store.AlertRule{Name: "Loss rule", Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lossy(c.ID, 9))
	f.observe(lossy(c.ID, 0))
	f.observe(lossy(c.ID, 9)) // ends below when the rule is removed
	if err := f.st.DeleteAlertRule(context.Background(), r.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	history := f.events()
	if len(heard) != 4 || len(history) != 4 {
		t.Fatalf("heard %d and saved %d entries, want 4 each", len(heard), len(history))
	}
	byID := map[int64]store.AlertEvent{}
	for _, h := range history {
		byID[h.ID] = h
	}
	for _, ev := range heard {
		saved, ok := byID[ev.ID]
		if ev.ID == 0 || !ok || saved.Kind != ev.Kind || saved.Message != ev.Message {
			t.Errorf("the event handed to the sink must carry the number of its history entry: %+v", ev)
		}
	}
}

func TestMaintainersRunWithMaintain(t *testing.T) {
	f := newFixture(t)
	var calls []time.Time
	f.e.AddMaintainer(func(_ context.Context, now time.Time) { calls = append(calls, now) })
	f.e.AddMaintainer(func(context.Context, time.Time) { calls = append(calls, time.Time{}) })
	when := f.clock.Add(time.Hour)
	f.e.Maintain(context.Background(), when)
	if len(calls) != 2 || !calls[0].Equal(when) {
		t.Fatalf("both maintainers run, in order, with the time of the call: %v", calls)
	}
}
