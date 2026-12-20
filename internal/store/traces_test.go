package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func traceFixture(t *testing.T) (*Store, Target) {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	host, err := st.CreateTarget(context.Background(), Target{Kind: KindHost, Name: "router", Address: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	return st, host
}

var traceAt = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func TestTracesAreSavedAndRead(t *testing.T) {
	st, host := traceFixture(t)
	ctx := context.Background()
	id, err := st.SaveTrace(ctx, Trace{TargetID: host.ID, AlertEventID: 7, At: traceAt, Source: "alarm", Address: "192.0.2.1", Status: "done", Reached: true, Hops: []byte(`[{"ttl":1}]`)})
	if err != nil || id == 0 {
		t.Fatalf("save: %d %v", id, err)
	}
	got, err := st.GetTrace(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != id || got.TargetID != host.ID || got.AlertEventID != 7 || !got.At.Equal(traceAt) || got.Source != "alarm" ||
		got.Address != "192.0.2.1" || got.Status != "done" || !got.Reached || string(got.Hops) != `[{"ttl":1}]` || got.Error != "" {
		t.Fatalf("read back %+v", got)
	}
}

func TestTraceNotFoundIsReadable(t *testing.T) {
	st, _ := traceFixture(t)
	_, err := st.GetTrace(context.Background(), 99)
	if !errors.Is(err, ErrTraceNotFound) || !strings.Contains(err.Error(), "99") {
		t.Fatalf("want trace_not_found naming the number, got %v", err)
	}
}

func TestListTracesNewestFirstPerTarget(t *testing.T) {
	st, host := traceFixture(t)
	ctx := context.Background()
	other, _ := st.CreateTarget(ctx, Target{Kind: KindHost, Name: "other", Address: "192.0.2.2"})
	for i, tg := range []int64{host.ID, host.ID, other.ID, host.ID} {
		if _, err := st.SaveTrace(ctx, Trace{TargetID: tg, At: traceAt.Add(time.Duration(i) * time.Minute), Source: "manual", Address: "a", Status: "done", Hops: []byte("[]")}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := st.ListTraces(ctx, host.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || !list[0].At.Equal(traceAt.Add(3*time.Minute)) || !list[1].At.Equal(traceAt.Add(time.Minute)) {
		t.Fatalf("want the two newest traces of the host, newest first, got %+v", list)
	}
	all, _ := st.ListTraces(ctx, host.ID, 10)
	if len(all) != 3 {
		t.Fatalf("the host has 3 traces, got %d", len(all))
	}
}

func TestTraceForEventAndIDsForEvents(t *testing.T) {
	st, host := traceFixture(t)
	ctx := context.Background()
	a, _ := st.SaveTrace(ctx, Trace{TargetID: host.ID, AlertEventID: 11, At: traceAt, Source: "alarm", Address: "a", Status: "done", Hops: []byte("[]")})
	b, _ := st.SaveTrace(ctx, Trace{TargetID: host.ID, AlertEventID: 12, At: traceAt, Source: "alarm", Address: "a", Status: "failed", Error: "no right", Hops: []byte("[]")})
	if _, err := st.SaveTrace(ctx, Trace{TargetID: host.ID, At: traceAt, Source: "manual", Address: "a", Status: "done", Hops: []byte("[]")}); err != nil {
		t.Fatal(err)
	}
	tr, ok, err := st.TraceForEvent(ctx, 12)
	if err != nil || !ok || tr.ID != b || tr.Error != "no right" {
		t.Fatalf("trace of event 12: %+v %v %v", tr, ok, err)
	}
	if _, ok, _ := st.TraceForEvent(ctx, 99); ok {
		t.Error("an event without a trace reports ok=false")
	}
	if _, ok, _ := st.TraceForEvent(ctx, 0); ok {
		t.Error("event 0 stands for no event and never matches the manual traces")
	}
	ids, err := st.TraceIDsForEvents(ctx, []int64{11, 12, 13})
	if err != nil || len(ids) != 2 || ids[11] != a || ids[12] != b {
		t.Fatalf("ids: %v %v", ids, err)
	}
	if ids, err := st.TraceIDsForEvents(ctx, nil); err != nil || len(ids) != 0 {
		t.Fatalf("no events, no ids: %v %v", ids, err)
	}
}

func TestPruneTracesAndDeletedTargets(t *testing.T) {
	st, host := traceFixture(t)
	ctx := context.Background()
	old, _ := st.SaveTrace(ctx, Trace{TargetID: host.ID, At: traceAt.Add(-48 * time.Hour), Source: "manual", Address: "a", Status: "done", Hops: []byte("[]")})
	fresh, _ := st.SaveTrace(ctx, Trace{TargetID: host.ID, At: traceAt, Source: "manual", Address: "a", Status: "done", Hops: []byte("[]")})
	n, err := st.PruneTraces(ctx, traceAt.Add(-24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("prune: %d %v", n, err)
	}
	if _, err := st.GetTrace(ctx, old); err == nil {
		t.Error("the old trace must be gone")
	}
	if _, err := st.GetTrace(ctx, fresh); err != nil {
		t.Errorf("the fresh trace stays: %v", err)
	}
	if err := st.DeleteTarget(ctx, host.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetTrace(ctx, fresh); err != nil {
		t.Errorf("the traces of a host in the trash are kept: %v", err)
	}
	if err := st.PurgeTarget(ctx, host.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetTrace(ctx, fresh); err == nil {
		t.Error("deleting the target for good deletes its traces")
	}
}

func TestSavingATraceForAMissingTargetFails(t *testing.T) {
	st, _ := traceFixture(t)
	if _, err := st.SaveTrace(context.Background(), Trace{TargetID: 999, At: traceAt, Source: "manual", Address: "a", Status: "done", Hops: []byte("[]")}); err == nil {
		t.Fatal("a trace needs an existing target")
	}
}

func TestAlertFunctionsReturnTheEventID(t *testing.T) {
	st, host := traceFixture(t)
	ctx := context.Background()
	chk, err := st.CreateCheck(ctx, Check{TargetID: host.ID, Kind: "icmp", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateAlertRule(ctx, AlertRule{Name: "Loss", Metric: MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 3, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	ev := AlertEvent{At: traceAt, Kind: EventRaised, RuleID: rule.ID, RuleName: "Loss", TargetID: host.ID, TargetName: "router", Value: 50, Message: "m"}
	raised, err := st.RaiseAlert(ctx, AlertState{RuleID: rule.ID, CheckID: chk.ID, Since: traceAt, Value: 50, Message: "m"}, ev)
	if err != nil || raised == 0 {
		t.Fatalf("raise: %d %v", raised, err)
	}
	ev.Kind = EventCleared
	cleared, err := st.ClearAlert(ctx, rule.ID, chk.ID, ev)
	if err != nil || cleared <= raised {
		t.Fatalf("clear: %d %v", cleared, err)
	}
	events, _ := st.ListAlertEvents(ctx, 10)
	if len(events) != 2 || events[1].ID != raised || events[0].ID != cleared {
		t.Fatalf("history ids %+v, want %d then %d", events, raised, cleared)
	}
}

func TestListChecksForTargetReturnsOnlyThatHost(t *testing.T) {
	st, host := traceFixture(t)
	ctx := context.Background()
	other, _ := st.CreateTarget(ctx, Target{Kind: KindHost, Name: "other", Address: "192.0.2.2"})
	mine, _ := st.CreateCheck(ctx, Check{TargetID: host.ID, Kind: "icmp", Enabled: true, Settings: map[string]any{"ipVersion": "6"}})
	if _, err := st.CreateCheck(ctx, Check{TargetID: other.ID, Kind: "icmp", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	got, err := st.ListChecksForTarget(ctx, host.ID)
	if err != nil || len(got) != 1 || got[0].ID != mine.ID || got[0].Settings["ipVersion"] != "6" {
		t.Fatalf("checks of the host: %+v %v", got, err)
	}
	if none, err := st.ListChecksForTarget(ctx, 999); err != nil || len(none) != 0 {
		t.Fatalf("a host without checks: %+v %v", none, err)
	}
}
