package agenthub

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/store"
)

func TestTextsOfAnAgentAreCut(t *testing.T) {
	for limit, kv := range map[int]map[string]string{500: nil, 100: {"satellite.max_problem_characters": "100"}} {
		f := newFixture(t, kv)
		_, row := f.check("icmp", nil)
		long := strings.Repeat("ü", 5000)
		if _, err := f.hub.Accept(context.Background(), f.path(), Batch{Version: long, SentAt: t0, Rounds: []Round{{CheckID: row.ID, At: t0, Problem: long}}}); err != nil {
			t.Fatal(err)
		}
		if note, _ := f.hub.LastError(row.ID); note != strings.Repeat("ü", limit) {
			t.Errorf("note has %d characters, want %d", len([]rune(note)), limit)
		}
		if got := len([]rune(f.path().AgentVersion)); got != MaxVersionLength {
			t.Errorf("version has %d characters, want %d", got, MaxVersionLength)
		}
	}
}

// Only rounds that can have waited in the buffer are stored, and the server decides which of them are too old for
// an alarm: the agent cannot rewrite its history at any time or send old rounds as current ones.
func TestTheServerBoundsTheAgeOfRounds(t *testing.T) {
	for _, c := range []struct {
		name            string
		kv              map[string]string
		age             time.Duration
		stored, alarmed bool
	}{
		{"current", nil, time.Minute, true, true},
		{"old, sent as current", nil, 10 * time.Minute, true, false},
		{"within a longer silence", map[string]string{"satellite.offline_after_seconds": "3600"}, 10 * time.Minute, true, true},
		{"near the end of the buffer", nil, 23 * time.Hour, true, false},
		{"older than the buffer", nil, 25 * time.Hour, false, false},
		{"older than a longer buffer allows", map[string]string{"satellite.buffer_hours": "48"}, 25 * time.Hour, true, false},
	} {
		f := newFixture(t, c.kv)
		_, row := f.check("icmp", nil)
		res, err := f.hub.Accept(context.Background(), f.path(), Batch{SentAt: t0, Rounds: []Round{{CheckID: row.ID, At: t0.Add(-c.age), Sent: 5}}})
		if err != nil {
			t.Fatal(err)
		}
		rounds, _ := f.st.Rounds(context.Background(), row.ID, t0.Add(-100*time.Hour), t0.Add(time.Hour))
		if stored := len(rounds) == 1; stored != c.stored || (res.Dropped == 0) != c.stored {
			t.Errorf("%s: stored %v (dropped %d), want %v", c.name, stored, res.Dropped, c.stored)
		}
		if alarmed := len(f.obs.rounds) == 1; alarmed != c.alarmed {
			t.Errorf("%s: seen by the alarms %v, want %v", c.name, alarmed, c.alarmed)
		}
	}
}

func TestRoundsOfASwitchedOffCheckAreDropped(t *testing.T) {
	f := newFixture(t, nil)
	c, row := f.check("icmp", nil)
	off := false
	if _, err := f.st.UpdateCheck(context.Background(), c.ID, store.CheckUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	res, err := f.hub.Accept(context.Background(), f.path(), Batch{SentAt: t0, Rounds: []Round{{CheckID: row.ID, At: t0, Sent: 5}}})
	if err != nil || res.Dropped != 1 {
		t.Errorf("result = %+v, %v; want the round dropped", res, err)
	}
}
