package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/store"
	"github.com/brightcolor/smokeping-ng/internal/trace"
)

func useFakeTracer(t *testing.T, f *trace.Fake) {
	t.Helper()
	old := newTracer
	newTracer = func() trace.Tracer { return f }
	t.Cleanup(func() { newTracer = old })
}

func samplePath() trace.Result {
	return trace.Result{Address: "192.0.2.10", Reached: true, Hops: []trace.Hop{
		{TTL: 1, Address: "10.0.0.1", Name: "gw.example", Sent: 3, Received: 3, MinMs: 1.1, AvgMs: 1.2, MaxMs: 1.4},
		{TTL: 2, Sent: 3, Received: 0, LossPercent: 100},
		{TTL: 3, Address: "192.0.2.10", Sent: 3, Received: 3, MinMs: 40.5, AvgMs: 41, MaxMs: 42},
	}}
}

func TestTraceCommandPrintsTheHopsAndTheSummary(t *testing.T) {
	t.Setenv("SPNG_TRACE_MAX_HOPS", "7")
	t.Setenv("SPNG_TRACE_PROBES_PER_HOP", "2")
	fake := &trace.Fake{Result: samplePath()}
	useFakeTracer(t, fake)
	var out bytes.Buffer
	if code := run(context.Background(), []string{"trace", "192.0.2.10"}, &out); code != 0 {
		t.Fatalf("exit code = %d, output %q", code, out.String())
	}
	text := out.String()
	for _, want := range []string{"gw.example (10.0.0.1)", "1.1 / 1.2 / 1.4 ms", "no answer", "100%", "192.0.2.10", "Path to 192.0.2.10: 3 hops"} {
		if !strings.Contains(text, want) {
			t.Errorf("the output lacks %q:\n%s", want, text)
		}
	}
	if o := fake.LastOptions(); fake.LastAddress() != "192.0.2.10" || o.MaxHops != 7 || o.ProbesPerHop != 2 {
		t.Errorf("the settings reach the tracer: %q %+v", fake.LastAddress(), o)
	}
}

func TestTraceCommandNeedsExactlyOneHost(t *testing.T) {
	useFakeTracer(t, &trace.Fake{})
	for _, args := range [][]string{{"trace"}, {"trace", "a", "b"}} {
		var out bytes.Buffer
		if code := run(context.Background(), args, &out); code != 2 || !strings.Contains(out.String(), "spng trace") {
			t.Errorf("%v: exit code %d, output %q; want 2 and a hint with an example", args, code, out.String())
		}
	}
}

func TestTraceCommandExplainsAMissingRight(t *testing.T) {
	useFakeTracer(t, &trace.Fake{Err: trace.ErrNoPermission})
	var out bytes.Buffer
	if code := run(context.Background(), []string{"trace", "192.0.2.10"}, &out); code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "NET_RAW") || !strings.Contains(out.String(), "setcap") {
		t.Errorf("the output must say what to do: %q", out.String())
	}
}

func TestCommandListNamesTheTraceCommand(t *testing.T) {
	var out bytes.Buffer
	run(context.Background(), []string{"bogus"}, &out)
	if !strings.Contains(out.String(), "trace") {
		t.Errorf("the command list must name trace: %q", out.String())
	}
}

type recorder struct {
	log  *[]string
	name string
}

func (r recorder) OnAlarm(store.AlertEvent) { *r.log = append(*r.log, r.name) }
func (r recorder) Event(store.AlertEvent)   { *r.log = append(*r.log, r.name) }

func TestAlarmSinkStartsTheTraceBeforeTheNotification(t *testing.T) {
	var log []string
	sink := alarmSink(recorder{&log, "trace"}, recorder{&log, "notify"})
	sink(store.AlertEvent{Kind: store.EventRaised})
	if len(log) != 2 || log[0] != "trace" || log[1] != "notify" {
		t.Fatalf("order = %v, want the trace first so the notification can wait for it", log)
	}
}
