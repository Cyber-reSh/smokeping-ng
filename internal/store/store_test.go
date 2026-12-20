package store

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func mustTarget(t *testing.T, s *Store, parent int64, kind, name, addr string) Target {
	t.Helper()
	got, err := s.CreateTarget(context.Background(), Target{ParentID: parent, Kind: kind, Name: name, Address: addr})
	if err != nil {
		t.Fatalf("CreateTarget(%s): %v", name, err)
	}
	return got
}

func mustCheck(t *testing.T, s *Store, targetID int64) Check {
	t.Helper()
	c, err := s.CreateCheck(context.Background(), Check{TargetID: targetID, Kind: "icmp", Enabled: true})
	if err != nil {
		t.Fatalf("CreateCheck: %v", err)
	}
	return c
}

func TestCreateTargetRejectsDuplicateNameInFolder(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	folderA := mustTarget(t, s, 0, "folder", "A", "")
	folderB := mustTarget(t, s, 0, "folder", "B", "")
	mustTarget(t, s, folderA.ID, "host", "Router", "192.0.2.1")

	_, err := s.CreateTarget(ctx, Target{ParentID: folderA.ID, Kind: "host", Name: "router", Address: "192.0.2.2"})
	if !errors.Is(err, ErrDuplicateName) {
		t.Fatalf("same name (any case) in the same folder: err = %v, want ErrDuplicateName", err)
	}
	if _, err := s.CreateTarget(ctx, Target{ParentID: folderB.ID, Kind: "host", Name: "Router", Address: "192.0.2.3"}); err != nil {
		t.Fatalf("same name in another folder must work: %v", err)
	}
}

func TestCreateTargetValidatesInput(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	host := mustTarget(t, s, 0, "host", "H", "192.0.2.1")
	cases := map[string]Target{
		"empty name":            {Kind: "folder", Name: "  "},
		"host without address":  {Kind: "host", Name: "x"},
		"unknown kind":          {Kind: "disk", Name: "x"},
		"parent is a host":      {ParentID: host.ID, Kind: "folder", Name: "x"},
		"parent does not exist": {ParentID: 9999, Kind: "folder", Name: "x"},
	}
	for name, tg := range cases {
		if _, err := s.CreateTarget(ctx, tg); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestMoveTargetRejectsCycle(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "folder", "A", "")
	b := mustTarget(t, s, a.ID, "folder", "B", "")

	if err := s.MoveTarget(ctx, a.ID, a.ID); !errors.Is(err, ErrCycle) {
		t.Errorf("A into A: err = %v, want ErrCycle", err)
	}
	if err := s.MoveTarget(ctx, a.ID, b.ID); !errors.Is(err, ErrCycle) {
		t.Errorf("A into A/B: err = %v, want ErrCycle", err)
	}
	all, _ := s.ListTargets(ctx)
	for _, tg := range all {
		if tg.ID == a.ID && tg.ParentID != 0 {
			t.Errorf("tree changed after rejected move: A now has parent %d", tg.ParentID)
		}
		if tg.ID == b.ID && tg.ParentID != a.ID {
			t.Errorf("tree changed after rejected move: B now has parent %d", tg.ParentID)
		}
	}
	if err := s.MoveTarget(ctx, b.ID, 0); err != nil {
		t.Errorf("moving B to the root must work: %v", err)
	}
}

func TestMoveTargetRejectsDuplicateAndHostParent(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "folder", "A", "")
	mustTarget(t, s, a.ID, "host", "Router", "192.0.2.1")
	other := mustTarget(t, s, 0, "host", "Router", "192.0.2.2")
	if err := s.MoveTarget(ctx, other.ID, a.ID); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("duplicate on move: err = %v", err)
	}
	if err := s.MoveTarget(ctx, a.ID, other.ID); err == nil {
		t.Error("moving a folder below a host must fail")
	}
	if err := s.MoveTarget(ctx, 9999, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
}

func TestRenameTarget(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "host", "A", "192.0.2.1")
	mustTarget(t, s, 0, "host", "B", "192.0.2.2")
	if err := s.RenameTarget(ctx, a.ID, "B"); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("rename to an existing name: err = %v", err)
	}
	if err := s.RenameTarget(ctx, a.ID, "C"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	all, _ := s.ListTargets(ctx)
	found := false
	for _, tg := range all {
		if tg.ID == a.ID && tg.Name == "C" {
			found = true
		}
	}
	if !found {
		t.Error("renamed target not found")
	}
}

func TestRoundsRoundTripKeepsSortedRTTsAndLoss(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	host := mustTarget(t, s, 0, "host", "H", "192.0.2.1")
	chk := mustCheck(t, s, host.ID)

	at := time.Unix(1_700_000_000, 0).UTC()
	rtts := []float64{20.5, 10.25, 15, 12.5, 11, 13, 14, 16, 17, 18, 19, 21, 22, 23, 24, 25, 26, 27}
	if err := s.AppendRound(ctx, Round{CheckID: chk.ID, At: at, Sent: 20, RTTs: rtts}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Rounds(ctx, chk.ID, at.Add(-time.Second), at.Add(time.Second))
	if err != nil || len(got) != 1 {
		t.Fatalf("Rounds: %v, %d rounds", err, len(got))
	}
	r := got[0]
	if r.Sent != 20 || len(r.RTTs) != 18 {
		t.Fatalf("Sent=%d len=%d", r.Sent, len(r.RTTs))
	}
	if r.RTTs[0] != 10.25 || r.RTTs[17] != 27 {
		t.Errorf("RTTs not sorted ascending: %v", r.RTTs)
	}
	for i := 1; i < len(r.RTTs); i++ {
		if r.RTTs[i-1] > r.RTTs[i] {
			t.Fatalf("RTTs not sorted: %v", r.RTTs)
		}
	}
	if math.Abs(r.Loss()-0.1) > 1e-9 {
		t.Errorf("Loss = %v, want 0.1", r.Loss())
	}
	if !r.At.Equal(at) {
		t.Errorf("At = %v, want %v", r.At, at)
	}
}

func TestRoundsRangeIsHalfOpenAndOrdered(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	chk := mustCheck(t, s, mustTarget(t, s, 0, "host", "H", "192.0.2.1").ID)
	base := time.Unix(1_700_000_000, 0).UTC()
	for _, off := range []int{60, 0, 30} {
		if err := s.AppendRound(ctx, Round{CheckID: chk.ID, At: base.Add(time.Duration(off) * time.Second), Sent: 1, RTTs: []float64{1}}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.Rounds(ctx, chk.ID, base, base.Add(60*time.Second))
	if len(got) != 2 || !got[0].At.Equal(base) || !got[1].At.Equal(base.Add(30*time.Second)) {
		t.Fatalf("want rounds at 0 and 30 s in order, got %+v", got)
	}
}

func TestAppendRoundAllLost(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	chk := mustCheck(t, s, mustTarget(t, s, 0, "host", "H", "192.0.2.1").ID)
	at := time.Unix(1_700_000_000, 0).UTC()
	if err := s.AppendRound(ctx, Round{CheckID: chk.ID, At: at, Sent: 20}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Rounds(ctx, chk.ID, at, at.Add(time.Second))
	if len(got) != 1 || got[0].Loss() != 1 || len(got[0].RTTs) != 0 {
		t.Fatalf("all-lost round wrong: %+v", got)
	}
}

func TestAppendRoundRejectsImpossibleRound(t *testing.T) {
	s := openTemp(t)
	chk := mustCheck(t, s, mustTarget(t, s, 0, "host", "H", "192.0.2.1").ID)
	err := s.AppendRound(context.Background(), Round{CheckID: chk.ID, At: time.Now(), Sent: 2, RTTs: []float64{1, 2, 3}})
	if err == nil {
		t.Fatal("more answers than packets sent must be rejected")
	}
}

func TestDeleteFolderDeletesChildrenChecksAndRounds(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	folder := mustTarget(t, s, 0, "folder", "F", "")
	host := mustTarget(t, s, folder.ID, "host", "H", "192.0.2.1")
	chk := mustCheck(t, s, host.ID)
	at := time.Unix(1_700_000_000, 0).UTC()
	_ = s.AppendRound(ctx, Round{CheckID: chk.ID, At: at, Sent: 1, RTTs: []float64{1}})

	if err := s.DeleteTarget(ctx, folder.ID); err != nil {
		t.Fatal(err)
	}
	if ts, _ := s.ListTargets(ctx); len(ts) != 0 {
		t.Errorf("targets left: %+v", ts)
	}
	if cs, _ := s.ListChecks(ctx); len(cs) != 0 {
		t.Errorf("checks left: %+v", cs)
	}
	if rs, _ := s.Rounds(ctx, chk.ID, at.Add(-time.Hour), at.Add(time.Hour)); len(rs) != 1 {
		t.Errorf("rounds of the folder in the trash = %+v, want them kept", rs)
	}
	if err := s.PurgeTarget(ctx, folder.ID); err != nil {
		t.Fatal(err)
	}
	if rs, _ := s.Rounds(ctx, chk.ID, at.Add(-time.Hour), at.Add(time.Hour)); len(rs) != 0 {
		t.Errorf("rounds left: %+v", rs)
	}
	if err := s.DeleteTarget(ctx, folder.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: err = %v, want ErrNotFound", err)
	}
}

func TestCheckSettingsRoundTrip(t *testing.T) {
	s := openTemp(t)
	host := mustTarget(t, s, 0, "host", "H", "192.0.2.1")
	_, err := s.CreateCheck(context.Background(), Check{TargetID: host.ID, Kind: "icmp", StepSeconds: 60, Enabled: true, Settings: map[string]any{"count": float64(10)}})
	if err != nil {
		t.Fatal(err)
	}
	cs, _ := s.ListChecks(context.Background())
	if len(cs) != 1 || cs[0].StepSeconds != 60 || cs[0].Settings["count"] != float64(10) || !cs[0].Enabled {
		t.Fatalf("check round trip wrong: %+v", cs)
	}
}

func TestReopenKeepsDataAndMigrationsAreIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spng.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustTarget(t, s, 0, "folder", "Keep", "")
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s.Close()
	ts, _ := s.ListTargets(context.Background())
	if len(ts) != 1 || ts[0].Name != "Keep" {
		t.Fatalf("data lost after reopen: %+v", ts)
	}
}

func TestOpenUnwritablePathGivesReadableError(t *testing.T) {
	_, err := Open(filepath.Join(t.TempDir(), "no", "such", "dir", "spng.db"))
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestGetTarget(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	h := mustTarget(t, s, 0, "host", "H", "192.0.2.1")
	got, err := s.GetTarget(ctx, h.ID)
	if err != nil || got.Name != "H" || got.Address != "192.0.2.1" || got.Kind != "host" {
		t.Fatalf("GetTarget = %+v, %v", got, err)
	}
	if _, err := s.GetTarget(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
}
