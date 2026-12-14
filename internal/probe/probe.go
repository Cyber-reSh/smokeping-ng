// Package probe contains the measurements Smokeping-ng can run against an address.
package probe

import (
	"context"
	"sync"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// ErrHostUnresolvable is returned when the name of a target cannot be resolved to an address.
// A target that cannot be resolved counts as unreachable, so callers store such a round as fully lost.
var ErrHostUnresolvable = apperr.New("host_unresolvable", "The name could not be resolved to an IP address.", "Check the spelling of the name and the DNS settings.")

// Options are the settings of one measurement round.
type Options struct {
	Count          int           // packets (or requests) per round
	PacketInterval time.Duration // pause between two packets of the round
	Timeout        time.Duration // how long to wait for an answer before a packet counts as lost

	// ResolveCacheTTL is how long a resolved host name is remembered; zero asks the resolver every round.
	ResolveCacheTTL time.Duration
	// ReceiveBufferBytes is the size asked for the receive buffer of the ping socket; it applies when the
	// socket is opened. Zero keeps the system default.
	ReceiveBufferBytes int
}

// Result is the outcome of one round. Lost packets are Sent minus len(RTTs). The values are not sorted.
type Result struct {
	Sent int
	RTTs []time.Duration
}

// Probe runs one measurement round against an address.
//
// A round in which every packet is lost is a valid result without an error. An error means the round could
// not be run at all, for example because the name cannot be resolved or the system forbids the socket.
type Probe interface {
	Run(ctx context.Context, address string, opts Options) (Result, error)
}

// Fake is a Probe for tests. It returns Results in order and repeats the last one when the list is used up.
// When Err is set, every call returns it.
type Fake struct {
	Results []Result
	Err     error

	mu    sync.Mutex
	calls int
}

// Run implements Probe.
func (f *Fake) Run(ctx context.Context, _ string, _ Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.Err != nil {
		return Result{}, f.Err
	}
	if len(f.Results) == 0 {
		return Result{}, nil
	}
	i := f.calls - 1
	if i >= len(f.Results) {
		i = len(f.Results) - 1
	}
	return f.Results[i], nil
}

// Calls returns how often Run was called.
func (f *Fake) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}
