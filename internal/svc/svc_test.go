package svc

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
)

type call struct{ op, arg string }

type fakeSystem struct {
	privileged bool
	files      map[string]bool
	users      map[string]bool
	calls      []call
	failOn     string
	written    map[string]string
	modes      map[string]os.FileMode
}

func newFake() *fakeSystem {
	return &fakeSystem{privileged: true, files: map[string]bool{}, users: map[string]bool{}, written: map[string]string{}, modes: map[string]os.FileMode{}}
}

func (f *fakeSystem) rec(op, arg string) error {
	f.calls = append(f.calls, call{op, arg})
	if f.failOn == op {
		return errors.New("boom")
	}
	return nil
}
func (f *fakeSystem) IsPrivileged() bool                   { return f.privileged }
func (f *fakeSystem) FileExists(p string) bool             { return f.files[p] }
func (f *fakeSystem) UserExists(n string) bool             { return f.users[n] }
func (f *fakeSystem) CopyExecutable(src, dst string) error { return f.rec("copy", src+" -> "+dst) }
func (f *fakeSystem) MkdirAll(p, owner string, mode os.FileMode) error {
	return f.rec("mkdir", fmt.Sprintf("%s owner=%s mode=%#o", p, owner, mode))
}
func (f *fakeSystem) AddUser(n, home string) error { f.users[n] = true; return f.rec("adduser", n) }
func (f *fakeSystem) Chown(p, owner string) error  { return f.rec("chown", p+" owner="+owner) }
func (f *fakeSystem) WriteFile(p string, data []byte, mode os.FileMode) error {
	f.written[p] = string(data)
	f.modes[p] = mode
	f.files[p] = true
	return f.rec("write", p)
}
func (f *fakeSystem) Service(action string, o Options) error  { return f.rec("service-"+action, o.Name) }
func (f *fakeSystem) ServiceStatus(o Options) (string, error) { return "running", nil }

func ops(f *fakeSystem) []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, c.op)
	}
	return out
}

func TestDefaultOptionsDependOnTheSystem(t *testing.T) {
	l := DefaultOptions("linux", "/tmp/spng")
	if l.BinDir != "/usr/local/bin" || l.ConfigPath != "/etc/spng/spng.conf" || l.DataDir != "/var/lib/spng" || l.User != "spng" {
		t.Errorf("linux defaults: %+v", l)
	}
	w := DefaultOptions("windows", `C:\dl\spng.exe`)
	if w.User != "" || !strings.Contains(w.DataDir, "Smokeping-ng") {
		t.Errorf("windows defaults: %+v", w)
	}
	if def, _ := config.Lookup("server.listen"); l.Listen != def.Default {
		t.Errorf("the listen address must follow the setting default %q, got %q", def.Default, l.Listen)
	}
}

func TestValidateExplainsProblems(t *testing.T) {
	o := DefaultOptions("linux", "/tmp/spng")
	o.Name = "bad name!"
	if err := o.Validate(); err == nil || !strings.Contains(err.Error(), "service name") {
		t.Errorf("name: %v", err)
	}
	o = DefaultOptions("linux", "/tmp/spng")
	o.DataDir = "relative/dir"
	if err := o.Validate(); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Errorf("relative path: %v", err)
	}
	o = DefaultOptions("linux", "/tmp/spng")
	o.Listen = "nonsense"
	if err := o.Validate(); err == nil || !strings.Contains(err.Error(), "server.listen") {
		t.Errorf("listen: %v", err)
	}
	if err := DefaultOptions("linux", "/tmp/spng").Validate(); err != nil {
		t.Errorf("defaults must be valid: %v", err)
	}
}

func TestInstallPlanLinuxStepsInOrder(t *testing.T) {
	o := DefaultOptions("linux", "/tmp/spng")
	steps, err := InstallPlan(o)
	if err != nil {
		t.Fatal(err)
	}
	f := newFake()
	if err := Execute(f, steps, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"adduser", "mkdir", "mkdir", "copy", "write", "service-install", "service-start"}
	got := ops(f)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("order = %v, want %v", got, want)
	}
	conf := f.written[o.ConfigPath]
	if !strings.Contains(conf, "data.dir = /var/lib/spng") || !strings.Contains(conf, "server.listen = ") {
		t.Errorf("config content: %q", conf)
	}
	if _, err := config.Load(writeTemp(t, conf), func(string) string { return "" }, nil); err != nil {
		t.Errorf("the generated configuration must be loadable: %v", err)
	}
}

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := t.TempDir() + "/spng.conf"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInstallPlanUsesNonDefaultValues(t *testing.T) {
	o := DefaultOptions("linux", "/opt/dl/spng")
	o.Name, o.BinDir, o.DataDir, o.ConfigPath, o.Listen, o.User = "spng2", "/opt/bin", "/srv/spng-data", "/srv/spng.conf", "127.0.0.1:9000", "monitor"
	steps, err := InstallPlan(o)
	if err != nil {
		t.Fatal(err)
	}
	f := newFake()
	if err := Execute(f, steps, nil); err != nil {
		t.Fatal(err)
	}
	joined := fmt.Sprint(f.calls)
	for _, want := range []string{"/opt/dl/spng -> /opt/bin/spng", "/srv/spng-data owner=monitor", "adduser monitor", "service-install spng2"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %v", want, f.calls)
		}
	}
	if conf := f.written["/srv/spng.conf"]; !strings.Contains(conf, "server.listen = 127.0.0.1:9000") || !strings.Contains(conf, "data.dir = /srv/spng-data") {
		t.Errorf("config: %q", conf)
	}
}

func TestInstallKeepsAnExistingConfigurationAndUser(t *testing.T) {
	o := DefaultOptions("linux", "/tmp/spng")
	steps, _ := InstallPlan(o)
	f := newFake()
	f.files[o.ConfigPath] = true
	f.users[o.User] = true
	if err := Execute(f, steps, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if c.op == "write" || c.op == "adduser" {
			t.Errorf("an existing %s must be kept, got call %v", c.op, c)
		}
	}
}

func TestWindowsPlanHasNoUserStep(t *testing.T) {
	steps, err := InstallPlan(DefaultOptions("windows", `C:\dl\spng.exe`))
	if err != nil {
		t.Fatal(err)
	}
	f := newFake()
	if err := Execute(f, steps, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if c.op == "adduser" {
			t.Error("Windows services run as the system account; no user is created")
		}
	}
}

func TestExecuteNeedsPrivilegesAndSaysHow(t *testing.T) {
	f := newFake()
	f.privileged = false
	steps, _ := InstallPlan(DefaultOptions("linux", "/tmp/spng"))
	err := Execute(f, steps, nil)
	var ae *apperr.Error
	if !errors.As(err, &ae) || !strings.Contains(ae.Hint, "sudo") {
		t.Fatalf("want a readable error with the sudo hint, got %v", err)
	}
	if len(f.calls) != 0 {
		t.Error("nothing may run without privileges")
	}
	w := newFake()
	w.privileged = false
	wsteps, _ := InstallPlan(DefaultOptions("windows", `C:\x\spng.exe`))
	if err := Execute(w, wsteps, nil); err == nil || !strings.Contains(err.Error(), "Administrator") {
		t.Errorf("Windows hint: %v", err)
	}
}

func TestExecuteStopsAtTheFailingStepAndNamesIt(t *testing.T) {
	f := newFake()
	f.failOn = "copy"
	steps, _ := InstallPlan(DefaultOptions("linux", "/tmp/spng"))
	err := Execute(f, steps, nil)
	if err == nil || !strings.Contains(err.Error(), "Copy") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error = %v", err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c.op, "service-") {
			t.Error("the service must not be registered after a failed step")
		}
	}
}

func TestDescribeListsEveryStepWithoutRunning(t *testing.T) {
	steps, _ := InstallPlan(DefaultOptions("linux", "/tmp/spng"))
	lines := Describe(steps)
	if len(lines) != len(steps) || len(lines) < 6 {
		t.Fatalf("lines = %v", lines)
	}
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			t.Error("empty description")
		}
	}
}

func TestUninstallPlanStopsBeforeRemoving(t *testing.T) {
	o := DefaultOptions("linux", "/tmp/spng")
	steps := UninstallPlan(o)
	f := newFake()
	if err := Execute(f, steps, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(ops(f), ",") != "service-stop,service-uninstall" {
		t.Errorf("order = %v", ops(f))
	}
}

func TestSystemdScriptCarriesHardeningAndTheDataDir(t *testing.T) {
	o := DefaultOptions("linux", "/tmp/spng")
	o.DataDir = "/srv/data"
	s := systemdScript(o)
	for _, want := range []string{"AmbientCapabilities=CAP_NET_RAW", "ReadWritePaths=/srv/data", "NoNewPrivileges=true", "Restart=on-failure", "ProtectSystem=strict"} {
		if !strings.Contains(s, want) {
			t.Errorf("unit lacks %q", want)
		}
	}
}

func TestInstallPlanForAgent(t *testing.T) {
	o := DefaultAgentOptions("linux", "/tmp/spng", "server = https://spng.example.org\ntoken = spng_x\n")
	if o.Name != "spng-satellite" || o.ConfigPath != "/etc/spng/satellite.conf" || o.DataDir != "/var/lib/spng-satellite" || o.User != "spng" {
		t.Fatalf("defaults = %+v", o)
	}
	if got := strings.Join(o.Arguments(), " "); got != "satellite run --config /etc/spng/satellite.conf --service-name spng-satellite" {
		t.Errorf("arguments = %q", got)
	}
	steps, err := InstallPlan(o)
	if err != nil {
		t.Fatal(err)
	}
	f := newFake()
	f.files[o.ConfigPath] = true // a configuration from an earlier install is replaced, so a new token arrives
	if err := Execute(f, steps, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"adduser", "mkdir", "mkdir", "copy", "write", "chown", "service-install", "service-start"}
	if got := ops(f); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("order = %v, want %v", got, want)
	}
	if !strings.Contains(f.written[o.ConfigPath], "token = spng_x") || f.modes[o.ConfigPath] != 0o600 {
		t.Errorf("config %q with mode %o, want the token readable for the owner only", f.written[o.ConfigPath], f.modes[o.ConfigPath])
	}
	server := DefaultOptions("linux", "/tmp/spng")
	if got := strings.Join(server.Arguments(), " "); got != "serve --config /etc/spng/spng.conf --service-name spng" {
		t.Errorf("server arguments = %q", got)
	}
	w := DefaultAgentOptions("windows", `C:\dl\spng.exe`, "")
	if !strings.HasSuffix(w.ConfigPath, `\Smokeping-ng\satellite.conf`) || w.Name != "spng-satellite" {
		t.Errorf("windows = %+v", w)
	}
}

// A machine with a satellite from the time it was called agent keeps its service, so a second installation replaces
// that one and does not start a second service beside it.
func TestInstallPlanForAgentKeepsTheFormerLayout(t *testing.T) {
	was := fileExists
	t.Cleanup(func() { fileExists = was })
	fileExists = func(path string) bool { return path == "/etc/spng/agent.conf" }
	o := DefaultAgentOptions("linux", "/tmp/spng", "")
	if o.Name != "spng-agent" || o.ConfigPath != "/etc/spng/agent.conf" || o.DataDir != "/var/lib/spng-agent" {
		t.Fatalf("former layout = %+v", o)
	}
	if got := strings.Join(o.Arguments(), " "); got != "satellite run --config /etc/spng/agent.conf --service-name spng-agent" {
		t.Errorf("arguments = %q", got)
	}
}

func TestFreeBSDServicesRunAsRoot(t *testing.T) {
	for _, o := range []Options{DefaultOptions("freebsd", "/tmp/spng"), DefaultAgentOptions("freebsd", "/tmp/spng", "")} {
		if o.User != "" {
			t.Errorf("%s on freebsd runs as %q; FreeBSD lets only root send pings", o.Name, o.User)
		}
		if o.Agent {
			o.AgentConfig = "server = https://spng.example.org\ntoken = spng_test\n"
		}
		steps, err := InstallPlan(o)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range steps {
			if strings.Contains(s.Description, "system user") {
				t.Errorf("plan creates a user on freebsd: %q", s.Description)
			}
		}
	}
	if l := DefaultOptions("linux", "/tmp/spng"); l.User != "spng" {
		t.Errorf("linux keeps the user spng, got %q", l.User)
	}
}

// mkdirArgs returns the recorded mkdir calls by folder.
func mkdirArgs(f *fakeSystem) map[string]string {
	out := map[string]string{}
	for _, c := range f.calls {
		if c.op == "mkdir" {
			path, rest, _ := strings.Cut(c.arg, " ")
			out[path] = rest
		}
	}
	return out
}

func TestInstallPlanConfigFolderStaysOpenForTheServiceUser(t *testing.T) {
	for _, o := range []Options{DefaultOptions("linux", "/tmp/spng"), DefaultAgentOptions("linux", "/tmp/spng", "server = x\n")} {
		steps, err := InstallPlan(o)
		if err != nil {
			t.Fatal(err)
		}
		f := newFake()
		if err := Execute(f, steps, nil); err != nil {
			t.Fatal(err)
		}
		got := mkdirArgs(f)
		if want := "owner= mode=0755"; got["/etc/spng"] != want {
			t.Errorf("%s: configuration folder = %q, want %q (the service user %s must be able to enter it)", o.Name, got["/etc/spng"], want, o.User)
		}
		if want := "owner=spng mode=0750"; got[o.DataDir] != want {
			t.Errorf("%s: data folder = %q, want %q", o.Name, got[o.DataDir], want)
		}
	}
}

func TestInstallPlanUsesTheFolderModesOfTheOptions(t *testing.T) {
	o := DefaultOptions("linux", "/tmp/spng")
	o.DataDirMode, o.ConfigDirMode = 0o700, 0o711
	steps, err := InstallPlan(o)
	if err != nil {
		t.Fatal(err)
	}
	f := newFake()
	if err := Execute(f, steps, nil); err != nil {
		t.Fatal(err)
	}
	got := mkdirArgs(f)
	if got["/etc/spng"] != "owner= mode=0711" || got["/var/lib/spng"] != "owner=spng mode=0700" {
		t.Errorf("mkdir calls = %v", got)
	}
}

func TestValidateRefusesAConfigFolderTheServiceUserCannotEnter(t *testing.T) {
	o := DefaultOptions("linux", "/tmp/spng")
	o.ConfigDirMode = 0o750
	err := o.Validate()
	if err == nil || !strings.Contains(err.Error(), "/etc/spng") {
		t.Fatalf("Validate() = %v, want an error naming the configuration folder", err)
	}
	o.User = "" // a service that runs as root reaches every folder
	if err := o.Validate(); err != nil {
		t.Errorf("Validate() without a service user = %v", err)
	}
}

func TestInDataDirFollowsTheSystem(t *testing.T) {
	if got := (Options{GOOS: "linux", DataDir: "/var/lib/x"}).InDataDir("a"); got != "/var/lib/x/a" {
		t.Errorf("linux: %q", got)
	}
	if got := (Options{GOOS: "windows", DataDir: `C:\x`}).InDataDir("a"); got != `C:\x\a` {
		t.Errorf("windows: %q", got)
	}
}
