// Command spng is the Smokeping-ng server and agent.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"syscall"
)

// version is set at build time with -ldflags "-X main.version=1.2.3".
var version = "dev"

// command is one subcommand of spng.
type command struct {
	summary string
	run     func(ctx context.Context, args []string, out io.Writer) int
	hidden  bool // runs, but the usage does not list it: a former name of another command
}

// commands lists every subcommand. Later stages register more entries.
var commands = map[string]command{
	"version": {
		summary: "print the version",
		run: func(_ context.Context, _ []string, out io.Writer) int {
			fmt.Fprintln(out, version)
			return 0
		},
	},
	"serve":      {summary: "run the server (web interface, API and measurements)", run: serve},
	"backup":     {summary: "copy the database and the key file into the folder of the setting backup.dir", run: backupNow},
	"setup-code": {summary: "print the one-time code for the first-run setup", run: setupCode},
	"totp-reset": {summary: "turn two-step sign-in off for an account that lost its app", run: totpReset},
}

// run dispatches args to a subcommand and returns the process exit code.
func run(ctx context.Context, args []string, out io.Writer) int {
	if len(args) == 0 {
		usage(out)
		return 2
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(out, "Unknown command %q. Run one of the commands below.\n", args[0])
		usage(out)
		return 2
	}
	return cmd.run(ctx, args[1:], out)
}

// usage prints the usage line and the list of subcommands.
func usage(out io.Writer) {
	fmt.Fprintln(out, "Usage: spng <command>")
	names := make([]string, 0, len(commands))
	for name, c := range commands {
		if !c.hidden {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(out, "  %-10s %s\n", name, commands[name].summary)
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	code := run(ctx, os.Args[1:], os.Stdout)
	stop()
	os.Exit(code)
}
