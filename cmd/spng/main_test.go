package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersionCommandPrintsVersion(t *testing.T) {
	var out bytes.Buffer
	code := run([]string{"version"}, &out)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got := out.String(); got != "dev\n" {
		t.Fatalf("output = %q, want %q", got, "dev\n")
	}
}

func TestUnknownCommandReturnsHint(t *testing.T) {
	var out bytes.Buffer
	code := run([]string{"bogus"}, &out)
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
	msg := out.String()
	if !strings.Contains(msg, `Unknown command "bogus"`) {
		t.Fatalf("message does not name the command: %q", msg)
	}
	if !strings.Contains(msg, "version") {
		t.Fatalf("message does not list the available commands: %q", msg)
	}
}

func TestNoCommandPrintsUsage(t *testing.T) {
	var out bytes.Buffer
	code := run(nil, &out)
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
	if !strings.Contains(out.String(), "Usage: spng <command>") {
		t.Fatalf("missing usage line: %q", out.String())
	}
}
