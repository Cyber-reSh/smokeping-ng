// Package probe contains the measurements Smokeping-ng can run against an address.
package probe

import (
	"context"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// ErrHostUnresolvable is returned when the name of a target cannot be resolved to an address.
// A target that cannot be resolved counts as unreachable, so callers store such a round as fully lost.
var ErrHostUnresolvable = apperr.New("host_unresolvable", "The name could not be resolved to an IP address.", "Check the spelling of the name and the DNS settings.")

// Options are the settings of one measurement round.
type Options struct {
	Count          int           // packets (or requests) per round
	PacketInterval time.Duration // pause between two packets of the round
	Timeout        time.Duration // how long to wait for an answer before a packet counts as lost

	// PacketSize is the number of data bytes in every ping. Zero or a value below the 16 bytes the probe needs
	// for its own marker sends 16.
	PacketSize int
	// IPVersion restricts the pings to IPv4 (4) or IPv6 (6); zero takes the first address a name resolves to.
	IPVersion int
	// SourceAddress is the local IP address the pings leave from; empty lets the system choose. A source address
	// also decides the IP version when IPVersion is zero.
	SourceAddress string

	// ResolveCacheTTL is how long a resolved host name is remembered; zero asks the resolver every round.
	ResolveCacheTTL time.Duration
	// ResolveTimeout is how long a ping check gives the name server for an answer; zero leaves it to the system.
	ResolveTimeout time.Duration
	// LastKnownFor is how long after ResolveCacheTTL the last known address of a name is still pinged while the name
	// server gives no answer; zero counts such a round as lost.
	LastKnownFor time.Duration
	// ReceiveBufferBytes is the size asked for the receive buffer of the ping socket; it applies when the
	// socket is opened. Zero keeps the system default.
	ReceiveBufferBytes int

	// Port is the TCP port of a TCP check.
	Port int
	// Mail describes the sign-in of an IMAP or JMAP check; nil for the other kinds.
	Mail *MailLogin
	// HTTP describes the request of an HTTP check; nil for the other kinds.
	HTTP *HTTPRequest
	// DNS describes the query of a DNS check; nil for the other kinds.
	DNS *DNSQuery
	// TLS describes the handshake of a TLS check; nil for the other kinds.
	TLS *TLSHandshake
	// Socket describes the exchange of a socket check; nil for the other kinds.
	Socket *SocketExchange
	// NTP describes the request of an NTP check; nil for the other kinds.
	NTP *NTPQuery
	// Preview keeps what the last answer of the round looked like in Result.Answer; a test round sets it.
	Preview bool `json:"-"`
	// ExcludeLookup leaves the time of the name lookup out of the measured time; the stages still show it.
	ExcludeLookup bool `json:"excludeLookup,omitempty"`
	// Guard applies target.allowed_networks to every connection of the TCP, HTTP, DNS, IMAP and JMAP checks; nil allows all.
	Guard Guard `json:"-"`
}

// HTTPRequest is what an HTTP check sends and what it accepts as an answer.
type HTTPRequest struct {
	Scheme            string // "http" or "https"
	Port              int
	Path              string
	Method            string
	Body              string
	Headers           []string // "Name: value", plain
	ServerName        string   // Host header and TLS name when the address is an IP address
	OKStatus          []StatusRange
	ExpectText        string   // must occur in the first MaxBodyBytes of the answer; empty skips the body
	ExpectRegex       string   // a pattern the first MaxBodyBytes of the answer must match
	ExpectJSON        []string // "path" (the field exists) or "path=value" (the field has the value) in a JSON answer
	ExpectHeader      []string // "Name" (the answer has the header) or "Name: part" (its value contains the part)
	BodyType          string   // BodyRaw, BodyJSON or BodyForm; decides the Content-Type when the headers have none
	Version           string   // HTTP11 or HTTP2 (HTTPS only)
	FollowRedirects   int
	VerifyCertificate bool
	MaxBodyBytes      int
	UserAgent         string
}

// DNSQuery is what a DNS check asks.
type DNSQuery struct {
	Name     string // empty asks for the address of the host
	Type     string // A, AAAA, MX, ...
	Server   string // the server to ask; empty uses the address of the host if it is an IP, then Resolver, then the system
	Expect   string // must occur in an answer; empty accepts any answer
	Resolver string // the resolver for hosts that are named
}

// Result is the outcome of one round. Lost packets are Sent minus len(RTTs). The values are not sorted.
type Result struct {
	Sent int
	RTTs []time.Duration
	// Note is the readable reason of the latest lost packet or request of the round; empty when nothing was lost.
	Note string
	// Notice says what is wrong around a round that ran, for example that the name server gives no answer and the pings
	// went to the last known address; empty when all is well. The answers count as usual.
	Notice string
	// CertExpires is when the certificate of an HTTPS endpoint ends; zero for everything else.
	CertExpires time.Time
	// Stages is where the time of the answered requests went: for every stage the median over the requests of the
	// round. Nil for kinds that have no stages (ping, DNS).
	Stages map[string]time.Duration
	// Answer is the last answer of an HTTP round, kept only when Options.Preview is set.
	Answer *Answer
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
	last  Options
}

// Run implements Probe.
func (f *Fake) Run(ctx context.Context, _ string, opts Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.last = opts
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

// LastOptions returns the options of the latest call.
func (f *Fake) LastOptions() Options {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

// Calls returns how often Run was called.
func (f *Fake) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}
