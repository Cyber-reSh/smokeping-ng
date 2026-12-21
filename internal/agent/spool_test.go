package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/agenthub"
	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/trace"
)

func spooled(t *testing.T, srv *fakeServer, path string) *Runner {
	t.Helper()
	r := NewRunner(srv, map[string]probe.Probe{}, &trace.Fake{}, nil, scheduler.NewFakeClock(t0), "1")
	r.SetBufferFile(path)
	return r
}

func roundAt(i int) agenthub.Round {
	return agenthub.Round{CheckID: 7, At: t0.Add(time.Duration(i-100) * time.Second), Sent: 1, RTTs: []float64{float64(i)}}
}

func TestRoundsSurviveARestartWhileTheServerIsAway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "buffer.jsonl")
	away := &fakeServer{pushErr: apperr.New("server_unreachable", "down", "")}
	r := spooled(t, away, path)
	for i := range 5 {
		r.buf.Add(roundAt(i))
		if i%2 == 1 {
			r.deliver(context.Background())
		}
	}
	r.stop() // the fifth round never saw a delivery

	back := &fakeServer{}
	r = spooled(t, back, path)
	r.deliver(context.Background())
	got := back.rounds()
	if len(got) != 5 {
		t.Fatalf("%d rounds after the restart, want all 5", len(got))
	}
	for i, g := range got {
		if g.RTTs[0] != float64(i) || !g.Late {
			t.Errorf("round %d = %+v, want it in order and marked late", i, g)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the buffer file stays after the delivery (%v)", err)
	}
}

func TestTheBufferFileGrowsOnlyByNewRounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "buffer.jsonl")
	r := spooled(t, &fakeServer{pushErr: apperr.New("server_unreachable", "down", "")}, path)
	for i := range 10 {
		r.buf.Add(roundAt(i))
		r.deliver(context.Background())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), "\n"); n != 10 {
		t.Errorf("%d lines for 10 rounds, want every round once", n)
	}
}

func TestTheBufferFileForgetsRoundsThatAreTooOld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "buffer.jsonl")
	clock := scheduler.NewFakeClock(t0)
	r := NewRunner(&fakeServer{pushErr: apperr.New("server_unreachable", "down", "")}, nil, nil, nil, clock, "1")
	r.SetBufferFile(path)
	r.keep = time.Hour
	for i := range 200 {
		r.buf.Add(agenthub.Round{CheckID: 7, At: clock.Now(), Sent: 1, RTTs: []float64{float64(i)}})
		r.deliver(context.Background())
		clock.Advance(10 * time.Minute)
	}
	raw, _ := os.ReadFile(path)
	if n := strings.Count(string(raw), "\n"); n > 40 {
		t.Errorf("%d lines in the file while the buffer holds %d rounds", n, r.buffered())
	}
}

func TestABrokenLastLineCostsOnlyThatRound(t *testing.T) {
	path := filepath.Join(t.TempDir(), "buffer.jsonl")
	r := spooled(t, &fakeServer{pushErr: apperr.New("server_unreachable", "down", "")}, path)
	r.buf.Add(roundAt(1))
	r.deliver(context.Background())
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"checkId":7,"at":"2026-`) // the power failed while this line was written
	f.Close()
	srv := &fakeServer{pushErr: apperr.New("server_unreachable", "down", "")}
	r = spooled(t, srv, path)
	r.buf.Add(roundAt(2))
	r.deliver(context.Background())
	srv = &fakeServer{}
	r = spooled(t, srv, path)
	r.deliver(context.Background())
	if got := srv.rounds(); len(got) != 2 {
		t.Errorf("rounds = %+v, want the two whole ones", got)
	}
}

func TestAnUnusableBufferFileKeepsTheSatelliteWorking(t *testing.T) {
	dir := t.TempDir() // a folder in place of the file
	srv := &fakeServer{pushErr: apperr.New("server_unreachable", "down", "")}
	r := spooled(t, srv, dir)
	r.buf.Add(roundAt(1))
	r.deliver(context.Background())
	srv.pushErr = nil
	r.deliver(context.Background())
	if len(srv.rounds()) != 1 {
		t.Errorf("rounds = %+v, want the round from memory", srv.rounds())
	}
}

func TestBufferSettingComesFromFileAndEnvironment(t *testing.T) {
	base := "server = https://x\ntoken = spng_a\n"
	c, err := Parse(base+"buffer = /var/lib/x/buffer.jsonl", func(string) string { return "" }, Config{})
	if err != nil || c.Buffer != "/var/lib/x/buffer.jsonl" {
		t.Fatalf("config = %+v, %v", c, err)
	}
	if back, _ := Parse(c.Content(), func(string) string { return "" }, Config{}); back.Buffer != c.Buffer {
		t.Errorf("the written file loses the buffer: %+v", back)
	}
	env := map[string]string{"SPNG_SATELLITE_BUFFER": "/data/b"}
	if c, _ = Parse(base, func(k string) string { return env[k] }, Config{}); c.Buffer != "/data/b" {
		t.Errorf("buffer = %q, want the one of the environment", c.Buffer)
	}
}

type crashingProbe struct{}

func (crashingProbe) Run(context.Context, string, probe.Options) (probe.Result, error) { panic("bug") }

func TestACrashingCheckLeavesAGapWithItsReason(t *testing.T) {
	job := agenthub.Job{ID: 7, Kind: "tcp", Address: "192.0.2.1", Options: probe.Options{Count: 1}}
	round := measure(context.Background(), map[string]probe.Probe{"tcp": crashingProbe{}}, job, nil, nil, nil, t0)
	if round.CheckID != 7 || round.Sent != 0 || !strings.Contains(round.Problem, "report") {
		t.Errorf("round = %+v, want a gap with the reason", round)
	}
}
