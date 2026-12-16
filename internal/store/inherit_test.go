package store

import (
	"context"
	"testing"
)

// inherited returns the rows of host that copy the folder check source.
func inherited(t *testing.T, s *Store, host, source int64) []Check {
	t.Helper()
	all, err := s.ListChecks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []Check
	for _, c := range all {
		if c.TargetID == host && c.SourceID == source && c.ParentID == 0 {
			out = append(out, c)
		}
	}
	return out
}

// oneInherited returns the single row of host for source and fails when there is none or more.
func oneInherited(t *testing.T, s *Store, host, source int64) Check {
	t.Helper()
	rows := inherited(t, s, host, source)
	if len(rows) != 1 {
		t.Fatalf("host %d has %d rows of check %d, want one", host, len(rows), source)
	}
	return rows[0]
}

func TestFolderCheckReachesEveryHostBelow(t *testing.T) {
	s := openTemp(t)
	top := mustTarget(t, s, 0, KindFolder, "Customers", "")
	sub := mustTarget(t, s, top.ID, KindFolder, "Berlin", "")
	a := mustTarget(t, s, top.ID, KindHost, "a", "192.0.2.1")
	b := mustTarget(t, s, sub.ID, KindHost, "b", "192.0.2.2")
	outside := mustTarget(t, s, 0, KindHost, "c", "192.0.2.3")
	ping := mustCheckWith(t, s, Check{TargetID: top.ID, Kind: "icmp", Enabled: true, StepSeconds: 60, Settings: map[string]any{"count": float64(5)}})

	for _, h := range []Target{a, b} {
		row := oneInherited(t, s, h.ID, ping.ID)
		if !row.Enabled || row.Kind != "icmp" || row.StepSeconds != 60 || row.Settings["count"] != float64(5) {
			t.Errorf("row on %s = %+v, want an active copy of the folder check", h.Name, row)
		}
	}
	if rows := inherited(t, s, outside.ID, ping.ID); len(rows) != 0 {
		t.Errorf("a host outside the folder got %+v", rows)
	}
}

func TestNewHostInAFolderInherits(t *testing.T) {
	s := openTemp(t)
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	ping := mustCheck(t, s, f.ID)
	h := mustTarget(t, s, f.ID, KindHost, "late", "192.0.2.9")
	if row := oneInherited(t, s, h.ID, ping.ID); !row.Enabled {
		t.Errorf("row = %+v, want active", row)
	}
}

func TestMovingAHostSwitchesItsInheritedRows(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	f1 := mustTarget(t, s, 0, KindFolder, "F1", "")
	f2 := mustTarget(t, s, 0, KindFolder, "F2", "")
	ping := mustCheck(t, s, f1.ID)
	tcp := mustCheckWith(t, s, Check{TargetID: f2.ID, Kind: "tcp", Enabled: true, Settings: map[string]any{"port": float64(443)}})
	h := mustTarget(t, s, f1.ID, KindHost, "h", "192.0.2.1")
	first := oneInherited(t, s, h.ID, ping.ID)

	if err := s.MoveTarget(ctx, h.ID, f2.ID); err != nil {
		t.Fatal(err)
	}
	if row := oneInherited(t, s, h.ID, ping.ID); row.Enabled || row.ID != first.ID {
		t.Errorf("row of the old folder = %+v, want the same row switched off", row)
	}
	if row := oneInherited(t, s, h.ID, tcp.ID); !row.Enabled {
		t.Errorf("row of the new folder = %+v, want active", row)
	}

	if err := s.MoveTarget(ctx, h.ID, f1.ID); err != nil {
		t.Fatal(err)
	}
	if row := oneInherited(t, s, h.ID, ping.ID); !row.Enabled || row.ID != first.ID {
		t.Errorf("back in the old folder: %+v, want row %d active again", row, first.ID)
	}
	if row := oneInherited(t, s, h.ID, tcp.ID); row.Enabled {
		t.Errorf("row of the folder it left = %+v, want off", row)
	}
}

func TestOwnCheckWinsOverTheFolder(t *testing.T) {
	s := openTemp(t)
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	h := mustTarget(t, s, f.ID, KindHost, "h", "192.0.2.1")
	ping := mustCheck(t, s, f.ID)
	if row := oneInherited(t, s, h.ID, ping.ID); !row.Enabled {
		t.Fatalf("before the own check: %+v, want active", row)
	}
	own := mustCheck(t, s, h.ID)
	if row := oneInherited(t, s, h.ID, ping.ID); row.Enabled {
		t.Errorf("with an own ping on the host the inherited one = %+v, want off", row)
	}
	// a check of another label does not compete
	tcp := mustCheckWith(t, s, Check{TargetID: f.ID, Kind: "tcp", Enabled: true, Settings: map[string]any{"port": float64(22)}})
	if row := oneInherited(t, s, h.ID, tcp.ID); !row.Enabled {
		t.Errorf("TCP 22 next to an own ping = %+v, want active", row)
	}
	if err := s.DeleteCheck(context.Background(), own.ID); err != nil {
		t.Fatal(err)
	}
	if row := oneInherited(t, s, h.ID, ping.ID); !row.Enabled {
		t.Errorf("after deleting the own ping: %+v, want the inherited one active", row)
	}
}

func TestNearerFolderWins(t *testing.T) {
	s := openTemp(t)
	outer := mustTarget(t, s, 0, KindFolder, "Outer", "")
	inner := mustTarget(t, s, outer.ID, KindFolder, "Inner", "")
	h := mustTarget(t, s, inner.ID, KindHost, "h", "192.0.2.1")
	far := mustCheck(t, s, outer.ID)
	near := mustCheck(t, s, inner.ID)
	if row := oneInherited(t, s, h.ID, near.ID); !row.Enabled {
		t.Errorf("ping of the nearer folder = %+v, want active", row)
	}
	if row := oneInherited(t, s, h.ID, far.ID); row.Enabled {
		t.Errorf("ping of the farther folder = %+v, want off", row)
	}
}

func TestDeletingTheFolderCheckKeepsTheRowOff(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	h := mustTarget(t, s, f.ID, KindHost, "h", "192.0.2.1")
	ping := mustCheck(t, s, f.ID)
	row := oneInherited(t, s, h.ID, ping.ID)
	if active, err := s.InheritedActive(ctx, row); err != nil || !active {
		t.Fatalf("InheritedActive before = %v, %v", active, err)
	}
	if err := s.DeleteCheck(ctx, ping.ID); err != nil {
		t.Fatal(err)
	}
	kept, err := s.GetCheck(ctx, row.ID)
	if err != nil {
		t.Fatalf("the row on the host is gone: %v", err)
	}
	if kept.Enabled {
		t.Errorf("row after the folder check went = %+v, want off", kept)
	}
	if active, err := s.InheritedActive(ctx, kept); err != nil || active {
		t.Errorf("InheritedActive after = %v, %v, want false", active, err)
	}
	if err := s.DeleteCheck(ctx, kept.ID); err != nil {
		t.Errorf("deleting an ended row: %v", err)
	}
}

func TestOptOutSurvivesAChangeAtTheFolder(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	h := mustTarget(t, s, f.ID, KindHost, "h", "192.0.2.1")
	ping := mustCheck(t, s, f.ID)
	row := oneInherited(t, s, h.ID, ping.ID)
	off := false
	got, err := s.UpdateCheck(ctx, row.ID, CheckUpdate{Enabled: &off})
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled || !got.OptOut {
		t.Errorf("after switching off: %+v, want off and opted out", got)
	}
	step := 120
	if _, err := s.UpdateCheck(ctx, ping.ID, CheckUpdate{StepSeconds: &step}); err != nil {
		t.Fatal(err)
	}
	if again := oneInherited(t, s, h.ID, ping.ID); again.Enabled || again.StepSeconds != 120 {
		t.Errorf("after a change at the folder: %+v, want off with step 120", again)
	}
	on := true
	if _, err := s.UpdateCheck(ctx, row.ID, CheckUpdate{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if again := oneInherited(t, s, h.ID, ping.ID); !again.Enabled || again.OptOut {
		t.Errorf("after switching on again: %+v", again)
	}
}

func TestChangesAtTheFolderReachTheRows(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	h := mustTarget(t, s, f.ID, KindHost, "h", "192.0.2.1")
	ping := mustCheck(t, s, f.ID)
	settings := map[string]any{"count": float64(7)}
	off := false
	if _, err := s.UpdateCheck(ctx, ping.ID, CheckUpdate{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	if row := oneInherited(t, s, h.ID, ping.ID); row.Settings["count"] != float64(7) {
		t.Errorf("settings on the host = %+v", row.Settings)
	}
	if _, err := s.UpdateCheck(ctx, ping.ID, CheckUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if row := oneInherited(t, s, h.ID, ping.ID); row.Enabled || row.OptOut {
		t.Errorf("folder check off: row = %+v, want off without an opt-out", row)
	}
}

func TestInheritedRowRefusesChanges(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	h := mustTarget(t, s, f.ID, KindHost, "h", "192.0.2.1")
	ping := mustCheck(t, s, f.ID)
	row := oneInherited(t, s, h.ID, ping.ID)
	step := 30
	if _, err := s.UpdateCheck(ctx, row.ID, CheckUpdate{StepSeconds: &step}); codeOf(err) != "check_inherited" {
		t.Errorf("changing the step of an inherited row: %v, want check_inherited", err)
	}
	if err := s.DeleteCheck(ctx, row.ID); codeOf(err) != "check_inherited" {
		t.Errorf("deleting an active inherited row: %v, want check_inherited", err)
	}
	if err := s.SetCheckSelection(ctx, row.ID, PathSelection{Paths: []int64{ServerPathID}}); codeOf(err) != "check_inherited" {
		t.Errorf("choosing paths of an inherited row: %v, want check_inherited", err)
	}
}

func TestEffectiveSelectionOrder(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	l1, l2, l3 := mustPath(t, s, "L1", ""), mustPath(t, s, "L2", ""), mustPath(t, s, "L3", "")
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	sub := mustTarget(t, s, f.ID, KindFolder, "Sub", "")
	h := mustTarget(t, s, sub.ID, KindHost, "h", "192.0.2.1")
	own := mustCheck(t, s, h.ID)

	effective := func(id int64) []int64 {
		t.Helper()
		checks, _ := s.ListChecks(ctx)
		targets, _ := s.ListTargets(ctx)
		groups, _ := s.ListPathGroups(ctx)
		return SelectedPaths(EffectiveSelections(checks, targets)[id], groups)
	}
	same := func(got []int64, want ...int64) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}
	if got := effective(own.ID); !same(got, ServerPathID) {
		t.Errorf("nothing chosen anywhere: %v, want Server", got)
	}
	if err := s.SetTargetSelection(ctx, f.ID, &PathSelection{Paths: []int64{l1.ID}}); err != nil {
		t.Fatal(err)
	}
	if got := effective(own.ID); !same(got, l1.ID) {
		t.Errorf("folder chooses L1: %v", got)
	}
	if err := s.SetTargetSelection(ctx, h.ID, &PathSelection{Paths: []int64{l2.ID}}); err != nil {
		t.Fatal(err)
	}
	if got := effective(own.ID); !same(got, l2.ID) {
		t.Errorf("host chooses L2: %v", got)
	}
	if err := s.SetCheckSelection(ctx, own.ID, PathSelection{Paths: []int64{ServerPathID, l3.ID}}); err != nil {
		t.Fatal(err)
	}
	if got := effective(own.ID); !same(got, ServerPathID, l3.ID) {
		t.Errorf("check chooses Server and L3: %v", got)
	}
	if err := s.ClearCheckSelection(ctx, own.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTargetSelection(ctx, h.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := effective(own.ID); !same(got, l1.ID) {
		t.Errorf("check and host follow: %v, want the folder's L1", got)
	}
	got, _ := s.GetTarget(ctx, f.ID)
	if got.Selection == nil || len(got.Selection.Paths) != 1 {
		t.Errorf("the folder keeps its selection: %+v", got.Selection)
	}
}

func TestFolderSelectionMakesPathRows(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	l1 := mustPath(t, s, "L1", "")
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	h := mustTarget(t, s, f.ID, KindHost, "h", "192.0.2.1")
	ping := mustCheck(t, s, f.ID)
	if err := s.SetTargetSelection(ctx, f.ID, &PathSelection{Paths: []int64{ServerPathID, l1.ID}}); err != nil {
		t.Fatal(err)
	}
	row := oneInherited(t, s, h.ID, ping.ID)
	if r := pathRows(t, s, row.ID)[l1.ID]; r.ID == 0 || !r.Enabled {
		t.Errorf("path row of L1 under the inherited row = %+v", r)
	}
	if rows := pathRows(t, s, ping.ID); len(rows) != 0 {
		t.Errorf("the folder check itself got path rows: %+v", rows)
	}
}

func TestCloneHostCopiesTheHostSelection(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	l1 := mustPath(t, s, "L1", "")
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	ping := mustCheck(t, s, f.ID)
	h := mustTarget(t, s, f.ID, KindHost, "h", "192.0.2.1")
	if err := s.SetTargetSelection(ctx, h.ID, &PathSelection{Paths: []int64{l1.ID}}); err != nil {
		t.Fatal(err)
	}
	host, made, _, err := s.CloneHost(ctx, h.ID, Target{ParentID: f.ID, Name: "h2", Address: "192.0.2.2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(made) != 0 {
		t.Errorf("inherited rows were copied as own checks: %+v", made)
	}
	got, _ := s.GetTarget(ctx, host.ID)
	if got.Selection == nil || len(got.Selection.Paths) != 1 || got.Selection.Paths[0] != l1.ID {
		t.Errorf("selection of the copy = %+v", got.Selection)
	}
	if rows := inherited(t, s, host.ID, ping.ID); len(rows) != 1 || !rows[0].Enabled {
		t.Errorf("the copy inherits the folder ping once: %+v", rows)
	}
}

func TestConcurrentSyncsMakeOneInheritedRow(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	f := mustTarget(t, s, 0, KindFolder, "F", "")
	h := mustTarget(t, s, f.ID, KindHost, "h", "192.0.2.1")
	res, err := s.db.ExecContext(ctx, "INSERT INTO checks (target_id, kind, step_seconds, enabled, settings, path_id, selection) VALUES (?, 'icmp', 0, 1, '{}', 1, '')", f.ID)
	if err != nil {
		t.Fatal(err)
	}
	source, _ := res.LastInsertId()
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() { errs <- s.SyncChecks(ctx) }()
	}
	for i := 0; i < 8; i++ {
		if err := <-errs; err != nil {
			t.Errorf("sync: %v", err)
		}
	}
	if rows := inherited(t, s, h.ID, source); len(rows) != 1 {
		t.Errorf("host has %d rows of the folder check, want one", len(rows))
	}
}
