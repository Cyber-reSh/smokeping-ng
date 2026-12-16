package alerts

import (
	"context"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/store"
)

// paths gives the check two paths besides the server and returns the row of the path Uplink B.
func (f *fixture) twoPaths(c store.Check) store.Check {
	f.t.Helper()
	ctx := context.Background()
	b, err := f.st.CreatePath(ctx, store.Path{Name: "Uplink B", Kind: store.PathServer, SourceAddress: "192.0.2.7"})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.st.SetCheckSelection(ctx, c.ID, store.PathSelection{Paths: []int64{store.ServerPathID, b.ID}}); err != nil {
		f.t.Fatal(err)
	}
	all, _ := f.st.ListChecks(ctx)
	for _, row := range all {
		if row.ParentID == c.ID {
			return row
		}
	}
	f.t.Fatal("no path row")
	return store.Check{}
}

func TestPathRowAlarmNamesThePath(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	row := f.twoPaths(c)
	var heard []store.AlertEvent
	f.e.SetSink(func(ev store.AlertEvent) { heard = append(heard, ev) })
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lostAll(row.ID))
	f.observe(lostAll(c.ID))
	if len(heard) != 2 {
		t.Fatalf("heard = %+v, want one alarm per path", heard)
	}
	want := `Loss on "router via Uplink B" is 100 % and stayed above 20 % for 1 round in a row.`
	if heard[0].Message != want || heard[0].TargetName != "router via Uplink B" {
		t.Errorf("path row = %q / %q, want %q", heard[0].TargetName, heard[0].Message, want)
	}
	if heard[0].CheckID != row.ID || heard[0].PathName != "Uplink B" || heard[0].PathGroup != c.ID || heard[0].PathCount != 2 {
		t.Errorf("path fields = %+v", heard[0])
	}
	if heard[1].TargetName != "router via Server" || heard[1].PathName != "Server" || heard[1].PathGroup != c.ID {
		t.Errorf("server row = %+v, want it named via Server", heard[1])
	}
}

func TestSinglePathAlarmKeepsTodaysText(t *testing.T) {
	f := newFixture(t)
	_, c := f.host(0, "router")
	var heard []store.AlertEvent
	f.e.SetSink(func(ev store.AlertEvent) { heard = append(heard, ev) })
	f.rule(store.AlertRule{Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 1, ClearBelow: 5, ClearRounds: 1})
	f.observe(lostAll(c.ID))
	if len(heard) != 1 || heard[0].TargetName != "router" || heard[0].PathGroup != 0 || heard[0].CheckID != c.ID {
		t.Errorf("heard = %+v, want today's name and no path group", heard)
	}
}
