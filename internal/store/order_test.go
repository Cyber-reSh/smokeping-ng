package store

import (
	"context"
	"errors"
	"testing"
)

// namesIn returns the names below parent in the order ListTargets gives them.
func namesIn(t *testing.T, s *Store, parent int64) []string {
	t.Helper()
	all, err := s.ListTargets(context.Background())
	if err != nil {
		t.Fatalf("ListTargets: %v", err)
	}
	var out []string
	for _, tg := range all {
		if tg.ParentID == parent {
			out = append(out, tg.Name)
		}
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestNewTargetsAppendAtTheEnd(t *testing.T) {
	s := openTemp(t)
	mustTarget(t, s, 0, "host", "Zulu", "192.0.2.1")
	mustTarget(t, s, 0, "folder", "Alpha", "")
	mustTarget(t, s, 0, "host", "Mike", "192.0.2.2")
	if got, want := namesIn(t, s, 0), []string{"Zulu", "Alpha", "Mike"}; !equal(got, want) {
		t.Errorf("order = %v, want %v (the order of creation)", got, want)
	}
}

func TestPlaceTargetReordersSiblings(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "host", "A", "192.0.2.1")
	mustTarget(t, s, 0, "host", "B", "192.0.2.2")
	c := mustTarget(t, s, 0, "host", "C", "192.0.2.3")

	if err := s.PlaceTarget(ctx, c.ID, 0, 0); err != nil {
		t.Fatalf("PlaceTarget(C, 0): %v", err)
	}
	if got, want := namesIn(t, s, 0), []string{"C", "A", "B"}; !equal(got, want) {
		t.Errorf("after C to the top: %v, want %v", got, want)
	}
	if err := s.PlaceTarget(ctx, a.ID, 0, 2); err != nil {
		t.Fatalf("PlaceTarget(A, 2): %v", err)
	}
	if got, want := namesIn(t, s, 0), []string{"C", "B", "A"}; !equal(got, want) {
		t.Errorf("after A to the end: %v, want %v", got, want)
	}
	// An index past the end puts the item last.
	if err := s.PlaceTarget(ctx, c.ID, 0, 99); err != nil {
		t.Fatalf("PlaceTarget(C, 99): %v", err)
	}
	if got, want := namesIn(t, s, 0), []string{"B", "A", "C"}; !equal(got, want) {
		t.Errorf("after C past the end: %v, want %v", got, want)
	}
}

func TestPlaceTargetMovesIntoAFolderAtAnIndex(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	f := mustTarget(t, s, 0, "folder", "Office", "")
	sub := mustTarget(t, s, f.ID, "folder", "Floor 1", "")
	mustTarget(t, s, f.ID, "host", "Printer", "192.0.2.9")
	h := mustTarget(t, s, 0, "host", "Router", "192.0.2.1")

	if err := s.PlaceTarget(ctx, h.ID, f.ID, 1); err != nil {
		t.Fatalf("PlaceTarget into the folder: %v", err)
	}
	if got, want := namesIn(t, s, f.ID), []string{"Floor 1", "Router", "Printer"}; !equal(got, want) {
		t.Errorf("folder order = %v, want %v", got, want)
	}
	if got := namesIn(t, s, 0); !equal(got, []string{"Office"}) {
		t.Errorf("root = %v, want only Office", got)
	}
	// A subfolder works as the destination too.
	if err := s.PlaceTarget(ctx, h.ID, sub.ID, 0); err != nil {
		t.Fatalf("PlaceTarget into the subfolder: %v", err)
	}
	if got := namesIn(t, s, sub.ID); !equal(got, []string{"Router"}) {
		t.Errorf("subfolder = %v, want Router", got)
	}
}

func TestPlaceTargetRejectsBadDestinations(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "folder", "A", "")
	b := mustTarget(t, s, a.ID, "folder", "B", "")
	mustTarget(t, s, a.ID, "host", "Router", "192.0.2.1")
	other := mustTarget(t, s, 0, "host", "Router", "192.0.2.2")

	if err := s.PlaceTarget(ctx, a.ID, b.ID, 0); !errors.Is(err, ErrCycle) {
		t.Errorf("A into A/B: err = %v, want ErrCycle", err)
	}
	if err := s.PlaceTarget(ctx, other.ID, a.ID, 0); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("duplicate name: err = %v, want ErrDuplicateName", err)
	}
	if err := s.PlaceTarget(ctx, a.ID, 0, -1); err == nil {
		t.Error("a negative index must fail")
	}
	if got, want := namesIn(t, s, 0), []string{"A", "Router"}; !equal(got, want) {
		t.Errorf("root changed after rejected moves: %v, want %v", got, want)
	}
}

func TestMoveTargetAppendsAtTheEnd(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	f := mustTarget(t, s, 0, "folder", "F", "")
	mustTarget(t, s, f.ID, "host", "One", "192.0.2.1")
	h := mustTarget(t, s, 0, "host", "Two", "192.0.2.2")
	if err := s.MoveTarget(ctx, h.ID, f.ID); err != nil {
		t.Fatalf("MoveTarget: %v", err)
	}
	if got, want := namesIn(t, s, f.ID), []string{"One", "Two"}; !equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}
