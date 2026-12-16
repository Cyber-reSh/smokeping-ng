package trace

import (
	"context"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/store"
)

func TestAlarmTraceUsesTheSourceOfThePath(t *testing.T) {
	f := newSvcFixture(t, map[string]string{"probe.icmp.source_address": "192.0.2.50", "trace.min_interval_seconds": "600"})
	ctx := context.Background()
	tg := f.host("router", "192.0.2.1")
	c, err := f.checkOf(tg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.st.CreatePath(ctx, store.Path{Name: "Uplink B", Kind: store.PathServer, SourceAddress: "192.0.2.7"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.SetCheckSelection(ctx, c.ID, store.PathSelection{Paths: []int64{store.ServerPathID, b.ID}}); err != nil {
		t.Fatal(err)
	}
	var row store.Check
	all, _ := f.st.ListChecks(ctx)
	for _, x := range all {
		if x.ParentID == c.ID {
			row = x
		}
	}

	server := f.raised(tg)
	server.CheckID = c.ID
	f.svc.OnAlarm(server)
	f.svc.Summary(ctx, server.ID, 5*time.Second)
	if o := f.fake.LastOptions(); o.SourceAddress != "192.0.2.50" {
		t.Errorf("server trace source = %q, want the source of the ping check", o.SourceAddress)
	}

	// The pause counts per host and path: the alarm on Uplink B is traced right after the one on Server.
	viaB := f.raised(tg)
	viaB.CheckID = row.ID
	f.svc.OnAlarm(viaB)
	f.svc.Summary(ctx, viaB.ID, 5*time.Second)
	if o := f.fake.LastOptions(); o.SourceAddress != "192.0.2.7" {
		t.Errorf("path trace source = %q, want the source of the path", o.SourceAddress)
	}
	tr, ok, err := f.st.TraceForEvent(ctx, viaB.ID)
	if err != nil || !ok || tr.PathID != b.ID {
		t.Fatalf("stored trace = %+v %v %v, want the path stored", tr, ok, err)
	}
	rec, err := f.svc.Get(ctx, tr.ID)
	if err != nil || rec.Path != "Uplink B" {
		t.Errorf("record = %+v %v, want the path name", rec, err)
	}
	again := f.raised(tg)
	again.CheckID = row.ID
	f.svc.OnAlarm(again)
	if _, ok, _ := f.st.TraceForEvent(ctx, again.ID); ok || f.pendingCount() != 0 {
		t.Error("a second alarm on the same path within the pause is not traced")
	}
}
