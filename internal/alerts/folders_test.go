package alerts

import (
	"context"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/store"
)

func TestInheritedRowRaisesAnAlarmOnItsHost(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	folder := f.folder(0, "Customers")
	host, err := f.st.CreateTarget(ctx, store.Target{ParentID: folder.ID, Kind: store.KindHost, Name: "shop", Address: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := f.st.CreateCheck(ctx, store.Check{TargetID: folder.ID, Kind: "icmp", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	var row store.Check
	all, _ := f.st.ListChecks(ctx)
	for _, c := range all {
		if c.SourceID == tpl.ID && c.TargetID == host.ID {
			row = c
		}
	}
	var heard []store.AlertEvent
	f.e.SetSink(func(ev store.AlertEvent) { heard = append(heard, ev) })
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lostAll(tpl.ID))
	f.observe(lostAll(row.ID))
	if len(heard) != 1 || heard[0].CheckID != row.ID || !strings.HasSuffix(heard[0].TargetName, "shop") {
		t.Errorf("heard = %+v, want one alarm of the row on the host shop and none of the folder", heard)
	}
}

func TestHostSelectionNamesThePathsOfAnAlarm(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	host, c := f.host(0, "router")
	b, err := f.st.CreatePath(ctx, store.Path{Name: "Uplink B", Kind: store.PathServer})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.SetTargetSelection(ctx, host.ID, &store.PathSelection{Paths: []int64{store.ServerPathID, b.ID}}); err != nil {
		t.Fatal(err)
	}
	var heard []store.AlertEvent
	f.e.SetSink(func(ev store.AlertEvent) { heard = append(heard, ev) })
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lostAll(c.ID))
	if len(heard) != 1 || heard[0].TargetName != "router via Server" || heard[0].PathCount != 2 {
		t.Errorf("heard = %+v, want the server row named via Server out of two paths", heard)
	}
}
