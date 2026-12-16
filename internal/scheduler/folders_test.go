package scheduler

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/probe"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// addressProbe answers every round and remembers the address and source of each call.
type addressProbe struct {
	mu      sync.Mutex
	targets []string
	sources []string
}

func (p *addressProbe) Run(_ context.Context, address string, o probe.Options) (probe.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.targets = append(p.targets, address)
	p.sources = append(p.sources, o.SourceAddress)
	return probe.Result{Sent: 3, RTTs: []time.Duration{time.Millisecond}}, nil
}

func (p *addressProbe) seen() ([]string, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.targets...), append([]string(nil), p.sources...)
}

// stepUntil advances the clock until the probe has n calls; loops counts the measuring loops and the writer.
func (e *env) stepUntil(t *testing.T, p *addressProbe, loops, n int) {
	t.Helper()
	for i := 0; i < 5; i++ {
		e.idle(t, loops)
		e.clock.Advance(60 * time.Second)
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if got, _ := p.seen(); len(got) >= n {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	t.Fatalf("the probe was not called %d times", n)
}

func TestAFolderCheckMeasuresOnEveryHostNotOnTheFolder(t *testing.T) {
	p := &addressProbe{}
	e := newEnv(t, allKinds(p), nil)
	ctx := context.Background()
	f, err := e.st.CreateTarget(ctx, store.Target{Kind: store.KindFolder, Name: "F"})
	if err != nil {
		t.Fatal(err)
	}
	for i, addr := range []string{"192.0.2.1", "192.0.2.2"} {
		if _, err := e.st.CreateTarget(ctx, store.Target{ParentID: f.ID, Kind: store.KindHost, Name: string(rune('a' + i)), Address: addr}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.st.CreateCheck(ctx, store.Check{TargetID: f.ID, Kind: "icmp", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	e.run(t)
	e.stepUntil(t, p, 3, 2)
	e.idle(t, 3)
	got, _ := p.seen()
	sort.Strings(got)
	if len(got) != 2 || got[0] != "192.0.2.1" || got[1] != "192.0.2.2" {
		t.Errorf("measured = %v, want both hosts once and the folder never", got)
	}
}

func TestHostSelectionDecidesThePaths(t *testing.T) {
	p := &addressProbe{}
	e := newEnv(t, allKinds(p), nil)
	ctx := context.Background()
	c := e.addCheck(t, "icmp", "192.0.2.1", nil)
	l1 := e.path(t, "L1", "192.0.2.7")
	if err := e.st.SetTargetSelection(ctx, c.TargetID, &store.PathSelection{Paths: []int64{l1.ID}}); err != nil {
		t.Fatal(err)
	}
	e.run(t)
	e.stepUntil(t, p, 2, 1)
	e.idle(t, 2)
	_, sources := p.seen()
	if len(sources) != 1 || sources[0] != "192.0.2.7" {
		t.Errorf("sources = %v, want the path of the host only", sources)
	}
}
