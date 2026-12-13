package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/config"
)

func init() {
	commands["healthcheck"] = command{summary: "ask the running server whether it is healthy (exit code 0 when it is)", run: healthcheck}
}

// healthURL turns the setting server.listen into the address of /healthz on this machine.
func healthURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://127.0.0.1:8080/healthz"
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz"
}

func healthcheck(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(out)
	configFile := configFlag(fs)
	wait := fs.Duration("timeout", 3*time.Second, "how long to wait for the answer")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	vals, err := config.Load(*configFile, os.Getenv, nil)
	if err != nil {
		return fail(out, err)
	}
	url := healthURL(vals.String("server.listen"))
	ctx, cancel := context.WithTimeout(ctx, *wait)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintf(out, "Smokeping-ng does not answer at %s: %v. Check that the server is running and that server.listen is correct.\n", url, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(out, "Smokeping-ng answered %s with status %d. Look at the server log for the reason.\n", url, resp.StatusCode)
		return 1
	}
	fmt.Fprintln(out, "ok")
	return 0
}
