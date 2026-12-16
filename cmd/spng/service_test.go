package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/svc"
)

type recSystem struct {
	privileged bool
	calls      []string
}

func (r *recSystem) IsPrivileged() bool        { return r.privileged }
func (r *recSystem) FileExists(string) bool    { return false }
func (r *recSystem) UserExists(string) bool    { return false }
func (r *recSystem) AddUser(n, _ string) error { r.calls = append(r.calls, "adduser "+n); return nil }
func (r *recSystem) MkdirAll(p, _ string, _ os.FileMode) error {
	r.calls = append(r.calls, "mkdir "+p)
	return nil
}
func (r *recSystem) Chown(p, _ string) error { r.calls = append(r.calls, "chown "+p); return nil }
func (r *recSystem) CopyExecutable(_, d string) error {
	r.calls = append(r.calls, "copy "+d)
	return nil
}
func (r *recSystem) WriteFile(p string, _ []byte, _ os.FileMode) error {
	r.calls = append(r.calls, "write "+p)
	return nil
}
func (r *recSystem) Service(a string, o svc.Options) error {
	r.calls = append(r.calls, "service "+a+" "+o.Name)
	return nil
}
func (r *recSystem) ServiceStatus(svc.Options) (string, error) { return "running", nil }

func withSystem(t *testing.T, privileged bool, input string) *recSystem {
	t.Helper()
	rec := &recSystem{privileged: privileged}
	oldNew, oldIn := newSystem, stdin
	newSystem = func(svc.Options) svc.System { return rec }
	stdin = strings.NewReader(input)
	t.Cleanup(func() { newSystem, stdin = oldNew, oldIn })
	return rec
}

func TestInstallDryRunShowsStepsAndChangesNothing(t *testing.T) {
	rec := withSystem(t, true, "")
	var out bytes.Buffer
	if code := run(context.Background(), []string{"install", "--dry-run"}, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if len(rec.calls) != 0 || !strings.Contains(out.String(), "Dry run: nothing was changed.") || !strings.Contains(out.String(), "1. ") {
		t.Errorf("calls %v, output %q", rec.calls, out.String())
	}
}

func TestInstallWithYesRunsAndExplainsTheNextStep(t *testing.T) {
	rec := withSystem(t, true, "")
	var out bytes.Buffer
	code := run(context.Background(), []string{"install", "--yes", "--listen", "127.0.0.1:9090", "--name", "spng-test"}, &out)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if !strings.Contains(strings.Join(rec.calls, "|"), "service start spng-test") {
		t.Errorf("calls %v", rec.calls)
	}
	if !strings.Contains(out.String(), "http://localhost:9090/setup") || !strings.Contains(out.String(), "setup-code") {
		t.Errorf("next steps missing: %q", out.String())
	}
}

func TestInstallAsksAndRespectsNo(t *testing.T) {
	rec := withSystem(t, true, "n\n")
	var out bytes.Buffer
	if code := run(context.Background(), []string{"install"}, &out); code == 0 {
		t.Error("a refusal must not count as success")
	}
	if len(rec.calls) != 0 || !strings.Contains(out.String(), "Nothing was changed") {
		t.Errorf("calls %v, output %q", rec.calls, out.String())
	}
	rec = withSystem(t, true, "yes\n")
	out.Reset()
	if code := run(context.Background(), []string{"install"}, &out); code != 0 || len(rec.calls) == 0 {
		t.Errorf("a yes must install: exit %d calls %v", code, rec.calls)
	}
}

func TestInstallWithoutPrivilegesExplainsWhatToDo(t *testing.T) {
	rec := withSystem(t, false, "y\n")
	var out bytes.Buffer
	if code := run(context.Background(), []string{"install", "--yes"}, &out); code == 0 {
		t.Error("must fail without privileges")
	}
	if len(rec.calls) != 0 || !strings.Contains(out.String(), "sudo") || !strings.Contains(out.String(), "Administrator") {
		t.Errorf("calls %v, output %q", rec.calls, out.String())
	}
}

func TestInstallRejectsBadOptionsReadably(t *testing.T) {
	withSystem(t, true, "")
	var out bytes.Buffer
	if code := run(context.Background(), []string{"install", "--yes", "--data-dir", "data"}, &out); code == 0 || !strings.Contains(out.String(), "absolute path") {
		t.Errorf("exit %d output %q", code, out.String())
	}
}

func TestUninstallStopsThenRemoves(t *testing.T) {
	rec := withSystem(t, true, "")
	var out bytes.Buffer
	if code := run(context.Background(), []string{"uninstall", "--yes"}, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if strings.Join(rec.calls, "|") != "service stop spng|service uninstall spng" {
		t.Errorf("calls %v", rec.calls)
	}
	if !strings.Contains(out.String(), "still there") {
		t.Errorf("the output must say what stays: %q", out.String())
	}
}

func TestStatusShowsState(t *testing.T) {
	withSystem(t, false, "")
	var out bytes.Buffer
	if code := run(context.Background(), []string{"status"}, &out); code != 0 || !strings.Contains(out.String(), "running") {
		t.Errorf("exit %d output %q", code, out.String())
	}
}
