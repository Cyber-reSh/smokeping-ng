//go:build windows

package svc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func dacl(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

// The folder holds the database, the key file and the token of an agent. Ordinary users of the machine must not
// read them, also not through rules an older installation or somebody else left on a file.
func TestARestrictedFolderIsForSystemAndAdministratorsOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Smokeping-ng")
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o750); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "data", "spng.key")
	if err := os.WriteFile(file, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	everyone, err := windows.SecurityDescriptorFromString("D:(A;;FR;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	rules, _, err := everyone.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(file, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, rules, nil); err != nil {
		t.Fatal(err)
	}

	if err := restrictFolder(dir); err != nil {
		t.Fatal(err)
	}
	// Give the folder back to the test afterwards, so that it can be removed again.
	defer func() { _ = inheritFromParent(dir) }()

	if got := dacl(t, dir); !strings.HasPrefix(got, "D:P") || strings.Count(got, "(") != 2 || !strings.Contains(got, ";;;SY)") || !strings.Contains(got, ";;;BA)") {
		t.Errorf("folder = %s, want protected rules for the system and the administrators only", got)
	}
	for _, path := range []string{filepath.Join(dir, "data"), file} {
		got := dacl(t, path)
		if strings.Contains(got, ";;;WD)") || strings.Contains(got, ";;;BU)") || strings.Contains(got, ";;;AU)") || strings.Count(got, "(") != 2 {
			t.Errorf("%s = %s, want only the inherited rules", path, got)
		}
	}
}
