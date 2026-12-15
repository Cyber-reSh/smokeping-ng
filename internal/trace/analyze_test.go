package trace

import (
	"strings"
	"testing"
)

// hopOf builds a hop that answered received of sent test packets with the given average round trip.
func hopOf(ttl int, addr string, sent, received int, avgMs float64) Hop {
	h := Hop{TTL: ttl, Address: addr, Sent: sent, Received: received, LossPercent: float64(sent-received) / float64(sent) * 100}
	if received > 0 {
		h.MinMs, h.AvgMs, h.MaxMs = avgMs, avgMs, avgMs
	}
	return h
}

func notableTTLs(hops []Hop) []int {
	var out []int
	for _, h := range hops {
		if h.Notable {
			out = append(out, h.TTL)
		}
	}
	return out
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestMarkNotableLoss(t *testing.T) {
	hops := []Hop{
		hopOf(1, "10.0.0.1", 4, 4, 1),
		hopOf(2, "10.0.0.2", 4, 2, 2),
		hopOf(3, "10.0.0.3", 5, 2, 3),
	}
	MarkNotable(hops, 30, 50)
	if got := notableTTLs(hops); !equalInts(got, []int{2, 3}) {
		t.Fatalf("loss that continues to the end is notable from the first hop on, got %v", got)
	}
	if hops[1].Note != "Loss from this hop on." {
		t.Errorf("note: %q", hops[1].Note)
	}
}

func TestMarkNotableRateLimitedRouter(t *testing.T) {
	hops := []Hop{
		hopOf(1, "10.0.0.1", 3, 3, 1),
		hopOf(2, "", 3, 0, 0),
		hopOf(3, "10.0.0.3", 3, 3, 4),
	}
	MarkNotable(hops, 30, 50)
	if got := notableTTLs(hops); len(got) != 0 {
		t.Fatalf("a silent router with answering routers behind it is harmless, got notable %v", got)
	}
	if !strings.Contains(hops[1].Note, "low priority") || !strings.Contains(hops[1].Note, "does not continue") {
		t.Errorf("the harmless loss carries an explanation: %q", hops[1].Note)
	}
	if hops[0].Note != "" || hops[2].Note != "" {
		t.Errorf("hops without loss carry no note: %q %q", hops[0].Note, hops[2].Note)
	}
}

func TestMarkNotableLatencyJump(t *testing.T) {
	hops := []Hop{
		hopOf(1, "10.0.0.1", 3, 3, 5),
		hopOf(2, "10.0.0.2", 3, 3, 55), // exactly the limit: not a jump
		hopOf(3, "10.0.0.3", 3, 3, 165),
	}
	MarkNotable(hops, 30, 50)
	if got := notableTTLs(hops); !equalInts(got, []int{3}) {
		t.Fatalf("only the jump above 50 ms is notable, got %v", got)
	}
	if hops[2].Note != "Latency jumps by 110 ms here." {
		t.Errorf("note: %q", hops[2].Note)
	}
}

func TestMarkNotableJumpIsMeasuredFromTheLastAnsweringHop(t *testing.T) {
	hops := []Hop{
		hopOf(1, "10.0.0.1", 3, 3, 5),
		hopOf(2, "", 3, 0, 0),
		hopOf(3, "10.0.0.3", 3, 3, 90),
	}
	MarkNotable(hops, 30, 50)
	if got := notableTTLs(hops); !equalInts(got, []int{3}) {
		t.Fatalf("hop 3 jumps 85 ms over hop 1, got %v", got)
	}
}

func TestMarkNotableThresholds(t *testing.T) {
	build := func() []Hop {
		return []Hop{
			hopOf(1, "10.0.0.1", 10, 10, 10),
			hopOf(2, "10.0.0.2", 10, 9, 17),
			hopOf(3, "10.0.0.3", 10, 9, 18),
		}
	}
	strict := build()
	MarkNotable(strict, 10, 5)
	if got := notableTTLs(strict); !equalInts(got, []int{2, 3}) {
		t.Fatalf("10 percent loss and a 7 ms jump are notable with limits of 10 percent and 5 ms, got %v", got)
	}
	lax := build()
	MarkNotable(lax, 30, 50)
	if got := notableTTLs(lax); len(got) != 0 {
		t.Fatalf("the same path is fine with the default limits, got %v", got)
	}
}

func TestMarkNotableResetsEarlierMarks(t *testing.T) {
	hops := []Hop{hopOf(1, "10.0.0.1", 4, 1, 1)}
	MarkNotable(hops, 30, 50)
	if !hops[0].Notable {
		t.Fatal("75 percent loss is notable")
	}
	MarkNotable(hops, 90, 50)
	if hops[0].Notable || hops[0].Note != "" {
		t.Fatalf("a new call starts from scratch: %+v", hops[0])
	}
}

func TestSummarizeReached(t *testing.T) {
	r := Result{Address: "192.0.2.10", Reached: true, Hops: []Hop{hopOf(1, "10.0.0.1", 3, 3, 1), hopOf(2, "192.0.2.10", 3, 3, 3)}}
	MarkNotable(r.Hops, 30, 50)
	if got, want := Summarize(r), "Path to 192.0.2.10: 2 hops, no problem on the way."; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	r.Hops = r.Hops[1:]
	if got, want := Summarize(r), "Path to 192.0.2.10: 1 hop, no problem on the way."; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSummarizeProblem(t *testing.T) {
	r := Result{Address: "192.0.2.10", Reached: true, Hops: []Hop{
		hopOf(1, "10.0.0.1", 3, 3, 1),
		hopOf(2, "10.0.0.2", 3, 3, 200),
		hopOf(3, "192.0.2.10", 3, 3, 201),
	}}
	r.Hops[1].Name = "core.example"
	MarkNotable(r.Hops, 30, 50)
	want := "Path to 192.0.2.10: 3 hops. First problem at hop 2 (core.example (10.0.0.2)): Latency jumps by 199 ms here."
	if got := Summarize(r); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSummarizeNotReached(t *testing.T) {
	r := Result{Address: "192.0.2.10", Hops: []Hop{
		hopOf(1, "10.0.0.1", 3, 3, 1),
		hopOf(2, "10.0.0.2", 3, 3, 2),
		hopOf(3, "", 3, 0, 0),
		hopOf(4, "", 3, 0, 0),
	}}
	want := "Path to 192.0.2.10: the destination did not answer. The last hop that answered is hop 2 (10.0.0.2); the hops after it were silent."
	if got := Summarize(r); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	r.Hops = r.Hops[:2]
	want = "Path to 192.0.2.10: the destination did not answer. The last hop that answered is hop 2 (10.0.0.2); the trace ended there."
	if got := Summarize(r); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSummarizeSilent(t *testing.T) {
	r := Result{Address: "192.0.2.10", Hops: []Hop{hopOf(1, "", 3, 0, 0), hopOf(2, "", 3, 0, 0)}}
	if got, want := Summarize(r), "Path to 192.0.2.10: no router answered."; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, want := Summarize(Result{Address: "192.0.2.10"}), "Path to 192.0.2.10: no router answered."; got != want {
		t.Fatalf("an empty trace: got %q, want %q", got, want)
	}
}
