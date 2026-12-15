// Package trace measures the path to a host hop by hop and keeps what is needed to show it: the routers on the
// way, how many test packets each one answered and how long the answers took.
package trace

import (
	"context"
	"sync"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// ErrNoPermission is returned when the system does not allow Smokeping-ng to open a raw ICMP socket. Pings
// are not affected: they use unprivileged sockets, only the path trace needs this right.
var ErrNoPermission = apperr.New("trace_no_permission",
	"The system does not allow Smokeping-ng to measure the path, because it needs the right to open raw ICMP sockets.",
	"In Docker add cap_add: [NET_RAW] to the container (the image carries the matching file right). "+
		"For a single binary run: sudo setcap cap_net_raw+ep /usr/local/bin/spng. "+
		"A service installed with spng install has the right already. Pings keep working without it.")

// Options are the settings of one trace.
type Options struct {
	MaxHops               int           // the highest TTL to try
	ProbesPerHop          int           // test packets sent to every hop
	Timeout               time.Duration // how long to wait for the answers of one hop
	GiveUpAfterSilentHops int           // stop after this many hops in a row without an answer

	// IPVersion restricts the trace to IPv4 (4) or IPv6 (6); zero takes the first address a name resolves to.
	IPVersion int
	// SourceAddress is the local IP address the packets leave from; empty lets the system choose. A source
	// address also decides the IP version when IPVersion is zero.
	SourceAddress string
	// ResolveNames looks up the host name of every router that answered.
	ResolveNames bool
}

// Hop is one router on the path.
type Hop struct {
	TTL         int     `json:"ttl"`
	Address     string  `json:"address"` // empty when no test packet was answered
	Name        string  `json:"name,omitempty"`
	Sent        int     `json:"sent"`
	Received    int     `json:"received"`
	LossPercent float64 `json:"lossPercent"`
	MinMs       float64 `json:"minMs"` // MinMs, AvgMs and MaxMs are zero when Received is 0
	AvgMs       float64 `json:"avgMs"`
	MaxMs       float64 `json:"maxMs"`
	Notable     bool    `json:"notable"`
	Note        string  `json:"note,omitempty"`
}

// Result is the outcome of one trace.
type Result struct {
	Address string `json:"address"` // the destination the name resolved to
	Reached bool   `json:"reached"` // the destination answered
	Hops    []Hop  `json:"hops"`
}

// Tracer measures the path to an address.
type Tracer interface {
	Trace(ctx context.Context, address string, opts Options) (Result, error)
}

// Fake is a Tracer for tests. It returns Result, or Err when that is set. When Do is set it decides instead,
// for example to block until a test lets it go.
type Fake struct {
	Result Result
	Err    error
	Do     func(ctx context.Context, address string, opts Options) (Result, error)

	mu    sync.Mutex
	calls int
	addr  string
	opts  Options
}

// Trace implements Tracer.
func (f *Fake) Trace(ctx context.Context, address string, opts Options) (Result, error) {
	f.mu.Lock()
	f.calls++
	f.addr, f.opts = address, opts
	do := f.Do
	f.mu.Unlock()
	if do != nil {
		return do(ctx, address, opts)
	}
	if f.Err != nil {
		return Result{}, f.Err
	}
	return f.Result, nil
}

// CallCount is the number of traces started so far.
func (f *Fake) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// LastAddress is the address of the latest call.
func (f *Fake) LastAddress() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.addr
}

// LastOptions are the options of the latest call.
func (f *Fake) LastOptions() Options {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opts
}
