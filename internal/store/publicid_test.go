package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublicIDsAreShortRandomAndNeverANumber(t *testing.T) {
	seen := map[string]bool{}
	for range 2000 {
		id, err := newPublicID()
		if err != nil {
			t.Fatal(err)
		}
		if len(id) != publicIDLength {
			t.Fatalf("%q has %d characters, want %d", id, len(id), publicIDLength)
		}
		if id[0] < 'a' || id[0] > 'z' {
			t.Fatalf("%q must start with a letter, so it never looks like a number", id)
		}
		for _, r := range id {
			if !strings.ContainsRune(publicIDAlphabet, r) {
				t.Fatalf("%q holds %q, which is not in the alphabet", id, r)
			}
		}
		if seen[id] {
			t.Fatalf("%q came twice", id)
		}
		seen[id] = true
	}
}

func TestNewAndClonedTargetsGetTheirOwnPublicID(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	folder, err := st.CreateTarget(ctx, Target{Kind: KindFolder, Name: "Office"})
	if err != nil {
		t.Fatal(err)
	}
	host, err := st.CreateTarget(ctx, Target{Kind: KindHost, Name: "Router", Address: "192.0.2.1", ParentID: folder.ID})
	if err != nil {
		t.Fatal(err)
	}
	clone, _, _, err := st.CloneHost(ctx, host.ID, Target{Name: "Router 2", Address: "192.0.2.2", ParentID: folder.ID})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{folder.PublicID: true, host.PublicID: true, clone.PublicID: true}
	if len(ids) != 3 || ids[""] {
		t.Fatalf("public IDs %q, %q, %q must be set and differ", folder.PublicID, host.PublicID, clone.PublicID)
	}
	got, err := st.GetTarget(ctx, host.ID)
	if err != nil || got.PublicID != host.PublicID {
		t.Fatalf("GetTarget: %q, %v, want %q", got.PublicID, err, host.PublicID)
	}
}

func TestOpeningFillsMissingPublicIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spng.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, name := range []string{"a", "b", "c"} {
		if _, err := st.CreateTarget(ctx, Target{Kind: KindFolder, Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	// Rows from before migration 0016 have no public ID.
	if _, err := st.DB().Exec("UPDATE targets SET public_id = ''"); err != nil {
		t.Fatal(err)
	}
	st.Close()

	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	list, _ := st.ListTargets(ctx)
	seen := map[string]bool{}
	for _, x := range list {
		if len(x.PublicID) != publicIDLength || seen[x.PublicID] {
			t.Fatalf("item %d has public ID %q after opening", x.ID, x.PublicID)
		}
		seen[x.PublicID] = true
	}
}

func TestAClashOnThePublicIDIsToldFromADuplicateName(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, st, 0, KindFolder, "a", "")
	b := mustTarget(t, st, 0, KindFolder, "b", "")
	_, err := st.DB().ExecContext(ctx, "UPDATE targets SET public_id = ? WHERE id = ?", a.PublicID, b.ID)
	if !isPublicIDClash(err) {
		t.Fatalf("same public ID twice: %v, want a clash", err)
	}
	_, err = st.CreateTarget(ctx, Target{Kind: KindFolder, Name: "a"})
	if !errors.Is(err, ErrDuplicateName) {
		t.Fatalf("a duplicate name must not count as a clash of the public ID: %v", err)
	}
}
