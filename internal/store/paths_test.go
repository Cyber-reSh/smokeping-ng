package store

import (
	"context"
	"testing"
)

func mustPath(t *testing.T, s *Store, name, source string) Path {
	t.Helper()
	p, err := s.CreatePath(context.Background(), Path{Name: name, Kind: PathServer, SourceAddress: source})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// pathRows returns the path rows of a check by path.
func pathRows(t *testing.T, s *Store, parent int64) map[int64]Check {
	t.Helper()
	all, err := s.ListChecks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]Check{}
	for _, c := range all {
		if c.ParentID == parent {
			out[c.PathID] = c
		}
	}
	return out
}

func TestMigrationAddsTheServerPath(t *testing.T) {
	s := openTemp(t)
	paths, err := s.ListPaths(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0].ID != ServerPathID || paths[0].Name != "Server" || paths[0].Kind != PathServer || paths[0].SourceAddress != "" {
		t.Fatalf("places = %+v, want the place Server only", paths)
	}
	c, err := s.GetCheck(context.Background(), newCheck(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if c.PathID != ServerPathID || c.ParentID != 0 || c.Selection != nil {
		t.Errorf("a check = %+v, want place 1, no parent, no selection", c)
	}
}

func TestSelectionCreatesOnePathRowPerPath(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	ping := newCheck(t, s)
	l1, l2 := mustPath(t, s, "L1", "192.0.2.7"), mustPath(t, s, "L2", "")
	g, err := s.CreatePathGroup(ctx, PathGroup{Name: "G", Members: []int64{l2.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCheckSelection(ctx, ping, PathSelection{Paths: []int64{ServerPathID, l1.ID}, Groups: []int64{g.ID}}); err != nil {
		t.Fatal(err)
	}
	parent, _ := s.GetCheck(ctx, ping)
	rows := pathRows(t, s, ping)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want one for L1 and one for L2", rows)
	}
	for _, id := range []int64{l1.ID, l2.ID} {
		r := rows[id]
		if r.ID == 0 || r.Kind != parent.Kind || r.TargetID != parent.TargetID || !r.Enabled {
			t.Errorf("row of place %d = %+v", id, r)
		}
	}
	groups, _ := s.ListPathGroups(ctx)
	if !ServerSelected(parent.Selection, groups) {
		t.Error("the server is chosen directly")
	}
	if ServerSelected(&PathSelection{Groups: []int64{g.ID}}, groups) {
		t.Error("a group without the server does not choose it")
	}
	if !ServerSelected(nil, groups) {
		t.Error("no selection means the server")
	}
}

func TestDeselectingKeepsThePathRowAndItsRounds(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	ping := newCheck(t, s)
	l1 := mustPath(t, s, "L1", "")
	if err := s.SetCheckSelection(ctx, ping, PathSelection{Paths: []int64{ServerPathID, l1.ID}}); err != nil {
		t.Fatal(err)
	}
	row := pathRows(t, s, ping)[l1.ID]
	addRound(t, s, row.ID, base, 3, 1, 2, 3)
	if err := s.SetCheckSelection(ctx, ping, PathSelection{Paths: []int64{ServerPathID}}); err != nil {
		t.Fatal(err)
	}
	if got := pathRows(t, s, ping)[l1.ID]; got.ID != row.ID || got.Enabled {
		t.Errorf("row after deselecting = %+v, want the same row switched off", got)
	}
	rounds, _ := s.Rounds(ctx, row.ID, base.Add(-1e12), base.Add(1e12))
	if len(rounds) != 1 {
		t.Errorf("rounds = %d, want the measurement kept", len(rounds))
	}
	if err := s.SetCheckSelection(ctx, ping, PathSelection{Paths: []int64{l1.ID}}); err != nil {
		t.Fatal(err)
	}
	if got := pathRows(t, s, ping)[l1.ID]; got.ID != row.ID || !got.Enabled {
		t.Errorf("row after choosing again = %+v, want the same row switched on", got)
	}
}

func TestGroupChangesReachEveryCheck(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	host := mustTarget(t, s, 0, "host", "H", "192.0.2.1")
	a := mustCheckWith(t, s, Check{TargetID: host.ID, Kind: "icmp", Enabled: true})
	b := mustCheckWith(t, s, Check{TargetID: host.ID, Kind: "tcp", Enabled: true, Settings: map[string]any{"port": float64(22)}})
	l1, l3 := mustPath(t, s, "L1", ""), mustPath(t, s, "L3", "")
	g, err := s.CreatePathGroup(ctx, PathGroup{Name: "G", Members: []int64{l1.ID}})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{a.ID, b.ID} {
		if err := s.SetCheckSelection(ctx, id, PathSelection{Groups: []int64{g.ID}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.UpdatePathGroup(ctx, PathGroup{ID: g.ID, Name: "G", Members: []int64{l1.ID, l3.ID}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{a.ID, b.ID} {
		if r := pathRows(t, s, id)[l3.ID]; r.ID == 0 || !r.Enabled {
			t.Errorf("check %d has no running row for the new member: %+v", id, r)
		}
	}
	if err := s.DeletePathGroup(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	if r := pathRows(t, s, a.ID)[l1.ID]; r.Enabled {
		t.Error("a deleted group no longer chooses its members")
	}
	c, _ := s.GetCheck(ctx, a.ID)
	if c.Selection == nil || len(c.Selection.Groups) != 0 {
		t.Errorf("selection after deleting the group = %+v", c.Selection)
	}
}

func TestDeletingACheckDeletesItsPathRows(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	ping := newCheck(t, s)
	l1 := mustPath(t, s, "L1", "")
	if err := s.SetCheckSelection(ctx, ping, PathSelection{Paths: []int64{l1.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCheck(ctx, ping); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.ListChecks(ctx); len(all) != 0 {
		t.Errorf("checks after deleting = %+v, want none", all)
	}
}

func TestDeletingAPathDeletesItsRows(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	ping := newCheck(t, s)
	l1 := mustPath(t, s, "L1", "")
	if err := s.SetCheckSelection(ctx, ping, PathSelection{Paths: []int64{ServerPathID, l1.ID}}); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.PathUsage(ctx, l1.ID); n != 1 {
		t.Errorf("usage = %d, want 1", n)
	}
	if err := s.DeletePath(ctx, l1.ID); err != nil {
		t.Fatal(err)
	}
	all, _ := s.ListChecks(ctx)
	if len(all) != 1 || all[0].ID != ping {
		t.Errorf("checks = %+v, want the check alone", all)
	}
	if all[0].Selection == nil || len(all[0].Selection.Paths) != 1 || all[0].Selection.Paths[0] != ServerPathID {
		t.Errorf("selection = %+v, want the server only", all[0].Selection)
	}
}

func TestServerPathCannotBeDeleted(t *testing.T) {
	s := openTemp(t)
	if err := s.DeletePath(context.Background(), ServerPathID); codeOf(err) != "path_builtin" {
		t.Errorf("err = %v, want path_builtin", err)
	}
}

func TestSelectionRefusesUnknownPaths(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	ping := newCheck(t, s)
	if err := s.SetCheckSelection(ctx, ping, PathSelection{Paths: []int64{99}}); codeOf(err) != "path_not_found" {
		t.Errorf("err = %v, want path_not_found", err)
	}
	if err := s.SetCheckSelection(ctx, ping, PathSelection{Groups: []int64{99}}); codeOf(err) != "path_group_not_found" {
		t.Errorf("err = %v, want path_group_not_found", err)
	}
}

func TestSelectionOfAPathRowIsRefused(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	ping := newCheck(t, s)
	l1 := mustPath(t, s, "L1", "")
	if err := s.SetCheckSelection(ctx, ping, PathSelection{Paths: []int64{l1.ID}}); err != nil {
		t.Fatal(err)
	}
	row := pathRows(t, s, ping)[l1.ID]
	if err := s.SetCheckSelection(ctx, row.ID, PathSelection{}); codeOf(err) != "path_check_readonly" {
		t.Errorf("err = %v, want path_check_readonly", err)
	}
}

func TestPathNamesAreUniqueIgnoringCase(t *testing.T) {
	s := openTemp(t)
	mustPath(t, s, "Office", "")
	if _, err := s.CreatePath(context.Background(), Path{Name: "office", Kind: PathServer}); codeOf(err) != codeOf(duplicateName("office")) {
		t.Errorf("err = %v, want the duplicate name error", err)
	}
	if _, err := s.CreatePath(context.Background(), Path{Name: "x", Kind: "satellite"}); codeOf(err) != "invalid_path_kind" {
		t.Errorf("err = %v, want invalid_path_kind", err)
	}
}

func TestCloneHostCopiesTheSelection(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "host", "a", "192.0.2.1")
	ping := mustCheckWith(t, s, Check{TargetID: a.ID, Kind: "icmp", Enabled: true})
	l1 := mustPath(t, s, "L1", "")
	if err := s.SetCheckSelection(ctx, ping.ID, PathSelection{Paths: []int64{ServerPathID, l1.ID}}); err != nil {
		t.Fatal(err)
	}
	_, checks, _, err := s.CloneHost(ctx, a.ID, Target{Name: "b", Address: "192.0.2.2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != 1 || checks[0].Selection == nil || len(checks[0].Selection.Paths) != 2 {
		t.Fatalf("copied checks = %+v, want the check with its selection", checks)
	}
	if r := pathRows(t, s, checks[0].ID)[l1.ID]; r.ID == 0 || !r.Enabled {
		t.Errorf("the copy has no row for L1: %+v", r)
	}
	if all, _ := s.ListChecks(ctx); len(all) != 4 {
		t.Errorf("checks = %d, want 4 (two checks, two place rows)", len(all))
	}
}
