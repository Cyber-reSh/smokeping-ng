// Package svc installs, removes and runs Smokeping-ng as an operating system service.
//
// The steps are built as a plan first (InstallPlan, UninstallPlan), so that they can be shown before they run
// (--dry-run) and tested without touching the machine. System is the thin layer that really changes it.
package svc

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
)

// DefaultName is the service name when none is given.
const DefaultName = "spng"

// Options describes one installation. Every value except the folder modes can be changed with a flag of
// `spng install`; the modes have their defaults in DefaultOptions.
type Options struct {
	GOOS       string
	Name       string // service name
	BinDir     string // folder the program file is copied to
	ConfigPath string // configuration file the service reads
	DataDir    string // database folder
	Listen     string // value of the setting server.listen
	User       string // account the service runs as; empty means the system account (root, LocalSystem)
	Exe        string // the running program file, which is copied

	// DataDirMode is the mode of the data folder, which belongs to User. ConfigDirMode is the mode of the
	// configuration folder, which stays with the installing account: User must be able to enter it.
	DataDirMode   os.FileMode
	ConfigDirMode os.FileMode

	// Agent installs spng agent run in place of the server; AgentConfig is its configuration file, written on
	// every installation (so that a new token arrives) and readable for the service account only.
	Agent       bool
	AgentConfig string
}

// Default folder modes. The configuration folder must stay open for the service account, which owns
// neither it nor its parent; secrets inside it are protected by the mode of the file itself (0600).
const (
	DefaultDataDirMode   os.FileMode = 0o750
	DefaultConfigDirMode os.FileMode = 0o755
)

// DefaultAgentName is the service name of a satellite when none is given. The program calls the satellite an agent
// inside (the Agent options, the package agent); the name on the machine follows the name in the interface.
const DefaultAgentName = "spng-satellite"

// legacyAgentName is the service name a satellite had while it was called agent.
const legacyAgentName = "spng-agent"

// fileExists tells whether a file is there; a test replaces it.
var fileExists = func(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// DefaultAgentOptions returns the usual layout of a satellite on the given operating system. A machine that already
// has a satellite under the former name keeps that service, configuration and data folder, so a second installation
// (for example with a new token) replaces it and does not start a second service next to it.
func DefaultAgentOptions(goos, exe, config string) Options {
	o := DefaultOptions(goos, exe)
	o.Name, o.Agent, o.AgentConfig, o.Listen = DefaultAgentName, true, config, ""
	var legacyConf string
	switch goos {
	case "windows":
		data := firstNonEmpty(os.Getenv("ProgramData"), `C:\ProgramData`)
		o.ConfigPath, o.DataDir = data+`\Smokeping-ng\satellite.conf`, data+`\Smokeping-ng\satellite`
		legacyConf = data + `\Smokeping-ng\agent.conf`
		if fileExists(legacyConf) {
			o.Name, o.ConfigPath, o.DataDir = legacyAgentName, legacyConf, data+`\Smokeping-ng\agent`
		}
	case "darwin":
		o.ConfigPath, o.DataDir = "/usr/local/etc/spng/satellite.conf", "/usr/local/var/spng-satellite"
		if fileExists("/usr/local/etc/spng/agent.conf") {
			o.Name, o.ConfigPath, o.DataDir = legacyAgentName, "/usr/local/etc/spng/agent.conf", "/usr/local/var/spng-agent"
		}
	default:
		o.ConfigPath, o.DataDir = "/etc/spng/satellite.conf", "/var/lib/spng-satellite"
		if fileExists("/etc/spng/agent.conf") {
			o.Name, o.ConfigPath, o.DataDir = legacyAgentName, "/etc/spng/agent.conf", "/var/lib/spng-agent"
		}
	}
	return o
}

// Arguments are the command line the service manager starts the program with.
func (o Options) Arguments() []string {
	if o.Agent {
		return []string{"satellite", "run", "--config", o.ConfigPath, "--service-name", o.Name}
	}
	return []string{"serve", "--config", o.ConfigPath, "--service-name", o.Name}
}

// DefaultOptions returns the usual layout of the given operating system.
func DefaultOptions(goos, exe string) Options {
	listen := ":8080"
	if s, ok := config.Lookup("server.listen"); ok {
		listen = s.Default
	}
	o := Options{GOOS: goos, Name: DefaultName, Listen: listen, Exe: exe, DataDirMode: DefaultDataDirMode, ConfigDirMode: DefaultConfigDirMode}
	switch goos {
	case "windows":
		programs := firstNonEmpty(os.Getenv("ProgramFiles"), `C:\Program Files`)
		data := firstNonEmpty(os.Getenv("ProgramData"), `C:\ProgramData`)
		o.BinDir = programs + `\Smokeping-ng`
		o.ConfigPath = data + `\Smokeping-ng\spng.conf`
		o.DataDir = data + `\Smokeping-ng\data`
	case "darwin":
		o.BinDir, o.ConfigPath, o.DataDir = "/usr/local/bin", "/usr/local/etc/spng/spng.conf", "/usr/local/var/spng"
	case "freebsd":
		// FreeBSD lets only root send pings: it has neither unprivileged ICMP sockets nor a capability for raw
		// sockets, so the service runs as root there.
		o.BinDir, o.ConfigPath, o.DataDir = "/usr/local/bin", "/etc/spng/spng.conf", "/var/lib/spng"
	default:
		o.BinDir, o.ConfigPath, o.DataDir = "/usr/local/bin", "/etc/spng/spng.conf", "/var/lib/spng"
		o.User = "spng"
	}
	return o
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

var (
	namePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,40}$`)
	userPattern = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
)

func isAbs(goos, p string) bool {
	if goos == "windows" {
		return (len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')) || strings.HasPrefix(p, `\\`)
	}
	return strings.HasPrefix(p, "/")
}

// Validate checks the options and explains what to change.
func (o Options) Validate() error {
	bad := func(msg, hint string) error { return apperr.New("invalid_install_option", msg, hint) }
	if !namePattern.MatchString(o.Name) {
		return bad(fmt.Sprintf("The service name %q is not usable.", o.Name), "Use letters, digits, dots, dashes and underscores, starting with a letter, for example spng.")
	}
	if o.User != "" && !userPattern.MatchString(o.User) {
		return bad(fmt.Sprintf("The user name %q is not usable.", o.User), "Use lower-case letters, digits, dashes and underscores, for example spng.")
	}
	for label, p := range map[string]string{"program folder (--bin-dir)": o.BinDir, "configuration file (--config)": o.ConfigPath, "data folder (--data-dir)": o.DataDir} {
		if !isAbs(o.GOOS, p) {
			return bad(fmt.Sprintf("The %s %q is not an absolute path.", label, p), "Write the complete path, starting at the root of the drive or the file system.")
		}
	}
	if o.User != "" && o.GOOS != "windows" && o.ConfigDirMode&0o001 == 0 {
		dir := parentDir(o.GOOS, o.ConfigPath)
		return bad(fmt.Sprintf("The service account %s could not enter the configuration folder %s with mode %#o.", o.User, dir, o.ConfigDirMode),
			"Give the configuration folder a mode that lets others enter it, such as 0755. The files inside keep their own modes.")
	}
	if o.Agent {
		return nil
	}
	if err := config.Validate("server.listen", o.Listen); err != nil {
		return bad(fmt.Sprintf("The listen address %q is not valid (setting server.listen).", o.Listen), "Use host:port such as 0.0.0.0:8080 or :8080.")
	}
	return nil
}

// InstalledExe is the full path of the installed program file.
func (o Options) InstalledExe() string {
	name := "spng"
	if o.GOOS == "windows" {
		return o.BinDir + `\` + name + ".exe"
	}
	return o.BinDir + "/" + name
}

// InDataDir is the full path of a file in the data folder.
func (o Options) InDataDir(name string) string {
	if o.GOOS == "windows" {
		return o.DataDir + `\` + name
	}
	return o.DataDir + "/" + name
}

func parentDir(goos, p string) string {
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	if i := strings.LastIndex(p, sep); i > 0 {
		return p[:i]
	}
	return p
}

// ConfigContent is the configuration file written on a first installation.
func (o Options) ConfigContent() string {
	return fmt.Sprintf("# Smokeping-ng configuration. One setting per line as key = value.\n"+
		"# More settings can be changed in the web interface under Settings; values saved there win over this file.\n"+
		"data.dir = %s\nserver.listen = %s\n", o.DataDir, o.Listen)
}

// System is everything the steps change on the machine.
type System interface {
	IsPrivileged() bool
	FileExists(path string) bool
	UserExists(name string) bool
	AddUser(name, home string) error
	MkdirAll(path, owner string, mode os.FileMode) error
	Chown(path, owner string) error
	CopyExecutable(src, dst string) error
	WriteFile(path string, data []byte, mode os.FileMode) error
	// Service runs one of install, start, stop, uninstall.
	Service(action string, o Options) error
	ServiceStatus(o Options) (string, error)
}

// Step is one visible action of an installation or removal.
type Step struct {
	Description string
	run         func(System) error
}

// InstallPlan lists what `spng install` does. Running it again updates the program file and the service
// definition and keeps the configuration and the data.
func InstallPlan(o Options) ([]Step, error) {
	if o.DataDirMode == 0 {
		o.DataDirMode = DefaultDataDirMode
	}
	if o.ConfigDirMode == 0 {
		o.ConfigDirMode = DefaultConfigDirMode
	}
	if err := o.Validate(); err != nil {
		return nil, err
	}
	var steps []Step
	if o.User != "" {
		steps = append(steps, Step{fmt.Sprintf("Create the system user %q for the service (kept if it exists)", o.User), func(s System) error {
			if s.UserExists(o.User) {
				return nil
			}
			return s.AddUser(o.User, o.DataDir)
		}})
	}
	steps = append(steps,
		Step{fmt.Sprintf("Create the data folder %s", o.DataDir), func(s System) error { return s.MkdirAll(o.DataDir, o.User, o.DataDirMode) }},
		Step{fmt.Sprintf("Create the configuration folder %s", parentDir(o.GOOS, o.ConfigPath)), func(s System) error {
			return s.MkdirAll(parentDir(o.GOOS, o.ConfigPath), "", o.ConfigDirMode)
		}},
		Step{fmt.Sprintf("Copy the program file to %s", o.InstalledExe()), func(s System) error { return s.CopyExecutable(o.Exe, o.InstalledExe()) }},
	)
	if o.Agent {
		reader := firstNonEmpty(o.User, "the system account")
		steps = append(steps,
			Step{fmt.Sprintf("Write the satellite configuration %s with the server and the token, readable for %s only", o.ConfigPath, reader), func(s System) error {
				return s.WriteFile(o.ConfigPath, []byte(o.AgentConfig), 0o600)
			}},
			Step{fmt.Sprintf("Give the satellite configuration to %s", reader), func(s System) error { return s.Chown(o.ConfigPath, o.User) }},
		)
	} else {
		steps = append(steps, Step{fmt.Sprintf("Write the configuration file %s (kept if it exists)", o.ConfigPath), func(s System) error {
			if s.FileExists(o.ConfigPath) {
				return nil
			}
			return s.WriteFile(o.ConfigPath, []byte(o.ConfigContent()), 0o644)
		}})
	}
	steps = append(steps,
		Step{fmt.Sprintf("Register the service %q", o.Name), func(s System) error { return s.Service("install", o) }},
		Step{fmt.Sprintf("Start the service %q", o.Name), func(s System) error { return s.Service("start", o) }},
	)
	return steps, nil
}

// UninstallPlan lists what `spng uninstall` does. The program file, the configuration and the data stay.
func UninstallPlan(o Options) []Step {
	return []Step{
		{fmt.Sprintf("Stop the service %q", o.Name), func(s System) error { return s.Service("stop", o) }},
		{fmt.Sprintf("Remove the service %q (program file, configuration and data stay)", o.Name), func(s System) error { return s.Service("uninstall", o) }},
	}
}

// Describe returns the description of every step, one line each.
func Describe(steps []Step) []string {
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.Description
	}
	return out
}

// Execute runs the steps in order. It first checks the privileges, because a half-finished installation is
// worse than none. Progress goes to out when it is not nil.
func Execute(sys System, steps []Step, out io.Writer) error {
	if !sys.IsPrivileged() {
		return apperr.New("not_privileged", "This command changes the system and needs administrator rights.",
			"Run it as root (for example with sudo) or, on Windows, from a terminal started with Run as Administrator.")
	}
	for i, st := range steps {
		if out != nil {
			fmt.Fprintf(out, "[%d/%d] %s\n", i+1, len(steps), st.Description)
		}
		if err := st.run(sys); err != nil {
			return apperr.New("step_failed", fmt.Sprintf("Step %d failed: %s: %v.", i+1, st.Description, err),
				"Fix the cause named above and run the command again. Steps that are already done are kept or repeated safely.")
		}
	}
	return nil
}
