package svc

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/kardianos/service"
)

// OSSystem changes the real machine.
type OSSystem struct{ Options Options }

// NewOSSystem returns the System for the real machine.
func NewOSSystem(o Options) *OSSystem { return &OSSystem{Options: o} }

func (s *OSSystem) FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *OSSystem) UserExists(name string) bool {
	_, err := user.Lookup(name)
	return err == nil
}

func (s *OSSystem) AddUser(name, home string) error {
	var cmd *exec.Cmd
	switch s.Options.GOOS {
	case "freebsd":
		cmd = exec.Command("pw", "useradd", "-n", name, "-d", home, "-s", "/usr/sbin/nologin")
	default:
		cmd = exec.Command("useradd", "--system", "--no-create-home", "--home-dir", home, "--shell", "/usr/sbin/nologin", name)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s failed: %v (%s)", cmd.Args[0], err, string(out))
	}
	return nil
}

// MkdirAll creates the folder and sets its mode, also on a folder that already exists, so that an older
// installation with other modes is repaired. Windows ignores the mode; there secureFolder sets the permissions.
func (s *OSSystem) MkdirAll(path, owner string, mode os.FileMode) error {
	_, statErr := os.Lstat(path)
	if err := os.MkdirAll(path, mode); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, mode); err != nil {
			return err
		}
	}
	if err := secureFolder(path, errors.Is(statErr, os.ErrNotExist)); err != nil {
		return err
	}
	if owner == "" {
		return nil
	}
	u, err := user.Lookup(owner)
	if err != nil {
		return err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return os.Chown(path, uid, gid)
}

// Chown gives a file to an account; an empty owner keeps the file with the installing account.
func (s *OSSystem) Chown(path, owner string) error {
	if owner == "" {
		return nil
	}
	u, err := user.Lookup(owner)
	if err != nil {
		return err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return os.Chown(path, uid, gid)
}

func (s *OSSystem) WriteFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}

// CopyExecutable replaces the installed program file. A running service is stopped first, because the file
// of a running program cannot be replaced on every system.
func (s *OSSystem) CopyExecutable(src, dst string) error {
	if same, _ := sameFile(src, dst); same {
		return nil
	}
	_ = s.Service("stop", s.Options)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".spng-new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func sameFile(a, b string) (bool, error) {
	ia, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(ia, ib), nil
}

func (s *OSSystem) build(o Options) (service.Service, error) {
	cfg := &service.Config{
		Name:        o.Name,
		DisplayName: displayName(o),
		Description: "Smokeping-ng measures network latency and packet loss and draws the smoke graphs.",
		Executable:  o.InstalledExe(),
		Arguments:   o.Arguments(),
		UserName:    o.User,
		Option:      service.KeyValue{"SystemdScript": systemdScript(o)},
	}
	return service.New(&program{}, cfg)
}

// Service runs install, start, stop or uninstall. Stop and uninstall succeed when there is nothing to do;
// install replaces an older definition so that an update brings the new unit file along.
func (s *OSSystem) Service(action string, o Options) error {
	svc, err := s.build(o)
	if err != nil {
		return err
	}
	switch action {
	case "install":
		// Windows only marks a running service for deletion, and the new one could not be created.
		_ = svc.Stop()
		_ = svc.Uninstall()
		return svc.Install()
	case "start":
		return svc.Start()
	case "stop":
		_ = svc.Stop()
		return nil
	case "uninstall":
		if err := svc.Uninstall(); err != nil && !errors.Is(err, service.ErrNotInstalled) {
			return err
		}
		return nil
	}
	return fmt.Errorf("unknown service action %q", action)
}

func (s *OSSystem) ServiceStatus(o Options) (string, error) {
	svc, err := s.build(o)
	if err != nil {
		return "", err
	}
	st, err := svc.Status()
	switch {
	case errors.Is(err, service.ErrNotInstalled):
		return "not installed", nil
	case err != nil:
		return "", err
	case st == service.StatusRunning:
		return "running", nil
	case st == service.StatusStopped:
		return "stopped", nil
	}
	return "unknown", nil
}

func displayName(o Options) string {
	if o.Agent {
		return "Smokeping-ng satellite"
	}
	return "Smokeping-ng"
}
