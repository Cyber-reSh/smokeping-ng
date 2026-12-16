//go:build !windows

package svc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOSSystemMkdirAllSetsTheModeOnAnExistingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spng")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s := &OSSystem{}
	if err := s.MkdirAll(dir, "", 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o755 {
		t.Errorf("mode = %#o, want 0755: a folder left over from an older installation keeps the service user out", got)
	}
}
