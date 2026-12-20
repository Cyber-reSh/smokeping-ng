package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

func trashCode(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func listTrash(t *testing.T, s *Store) []TrashEntry {
	t.Helper()
	entries, err := s.ListTrash(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestADeletedFolderIsOneEntryAndComesBackWhole(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	mustTarget(t, s, 0, "folder", "First", "")
	folder := mustTarget(t, s, 0, "folder", "Office", "")
	sub := mustTarget(t, s, folder.ID, "folder", "Rack", "")
	host := mustTarget(t, s, sub.ID, "host", "router", "192.0.2.1")
	chk := mustCheck(t, s, host.ID)
	mustTarget(t, s, 0, "folder", "Last", "")

	if err := s.DeleteTarget(ctx, folder.ID); err != nil {
		t.Fatal(err)
	}
	entries := listTrash(t, s)
	if len(entries) != 1 {
		t.Fatalf("one deletion is one entry, got %+v", entries)
	}
	e := entries[0]
	if e.Kind != KindFolder || e.Name != "Office" || e.Folders != 1 || e.Hosts != 1 || e.Checks != 1 || len(e.Location) != 0 {
		t.Errorf("entry = %+v", e)
	}
	if _, err := s.GetTarget(ctx, host.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a host in a deleted folder is not found, got %v", err)
	}
	if cs, _ := s.ListChecks(ctx); len(cs) != 0 {
		t.Errorf("nothing measures what is in the trash: %+v", cs)
	}
	if _, err := s.CreateTarget(ctx, Target{ParentID: sub.ID, Kind: KindHost, Name: "x", Address: "192.0.2.9"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("nothing can be created inside the trash, got %v", err)
	}

	if _, err := s.RestoreTarget(ctx, folder.ID); err != nil {
		t.Fatal(err)
	}
	ts, _ := s.ListTargets(ctx)
	var root []string
	for _, x := range ts {
		if x.ParentID == 0 {
			root = append(root, x.Name)
		}
	}
	if got := strings.Join(root, ","); got != "First,Office,Last" {
		t.Errorf("the folder returns to its place: %s", got)
	}
	if got, err := s.GetCheck(ctx, chk.ID); err != nil || !got.Enabled {
		t.Errorf("the check runs again: %+v %v", got, err)
	}
}

func TestAnItemInsideADeletedFolderWaitsForIt(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	folder := mustTarget(t, s, 0, "folder", "Office", "")
	host := mustTarget(t, s, folder.ID, "host", "router", "192.0.2.1")
	chk := mustCheck(t, s, host.ID)
	if err := s.DeleteCheck(ctx, chk.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTarget(ctx, host.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTarget(ctx, folder.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := s.RestoreTarget(ctx, host.ID); trashCode(err) != "restore_blocked" || !strings.Contains(err.Error(), `"Office"`) {
		t.Fatalf("the host names the folder to restore first, got %v", err)
	}
	if _, err := s.RestoreCheck(ctx, chk.ID); trashCode(err) != "restore_blocked" || !strings.Contains(err.Error(), `"router"`) {
		t.Fatalf("the check names the host to restore first, got %v", err)
	}
	for _, e := range listTrash(t, s) {
		if e.Kind == KindFolder && (e.Hosts != 0 || e.BlockedBy != "") {
			t.Errorf("a host deleted on its own is not part of the folder's entry: %+v", e)
		}
		if e.Kind == KindHost && e.BlockedBy != "Office" {
			t.Errorf("host entry = %+v", e)
		}
		if e.Kind == TrashKindCheck && e.BlockedBy != "router" {
			t.Errorf("check entry = %+v", e)
		}
	}

	if _, err := s.RestoreTarget(ctx, folder.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreTarget(ctx, host.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreCheck(ctx, chk.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(listTrash(t, s)); n != 0 {
		t.Errorf("trash should be empty, holds %d", n)
	}
}

func TestANameInTheTrashIsFreeAndARestoreGetsANumber(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	old := mustTarget(t, s, 0, "host", "router", "192.0.2.1")
	if err := s.DeleteTarget(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	mustTarget(t, s, 0, "host", "Router", "192.0.2.2")
	back, err := s.RestoreTarget(ctx, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.Name != "router (2)" {
		t.Errorf("name = %q", back.Name)
	}
}

func TestRestoringACheckKeepsItsSwitch(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	host := mustTarget(t, s, 0, "host", "h", "192.0.2.1")
	off := mustCheckWith(t, s, Check{TargetID: host.ID, Kind: "icmp", Enabled: false})
	if err := s.DeleteCheck(ctx, off.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetCheck(ctx, off.ID); trashCode(err) != "check_not_found" {
		t.Fatalf("a check in the trash is not found, got %v", err)
	}
	got, err := s.RestoreCheck(ctx, off.ID)
	if err != nil || got.Enabled {
		t.Errorf("restored = %+v, %v; want switched off as before", got, err)
	}
}

func TestADeletedFolderCheckStopsOnItsHostsAndReturns(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	folder := mustTarget(t, s, 0, "folder", "Office", "")
	host := mustTarget(t, s, folder.ID, "host", "h", "192.0.2.1")
	template := mustCheck(t, s, folder.ID)
	row := func() Check {
		cs, err := s.ListChecksForTarget(ctx, host.ID)
		if err != nil || len(cs) != 1 {
			t.Fatalf("checks of the host: %+v %v", cs, err)
		}
		return cs[0]
	}
	if !row().Enabled {
		t.Fatal("the host runs the check of its folder")
	}
	if err := s.DeleteCheck(ctx, template.ID); err != nil {
		t.Fatal(err)
	}
	if row().Enabled {
		t.Error("the host stops with the folder check in the trash")
	}
	if _, err := s.RestoreCheck(ctx, template.ID); err != nil {
		t.Fatal(err)
	}
	if !row().Enabled {
		t.Error("the host runs it again")
	}
}

func TestEmptyingTheTrashByAge(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "host", "a", "192.0.2.1")
	chk := mustCheck(t, s, a.ID)
	b := mustTarget(t, s, 0, "host", "b", "192.0.2.2")
	if err := s.DeleteCheck(ctx, chk.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTarget(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PurgeTrash(ctx, time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("nothing is an hour old yet: %d %v", n, err)
	}
	if n, err := s.PurgeTrash(ctx, time.Now().Add(time.Second)); err != nil || n != 2 {
		t.Fatalf("purge = %d %v, want 2", n, err)
	}
	if len(listTrash(t, s)) != 0 {
		t.Error("the trash is empty")
	}
	if err := s.PurgeTarget(ctx, a.ID); trashCode(err) != "not_in_trash" {
		t.Errorf("an item in use is never purged, got %v", err)
	}
}

func TestADeletedPathLeavesItemsInTheTrashToo(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	path, err := s.CreatePath(ctx, Path{Name: "B", Kind: PathServer})
	if err != nil {
		t.Fatal(err)
	}
	host := mustTarget(t, s, 0, "host", "h", "192.0.2.1")
	mustCheckWith(t, s, Check{TargetID: host.ID, Kind: "icmp", Enabled: true, Selection: &PathSelection{Paths: []int64{ServerPathID, path.ID}}})
	if err := s.DeleteTarget(ctx, host.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePath(ctx, path.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreTarget(ctx, host.ID); err != nil {
		t.Fatal(err)
	}
	cs, _ := s.ListChecks(ctx)
	if len(cs) != 1 || len(cs[0].Selection.Paths) != 1 {
		t.Errorf("the restored check no longer chooses the deleted path: %+v", cs)
	}
}
