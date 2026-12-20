//go:build windows

package svc

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// restrictedRules grant full control to the system account and the administrators and to nobody else, inherited by
// everything below, and take nothing over from the parent folder. The letters are the fixed names of the Windows
// permission language (SDDL), the same on a system of every language.
const restrictedRules = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

// secureFolder keeps the users of the machine out of a folder of the installation. The folders under ProgramData
// are readable by everybody otherwise, with the database, the key file and the token of an agent inside. A folder
// that existed before and lies elsewhere keeps its permissions: other programs may need them.
func secureFolder(dir string, created bool) error {
	if !windows.GetCurrentProcessToken().IsElevated() || !created && !inDefaultFolder(dir) {
		return nil
	}
	if err := takeOwnership(dir); err != nil {
		return err
	}
	return restrictFolder(dir)
}

// inDefaultFolder says whether dir lies in the folder of the usual installation under ProgramData.
func inDefaultFolder(dir string) bool {
	root := filepath.Join(firstNonEmpty(os.Getenv("ProgramData"), `C:\ProgramData`), "Smokeping-ng")
	rel, err := filepath.Rel(strings.ToLower(root), strings.ToLower(filepath.Clean(dir)))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, `..\`)
}

// restrictFolder sets the restricted rules on dir and removes the rules of their own from everything below, so that
// only the inherited ones are left.
func restrictFolder(dir string) error {
	// Below first: afterwards only the system and the administrators may list the folder.
	if err := below(dir, inheritFromParent); err != nil {
		return err
	}
	return setRules(dir, restrictedRules, windows.PROTECTED_DACL_SECURITY_INFORMATION)
}

// inheritFromParent removes the rules of their own from path; the ones of its parent apply again.
func inheritFromParent(path string) error {
	return setRules(path, "D:", windows.UNPROTECTED_DACL_SECURITY_INFORMATION)
}

func setRules(path, sddl string, protection windows.SECURITY_INFORMATION) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|protection, nil, nil, dacl, nil); err != nil {
		return fmt.Errorf("the permissions of %s could not be restricted: %w. Run the installation as administrator", path, err)
	}
	return nil
}

// takeOwnership gives the folder and everything below to the administrators: whoever owns a file may change its
// permissions again, and any user can create folders under ProgramData before Smokeping-ng is installed.
func takeOwnership(dir string) error {
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	own := func(path string) error {
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, admins, nil, nil, nil); err != nil {
			return fmt.Errorf("the owner of %s could not be changed: %w. Run the installation as administrator", path, err)
		}
		return nil
	}
	if err := own(dir); err != nil {
		return err
	}
	return below(dir, own)
}

// below calls apply for every file and folder under dir. Links and junctions are left alone: they lead to places
// outside the folder. A dir that is one itself is refused for the same reason.
func below(dir string, apply func(string) error) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder of its own but a link or a file. Remove it and run the installation again", dir)
	}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case path == dir || d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0:
			return nil
		}
		return apply(path)
	})
}
