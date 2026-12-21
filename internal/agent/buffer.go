package agent

import (
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/agenthub"
)

// Buffer keeps the rounds that wait for delivery, oldest first. It is safe for concurrent use.
type Buffer struct {
	mu     sync.Mutex
	rounds []agenthub.Round
}

// Add appends a round.
func (b *Buffer) Add(r agenthub.Round) {
	b.mu.Lock()
	b.rounds = append(b.rounds, r)
	b.mu.Unlock()
}

// Len returns the number of waiting rounds.
func (b *Buffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.rounds)
}

// All returns a copy of the waiting rounds, oldest first.
func (b *Buffer) All() []agenthub.Round {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]agenthub.Round(nil), b.rounds...)
}

// Take removes up to n of the oldest rounds and returns them.
func (b *Buffer) Take(n int) []agenthub.Round {
	b.mu.Lock()
	defer b.mu.Unlock()
	n = min(n, len(b.rounds))
	out := append([]agenthub.Round(nil), b.rounds[:n]...)
	b.rounds = b.rounds[n:]
	return out
}

// Return puts rounds back in front after a delivery failed, marked late: they no longer raise alarms.
func (b *Buffer) Return(rounds []agenthub.Round) {
	for i := range rounds {
		rounds[i].Late = true
	}
	b.mu.Lock()
	b.rounds = append(append([]agenthub.Round(nil), rounds...), b.rounds...)
	b.mu.Unlock()
}

// Trim drops rounds older than keep before now and returns how many.
func (b *Buffer) Trim(now time.Time, keep time.Duration) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	cutoff := now.Add(-keep)
	kept := b.rounds[:0]
	for _, r := range b.rounds {
		if r.At.After(cutoff) || (keep > 0 && r.At.Equal(cutoff)) {
			kept = append(kept, r)
		}
	}
	dropped := len(b.rounds) - len(kept)
	b.rounds = kept
	return dropped
}
