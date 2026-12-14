package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/svc"
)

// stdin is where confirmations are read from; tests replace it.
var stdin io.Reader = os.Stdin

// newSystem returns the object that changes the machine; tests replace it.
var newSystem = func(o svc.Options) svc.System { return svc.NewOSSystem(o) }

func init() {
	commands["install"] = command{summary: "install Smokeping-ng as a service of this machine", run: install}
	commands["uninstall"] = command{summary: "remove the service (program file, configuration and data stay)", run: uninstall}
	commands["status"] = command{summary: "show whether the service is installed and running", run: serviceStatus}
}

func optionFlags(fs *flag.FlagSet) *svc.Options {
	exe, _ := os.Executable()
	o := svc.DefaultOptions(runtime.GOOS, exe)
	fs.StringVar(&o.Name, "name", o.Name, "name of the service")
	fs.StringVar(&o.BinDir, "bin-dir", o.BinDir, "folder the program file is copied to")
	fs.StringVar(&o.ConfigPath, "config", o.ConfigPath, "configuration file the service reads (created if missing)")
	fs.StringVar(&o.DataDir, "data-dir", o.DataDir, "folder for the database")
	fs.StringVar(&o.Listen, "listen", o.Listen, "address the web interface listens on (setting server.listen)")
	fs.StringVar(&o.User, "user", o.User, "account the service runs as; empty uses the system account")
	return &o
}

func confirm(out io.Writer, question string) bool {
	fmt.Fprintf(out, "%s [y/N] ", question)
	line, _ := bufio.NewReader(stdin).ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}

func printPlan(out io.Writer, steps []svc.Step) {
	fmt.Fprintln(out, "Smokeping-ng will do the following:")
	for i, line := range svc.Describe(steps) {
		fmt.Fprintf(out, "  %d. %s\n", i+1, line)
	}
}

func install(_ context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(out)
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	dry := fs.Bool("dry-run", false, "only show what would be done")
	o := optionFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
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
		fmt.Fprintln(out, svc.Execute(sys, nil, nil)) // prints the readable privileges message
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
	port := "8080"
	if _, p, err := net.SplitHostPort(o.Listen); err == nil && p != "" {
		port = p
	}
	fmt.Fprintf(out, "\nSmokeping-ng is installed and running.\nNext:\n  1. Open http://localhost:%s/setup in a browser (replace localhost with the name of this machine when you open it from elsewhere).\n", port)
	if o.User != "" {
		fmt.Fprintf(out, "  2. Show the setup code with: sudo -u %s %s setup-code --config %s\n", o.User, o.InstalledExe(), o.ConfigPath)
	} else {
		fmt.Fprintf(out, "  2. Show the setup code with: %s setup-code --config %s\n", o.InstalledExe(), o.ConfigPath)
	}
	return 0
}

func uninstall(_ context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(out)
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	dry := fs.Bool("dry-run", false, "only show what would be done")
	o := optionFlags(fs)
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
	fmt.Fprintf(out, "\nThe service %q is removed. The program file, %s and the data in %s are still there; delete them if you no longer need them.\n", o.Name, o.ConfigPath, o.DataDir)
	return 0
}

func serviceStatus(_ context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(out)
	o := optionFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	state, err := newSystem(*o).ServiceStatus(*o)
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			fmt.Fprintf(out, "The state of the service %q could not be read (%v). Try again with administrator rights.\n", o.Name, err)
		} else {
			fmt.Fprintf(out, "The state of the service %q could not be read: %v. Try again with administrator rights.\n", o.Name, err)
		}
		return 1
	}
	fmt.Fprintf(out, "Service %q: %s\n", o.Name, state)
	return 0
}
