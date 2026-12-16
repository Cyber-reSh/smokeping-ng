package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/agent"
	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/probe"
)

// checkResult is one line of spng agent check.
type checkResult struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

type checkReport struct {
	OK     bool          `json:"ok"`
	Checks []checkResult `json:"checks"`
}

func passed(name, msg string) checkResult { return checkResult{Name: name, OK: true, Message: msg} }

func failed(name string, err error) checkResult {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return checkResult{Name: name, Message: ae.Message, Hint: ae.Hint}
	}
	return checkResult{Name: name, Message: err.Error()}
}

func skipped(name, why string) checkResult {
	return checkResult{Name: name, Skipped: true, Message: why}
}

// agentCheck runs the checks an agent needs to work, in a fixed order: configuration, server, token, clock, ping.
// It changes nothing. Server checks after a failed configuration or an unreachable server are skipped.
func agentCheck(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("agent check", flag.ContinueOnError)
	fs.SetOutput(out)
	configFile := fs.String("config", "", "configuration file of the agent; settings from the environment and the command line win")
	asJSON := fs.Bool("json", false, "print the result as JSON, for other programs such as the OPNsense plugin")
	flags, allow := agentFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var rep checkReport
	text, err := readAgentConfig(*configFile)
	var cfg agent.Config
	if err == nil {
		cfg, err = agent.Parse(text, os.Getenv, withAllow(*flags, *allow))
	}
	if err != nil {
		rep.Checks = append(rep.Checks, failed("config", err))
		why := "Not checked, because the configuration is not complete."
		rep.Checks = append(rep.Checks, skipped("server", why), skipped("token", why), skipped("clock", why))
	} else {
		rep.Checks = append(rep.Checks, passed("config", "The configuration is complete."))
		rep.Checks = append(rep.Checks, serverChecks(ctx, cfg)...)
	}
	rep.Checks = append(rep.Checks, pingResult(ctx))
	rep.OK = true
	for _, c := range rep.Checks {
		if !c.OK {
			rep.OK = false
		}
	}
	if *asJSON {
		b, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Fprintln(out, string(b))
	} else {
		for _, c := range rep.Checks {
			state := "OK"
			switch {
			case c.Skipped:
				state = "SKIP"
			case !c.OK:
				state = "FAIL"
			}
			fmt.Fprintf(out, "%-4s %-6s %s\n", state, c.Name, c.Message)
			if !c.OK && c.Hint != "" {
				fmt.Fprintf(out, "            Next: %s\n", c.Hint)
			}
		}
	}
	if !rep.OK {
		return 1
	}
	return 0
}

// serverChecks asks the server for the work of the agent once and reads server, token and clock from the answer.
func serverChecks(ctx context.Context, cfg agent.Config) []checkResult {
	jobs, err := agent.NewClient(cfg, version, agentRequestTimeout).Jobs(ctx)
	switch {
	case agent.IsUnauthorized(err):
		return []checkResult{
			passed("server", fmt.Sprintf("The server %s answers.", cfg.Server)),
			failed("token", err),
			skipped("clock", "Not checked, because the server refused the token."),
		}
	case err != nil:
		why := "Not checked, because the server gave no usable answer."
		return []checkResult{failed("server", err), skipped("token", why), skipped("clock", why)}
	}
	results := []checkResult{
		passed("server", fmt.Sprintf("The server %s answers.", cfg.Server)),
		passed("token", fmt.Sprintf("The server accepts the token and gives this agent %d checks.", len(jobs.Jobs))),
	}
	if jobs.MaxClockSkewSeconds <= 0 || jobs.ServerTime.IsZero() {
		return append(results, skipped("clock", "The server does not tell its clock limit; update the server."))
	}
	off := time.Since(jobs.ServerTime).Round(time.Second)
	limit := time.Duration(jobs.MaxClockSkewSeconds) * time.Second
	if time.Duration(math.Abs(float64(off))) > limit {
		return append(results, checkResult{Name: "clock",
			Message: fmt.Sprintf("The clock of this machine is %d s off the clock of the server; the server takes up to %d s.", int(off.Seconds()), jobs.MaxClockSkewSeconds),
			Hint:    "Set up time synchronisation (NTP) on this machine, or raise the setting agent.max_clock_skew_seconds on the server."})
	}
	return append(results, passed("clock", fmt.Sprintf("The clock of this machine is %d s off the server, within %d s.", int(off.Seconds()), jobs.MaxClockSkewSeconds)))
}

func pingResult(ctx context.Context) checkResult {
	switch err := pingCheck(ctx); {
	case err == nil:
		return passed("ping", "This machine allows the agent to send pings.")
	case errors.Is(err, probe.ErrNoPermission):
		return checkResult{Name: "ping", Message: "This account may not send pings, so ping checks would leave gaps.",
			Hint: "Run the agent as root on FreeBSD and OPNsense; on Linux set net.ipv4.ping_group_range or give the program the capability CAP_NET_RAW."}
	default:
		return checkResult{Name: "ping", Message: fmt.Sprintf("The test ping to this machine failed: %v.", err),
			Hint: "Check that the loopback interface is up and that no firewall rule blocks ICMP on it."}
	}
}
