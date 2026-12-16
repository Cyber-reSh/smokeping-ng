package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/agenthub"
	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/probe"
	"github.com/brightcolor/smokeping-ng/internal/scheduler"
	"github.com/brightcolor/smokeping-ng/internal/trace"
)

func readStatus(t *testing.T, path string) (Status, bool) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return Status{}, false
	}
	var s Status
	if err := json.Unmarshal(b, &s); err != nil {
		return Status{}, false
	}
	return s, true
}

func TestStatusFileFollowsTheRunner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "status.json")
	srv := &fakeServer{jobs: agenthub.Jobs{PollSeconds: 15, PushSeconds: 10, BufferHours: 24,
		Jobs: []agenthub.Job{{ID: 7, Kind: "icmp", Address: "192.0.2.1", StepSeconds: 30, Options: probe.Options{Count: 3}}}}}
	clock := scheduler.NewFakeClock(t0)
	f := &probe.Fake{Results: []probe.Result{{Sent: 3, RTTs: []time.Duration{time.Millisecond}}}}
	r := NewRunner(srv, map[string]probe.Probe{"icmp": f}, &trace.Fake{}, nil, clock, "0.21.0")
	r.SetStatusFile(path)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	// The runner writes the status file until it has stopped; the temporary folder goes only after that.
	t.Cleanup(func() { cancel(); <-done })
	waitFor(t, "the first status", func() bool { s, ok := readStatus(t, path); return ok && s.Checks == 1 })
	s, _ := readStatus(t, path)
	if !s.Connected || s.LastContact == nil || s.LastDelivery != nil || s.Version != "0.21.0" || !s.UpdatedAt.Equal(t0) {
		t.Errorf("after the first answer: %+v", s)
	}
	// Poll, push and the check share the fake clock and fire in any order; the clock moves on in steps of the push
	// interval until the status file shows what the runner did.
	drive := func(what string, cond func(Status) bool) Status {
		var got Status
		waitFor(t, what, func() bool {
			if s, ok := readStatus(t, path); ok && cond(s) {
				got = s
				return true
			}
			if clock.PendingTimers() == 3 {
				clock.Advance(10 * time.Second)
			}
			return false
		})
		return got
	}
	s = drive("a delivery in the status", func(s Status) bool { return s.LastDelivery != nil && s.Buffered == 0 })
	if !s.Connected || s.Problem != "" || len(srv.rounds()) == 0 {
		t.Errorf("after a delivery: %+v", s)
	}

	srv.mu.Lock()
	srv.pushErr = apperr.New("server_unreachable", "The server cannot be reached.", "")
	srv.mu.Unlock()
	s = drive("the failed delivery in the status", func(s Status) bool { return !s.Connected })
	if !strings.Contains(s.Problem, "cannot be reached") || s.Buffered == 0 {
		t.Errorf("after a failed delivery: %+v", s)
	}
}

func TestStatusFileHasTheDocumentedFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	now := t0
	if err := WriteStatus(path, Status{Version: "1.0.0", Connected: true, Checks: 2, LastContact: &now, Problem: "x", UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var fields map[string]any
	if err := json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// lastDelivery is empty and left out; the token never belongs here, the runner does not even know it.
	if got := strings.Join(keys, ","); got != "buffered,checks,connected,lastContact,problem,updatedAt,version" {
		t.Errorf("fields = %s", got)
	}
}

func TestWriteStatusReplacesTheFileWhole(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "status.json")
	if err := WriteStatus(path, Status{Checks: 1, UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	if err := WriteStatus(path, Status{Checks: 5, UpdatedAt: t0.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("files in the folder: %d, want only the status file", len(entries))
	}
	if s, ok := readStatus(t, path); !ok || s.Checks != 5 {
		t.Errorf("status = %+v, %v; want the second write", s, ok)
	}
}

func TestStatusPathComesFromFileAndEnvironment(t *testing.T) {
	file := "server = https://spng.example.org\ntoken = spng_x\nstatus = /x/a.json\n"
	c, err := Parse(file, func(string) string { return "" }, Config{})
	if err != nil || c.Status != "/x/a.json" {
		t.Fatalf("status = %q, %v", c.Status, err)
	}
	c, _ = Parse(file, func(k string) string {
		if k == EnvStatus {
			return "/y/b.json"
		}
		return ""
	}, Config{})
	if c.Status != "/y/b.json" {
		t.Errorf("the environment must win: %q", c.Status)
	}
	back, err := Parse(c.Content(), func(string) string { return "" }, Config{})
	if err != nil || back.Status != "/y/b.json" {
		t.Errorf("round trip = %q, %v", back.Status, err)
	}
	if strings.Contains((Config{Server: "https://x", Token: "spng_x"}).Content(), "status") {
		t.Error("Content writes a status line without a status path")
	}
}
