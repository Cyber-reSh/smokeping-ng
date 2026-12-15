package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/trace"
)

func init() {
	commands["trace"] = command{summary: "measure the path to a host, hop by hop (example: spng trace 1.1.1.1)", run: traceCommand}
}

// newTracer creates the tracer of the command. Tests replace it.
var newTracer = func() trace.Tracer { return trace.NewRaw() }

// traceCommand measures the path to one host and prints it as a table. The settings trace.* from the
// configuration file and the environment apply, so the output matches what the server would measure.
func traceCommand(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("trace", flag.ContinueOnError)
	fs.SetOutput(out)
	configFile := configFlag(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(out, "Name exactly one host or address to trace. Example: spng trace 1.1.1.1")
		return 2
	}
	vals, err := config.Load(*configFile, os.Getenv, nil)
	if err != nil {
		fmt.Fprintln(out, "The settings could not be read:", err)
		return 1
	}
	opts := trace.OptionsFromSettings(vals, config.CheckOverrides{})
	tctx, cancel := context.WithTimeout(ctx, time.Duration(opts.MaxHops+1)*opts.Timeout)
	defer cancel()
	res, err := newTracer().Trace(tctx, fs.Arg(0), opts)
	if err != nil {
		var ae *apperr.Error
		switch {
		case errors.As(err, &ae):
			fmt.Fprintln(out, ae.Error())
		case errors.Is(err, context.DeadlineExceeded):
			fmt.Fprintln(out, "The trace did not finish in the time that the settings allow. Raise trace.timeout_ms or lower trace.max_hops.")
		default:
			fmt.Fprintf(out, "The path to %s could not be measured: %v.\n", fs.Arg(0), err)
		}
		return 1
	}
	trace.MarkForSettings(res.Hops, vals)
	printPath(out, res)
	return 0
}

func printPath(out io.Writer, res trace.Result) {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "HOP\tROUTER\tLOSS\tMIN / AVG / MAX")
	for _, h := range res.Hops {
		if h.Received == 0 {
			fmt.Fprintf(w, "%d\tno answer\t%.0f%%\t\n", h.TTL, h.LossPercent)
			continue
		}
		router := h.Address
		if h.Name != "" {
			router = fmt.Sprintf("%s (%s)", h.Name, h.Address)
		}
		line := fmt.Sprintf("%d\t%s\t%.0f%%\t%.1f / %.1f / %.1f ms", h.TTL, router, h.LossPercent, h.MinMs, h.AvgMs, h.MaxMs)
		if h.Note != "" {
			line += "\t" + h.Note
		}
		fmt.Fprintln(w, line)
	}
	w.Flush()
	fmt.Fprintln(out)
	fmt.Fprintln(out, strings.TrimSpace(trace.Summarize(res)))
}
