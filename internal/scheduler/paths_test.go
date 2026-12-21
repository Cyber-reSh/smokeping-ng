package scheduler

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/store"
)

// sourceProbe answers every round and remembers the source address and count of each call.
type sourceProbe struct {
	mu      sync.Mutex
	sources []string
	counts  []int
}

func (p *sourceProbe) Run(ctx context.Context, _ string, o probe.Options) (probe.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sources = append(p.sources, o.SourceAddress)
	p.counts = append(p.counts, o.Count)
	return probe.Result{Sent: 3, RTTs: []time.Duration{time.Millisecond}}, nil
}

func (p *sourceProbe) seen() ([]string, []int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.sources...), append([]int(nil), p.counts...)
}

func (e *env) path(t *testing.T, name, source string) store.Path {
	t.Helper()
	p, err := e.st.CreatePath(context.Background(), store.Path{Name: name, Kind: store.PathServer, SourceAddress: source})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *env) choose(t *testing.T, check int64, paths ...int64) {
	t.Helper()
	if err := e.st.SetCheckSelection(context.Background(), check, store.PathSelection{Paths: paths}); err != nil {
		t.Fatal(err)
	}
}

// step advances the clock one step at a time until n calls in total have reached the probe. A loop that a reload
// restarts sets its timer only after the old one is gone, so a single step can pass it by.
func (e *env) step(t *testing.T, p *sourceProbe, loops, n int) {
	t.Helper()
	for i := 0; i < 5; i++ {
		e.idle(t, loops)
		e.clock.Advance(60 * time.Second)
		reached := false
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) && !reached {
			s, _ := p.seen()
			reached = len(s) >= n
			time.Sleep(5 * time.Millisecond)
		}
		if reached {
			return
		}
	}
	t.Fatalf("the probe was not called %d times", n)
}

func TestPathRowsMeasureWithTheSourceOfTheirPath(t *testing.T) {
	p := &sourceProbe{}
	e := newEnv(t, allKinds(p), nil)
	c := e.addCheck(t, "icmp", "192.0.2.1", map[string]any{"sourceAddress": "192.0.2.50"})
	l1 := e.path(t, "L1", "192.0.2.7")
	e.choose(t, c.ID, store.ServerPathID, l1.ID)
	e.run(t)
	e.step(t, p, 3, 2)
	got, _ := p.seen()
	sort.Strings(got)
	if len(got) != 2 || got[0] != "192.0.2.50" || got[1] != "192.0.2.7" {
		t.Errorf("sources = %v, want the own source of the check and the source of the place", got)
	}
	ids := map[int64]bool{}
	waitFor(t, "two stored rounds", func() bool {
		for _, id := range e.checkIDs(t) {
			if rs, _ := e.st.Rounds(context.Background(), id, time.Unix(0, 0), time.Now().Add(time.Hour*24*365)); len(rs) > 0 {
				ids[id] = true
			}
		}
		return len(ids) == 2
	})
}

func TestAParentWithoutServerOnlyMeasuresItsPaths(t *testing.T) {
	p := &sourceProbe{}
	e := newEnv(t, allKinds(p), nil)
	c := e.addCheck(t, "icmp", "192.0.2.1", nil)
	l1 := e.path(t, "L1", "192.0.2.7")
	e.choose(t, c.ID, l1.ID)
	e.run(t)
	e.step(t, p, 2, 1)
	e.idle(t, 2)
	got, _ := p.seen()
	if len(got) != 1 || got[0] != "192.0.2.7" {
		t.Errorf("sources = %v, want the place only", got)
	}
}

func TestAPathRowFollowsTheSettingsOfItsParent(t *testing.T) {
	p := &sourceProbe{}
	e := newEnv(t, allKinds(p), nil)
	c := e.addCheck(t, "icmp", "192.0.2.1", map[string]any{"count": 4})
	l1 := e.path(t, "L1", "")
	e.choose(t, c.ID, l1.ID)
	e.run(t)
	e.step(t, p, 2, 1)
	settings := map[string]any{"count": 9}
	if _, err := e.st.UpdateCheck(context.Background(), c.ID, store.CheckUpdate{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	if err := e.sched.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.step(t, p, 2, 2)
	_, counts := p.seen()
	if counts[0] != 4 || counts[len(counts)-1] != 9 {
		t.Errorf("counts = %v, want 4 and then the new 9 of the parent", counts)
	}
}

func TestAgentPathsAreLeftToTheAgent(t *testing.T) {
	p := &sourceProbe{}
	e := newEnv(t, allKinds(p), nil)
	c := e.addCheck(t, "icmp", "192.0.2.1", nil)
	agent, err := e.st.CreatePath(context.Background(), store.Path{Name: "Office", Kind: store.PathAgent})
	if err != nil {
		t.Fatal(err)
	}
	e.choose(t, c.ID, store.ServerPathID, agent.ID)
	e.run(t)
	e.step(t, p, 2, 1)
	e.idle(t, 2)
	if got, _ := p.seen(); len(got) != 1 {
		t.Errorf("calls = %v, want the server only", got)
	}
}

func (e *env) checkIDs(t *testing.T) []int64 {
	t.Helper()
	cs, err := e.st.ListChecks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	return ids
}

// The path Server has a source address like every other path; a check that measures over it leaves from there.
func TestTheSourceAddressOfThePathServerAppliesToItsChecks(t *testing.T) {
	p := &sourceProbe{}
	e := newEnv(t, allKinds(p), nil)
	server, err := e.st.GetPath(context.Background(), store.ServerPathID)
	if err != nil {
		t.Fatal(err)
	}
	server.SourceAddress = "192.0.2.8"
	if err := e.st.UpdatePath(context.Background(), server); err != nil {
		t.Fatal(err)
	}
	e.addCheck(t, "icmp", "192.0.2.1", map[string]any{"sourceAddress": "192.0.2.50"})
	e.run(t)
	e.step(t, p, 2, 1)
	if got, _ := p.seen(); got[0] != "192.0.2.8" {
		t.Errorf("source = %q, want the source address of the place Server", got[0])
	}
}
