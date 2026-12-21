package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/agent"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/svc"
	"github.com/brightcolor/spng/internal/trace"
)

// agentRequestTimeout limits one request of the agent to the server.
const agentRequestTimeout = 30 * time.Second

// agentStopWait is how long the service manager waits for the agent to hand over its last rounds.
const agentStopWait = 15 * time.Second

// agentBufferFile is the file in the data folder of an installed satellite for the rounds that wait for the server.
const agentBufferFile = "buffer.jsonl"

func init() {
	commands["satellite"] = command{summary: "measure from this machine for a Smokeping-ng server (run, install, uninstall, status, check)", run: agentCommand}
	// The satellite was called agent: services, scripts and notes that run `spng agent` keep working.
	commands["agent"] = command{run: agentCommand, hidden: true}
}

var agentCommands = map[string]command{
	"run":       {summary: "run the satellite in the foreground (or as the service)", run: agentRun},
	"install":   {summary: "install the satellite as a service of this machine", run: agentInstall},
	"uninstall": {summary: "remove the service of the satellite (program file and configuration stay)", run: agentUninstall},
	"status":    {summary: "show whether the service of the satellite is installed and running", run: agentStatus},
	"check":     {summary: "check the server, the token, the clock and pings, without changing anything", run: agentCheck},
}

func agentCommand(ctx context.Context, args []string, out io.Writer) int {
	if len(args) == 0 {
		agentUsage(out)
		return 2
	}
	cmd, ok := agentCommands[args[0]]
	if !ok {
		fmt.Fprintf(out, "Unknown command %q. Run one of the commands below.\n", "satellite "+args[0])
		agentUsage(out)
		return 2
	}
	return cmd.run(ctx, args[1:], out)
}

func agentUsage(out io.Writer) {
	fmt.Fprintln(out, "Usage: spng satellite <command>")
	names := make([]string, 0, len(agentCommands))
	for name := range agentCommands {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(out, "  %-10s %s\n", name, agentCommands[name].summary)
	}
}

// goos is the operating system the commands plan for; tests replace it.
var goos = runtime.GOOS

// pingCheck sends one ping to this machine, to learn whether the agent may send pings; tests replace it.
var pingCheck = func(ctx context.Context) error {
	p := probe.NewICMP()
	if c, ok := p.(io.Closer); ok {
		defer c.Close()
	}
	_, err := p.Run(ctx, "127.0.0.1", probe.Options{Count: 1, Timeout: time.Second})
	return err
}

// agentFlags are the settings of the agent on the command line; an empty value leaves the file and environment.
func agentFlags(fs *flag.FlagSet) (*agent.Config, *string) {
	var c agent.Config
	var allow string
	fs.StringVar(&c.Server, "server", "", "address of the Smokeping-ng server, for example https://spng.example.org")
	fs.StringVar(&c.Token, "token", "", "token of the satellite from the page Satellites of the server")
	fs.StringVar(&allow, "allow", "", "networks this satellite may measure, in CIDR notation and separated by commas; empty allows what the server allows")
	return &c, &allow
}

func withAllow(c agent.Config, allow string) agent.Config {
	if allow != "" {
		for _, part := range strings.Split(allow, ",") {
			if p := strings.TrimSpace(part); p != "" {
				c.Allow = append(c.Allow, p)
			}
		}
	}
	return c
}

func readAgentConfig(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("The satellite configuration %s cannot be read: %v. Check the path and the rights of the file.", path, err)
	}
	return string(b), nil
}

func agentRun(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("satellite run", flag.ContinueOnError)
	fs.SetOutput(out)
	configFile := fs.String("config", "", "configuration file of the satellite; settings from the environment and the command line win")
	serviceName := fs.String("service-name", svc.DefaultAgentName, "name the service manager knows this program by; set by spng satellite install")
	flags, allow := agentFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	text, err := readAgentConfig(*configFile)
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	cfg, err := agent.Parse(text, os.Getenv, withAllow(*flags, *allow))
	if err != nil {
		fmt.Fprintln(out, "The satellite could not start:", err)
		return 1
	}
	if svc.UnderServiceManager() {
		return svc.RunAsService(*serviceName, agentStopWait, func(c context.Context) int { return runAgent(c, cfg, out) })
	}
	return runAgent(ctx, cfg, out)
}

func runAgent(ctx context.Context, cfg agent.Config, out io.Writer) int {
	local, err := agent.LocalGuard(cfg.Allow)
	if err != nil {
		fmt.Fprintln(out, "The satellite could not start:", err)
		return 1
	}
	if err := pingCheck(ctx); errors.Is(err, probe.ErrNoPermission) {
		slog.Warn("This satellite may not send pings, so its ping checks leave gaps.", "problem", err.Error())
	}
	icmp := probe.NewICMP()
	if c, ok := icmp.(io.Closer); ok {
		defer c.Close()
	}
	probes := map[string]probe.Probe{"icmp": icmp, "tcp": probe.NewTCP(), "http": probe.NewHTTP(), "dns": probe.NewDNS(), "imap": probe.NewIMAP(), "jmap": probe.NewJMAP(), "pop3": probe.NewPOP3(), "smtp": probe.NewSMTP(), "ftp": probe.NewFTP(), "ssh": probe.NewSSH(), "sftp": probe.NewSFTP(), "redis": probe.NewRedis(), "postgres": probe.NewPostgres(), "mysql": probe.NewMySQL(), "ldap": probe.NewLDAP(), "ntp": probe.NewNTP(), "tls": probe.NewTLS(), "socket": probe.NewSocket()}
	client := agent.NewClient(cfg, version, agentRequestTimeout)
	runner := agent.NewRunner(client, probes, trace.NewRaw(), local, scheduler.RealClock{}, version)
	if cfg.Status != "" {
		runner.SetStatusFile(cfg.Status)
	}
	if cfg.Buffer != "" {
		runner.SetBufferFile(cfg.Buffer)
	}
	if !strings.HasPrefix(strings.ToLower(cfg.Server), "https://") {
		slog.Warn("This satellite reaches the server over plain http. The server keeps checks with credentials from it while its setting satellite.credentials_need_tls is on; use an https address of the server to run them.", "server", cfg.Server)
	}
	slog.Info("The Smokeping-ng satellite is running", "version", version, "server", cfg.Server)
	if err := runner.Run(ctx); err != nil {
		slog.Error("The satellite stopped because of a problem", "problem", err.Error())
		return 1
	}
	return 0
}

// agentOptionFlags are the places of the agent service, with the layout of this system as default.
func agentOptionFlags(fs *flag.FlagSet) *svc.Options {
	exe, _ := os.Executable()
	o := svc.DefaultAgentOptions(goos, exe, "")
	fs.StringVar(&o.Name, "name", o.Name, "name of the service")
	fs.StringVar(&o.BinDir, "bin-dir", o.BinDir, "folder the program file is copied to")
	fs.StringVar(&o.ConfigPath, "config", o.ConfigPath, "configuration file of the satellite (holds the token)")
	fs.StringVar(&o.User, "user", o.User, "account the service runs as; empty uses the system account")
	return &o
}

func agentInstall(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("satellite install", flag.ContinueOnError)
	fs.SetOutput(out)
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	dry := fs.Bool("dry-run", false, "only show what would be done")
	flags, allow := agentFlags(fs)
	o := agentOptionFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := agent.Parse("", func(string) string { return "" }, withAllow(*flags, *allow))
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	if _, err := agent.NewClient(cfg, version, agentRequestTimeout).Jobs(ctx); err != nil {
		fmt.Fprintln(out, "The satellite was not installed:", err)
		return 1
	}
	fmt.Fprintf(out, "The server accepts the token of this satellite (%s).\n", cfg.Server)
	switch err := pingCheck(ctx); {
	case err == nil:
		fmt.Fprintln(out, "Pings: this machine allows them.")
	case errors.Is(err, probe.ErrNoPermission):
		fmt.Fprintln(out, "Pings: this account may not send them, so ping checks would leave gaps.", err)
		if goos == "linux" {
			fmt.Fprintln(out, "The service itself gets the capability CAP_NET_RAW from systemd, so pings work there even without the change.")
		}
	default:
		fmt.Fprintln(out, "Pings: the test ping to this machine failed:", err)
	}
	if goos == "freebsd" && o.User == "" {
		fmt.Fprintln(out, "On FreeBSD the service runs as root, because only root may send pings there.")
	}
	cfg.Buffer = o.InDataDir(agentBufferFile)
	o.AgentConfig = cfg.Content()
	steps, err := svc.InstallPlan(*o)
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	printPlan(out, steps)
	if *dry {
		fmt.Fprintln(out, "Dry run: nothing was changed.")
		return 0
	}
	sys := newSystem(*o)
	if !sys.IsPrivileged() {
		fmt.Fprintln(out, svc.Execute(sys, nil, nil))
		return 1
	}
	if !*yes && !confirm(out, "Continue?") {
		fmt.Fprintln(out, "Cancelled. Nothing was changed.")
		return 1
	}
	if err := svc.Execute(sys, steps, out); err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	fmt.Fprintln(out, "\nThe satellite is installed and running. Its card on the page Satellites of the server shows its last contact.")
	return 0
}

func agentUninstall(_ context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("satellite uninstall", flag.ContinueOnError)
	fs.SetOutput(out)
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	dry := fs.Bool("dry-run", false, "only show what would be done")
	o := agentOptionFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	steps := svc.UninstallPlan(*o)
	printPlan(out, steps)
	if *dry {
		fmt.Fprintln(out, "Dry run: nothing was changed.")
		return 0
	}
	sys := newSystem(*o)
	if !sys.IsPrivileged() {
		fmt.Fprintln(out, svc.Execute(sys, nil, nil))
		return 1
	}
	if !*yes && !confirm(out, "Continue?") {
		fmt.Fprintln(out, "Cancelled. Nothing was changed.")
		return 1
	}
	if err := svc.Execute(sys, steps, out); err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	fmt.Fprintf(out, "\nThe service %q is removed. The program file and %s are still there; delete the configuration, it holds the token.\n", o.Name, o.ConfigPath)
	return 0
}

func agentStatus(_ context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("satellite status", flag.ContinueOnError)
	fs.SetOutput(out)
	o := agentOptionFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	state, err := newSystem(*o).ServiceStatus(*o)
	if err != nil {
		fmt.Fprintf(out, "The state of the service %q could not be read: %v. Try again with administrator rights.\n", o.Name, err)
		return 1
	}
	fmt.Fprintf(out, "Service %q: %s\n", o.Name, state)
	return 0
}
