package probe

import (
	"context"
	"crypto/tls"
	"net"
	"net/http/httptrace"
	"sort"
	"sync"
	"time"
)

// The stages of one request, in the order they happen. A check shows the stages it passes: a TCP check has lookup and
// connect, a mail sign-in all of them up to login. The names are part of the data format (stored rounds, the API and
// the answer of a satellite).
const (
	StageLookup   = "lookup"   // turning the host name into an address
	StageConnect  = "connect"  // opening the TCP connection
	StageTLS      = "tls"      // the TLS handshake
	StageGreeting = "greeting" // the banner or greeting the server sends first
	StageSetup    = "setup"    // negotiating the protocol: capabilities, STARTTLS, key exchange
	StageLogin    = "login"    // signing in, until the server accepts or refuses
	StageWork     = "work"     // what the check does after: the wait for the answer of a request, opening a mailbox
	StageTransfer = "transfer" // reading the body of the answer
)

// StageOrder lists the stages in the order they happen.
var StageOrder = []string{StageLookup, StageConnect, StageTLS, StageGreeting, StageSetup, StageLogin, StageWork, StageTransfer}

// ValidStage reports whether name is one of StageOrder.
func ValidStage(name string) bool {
	for _, s := range StageOrder {
		if s == name {
			return true
		}
	}
	return false
}

// Timings holds how long one request spent in each stage. A stage it never reached is missing.
type Timings map[string]time.Duration

// recorder collects the Timings of one request. The hooks of net/http/httptrace also fire inside net.Dialer, so the
// same recorder times the lookup and the connection of a plain TCP dial.
type recorder struct {
	mu       sync.Mutex
	t        Timings
	dnsStart time.Time
	tlsStart time.Time
	connect  map[string]time.Time
}

func newRecorder() *recorder {
	return &recorder{t: Timings{}, connect: map[string]time.Time{}}
}

// context returns ctx with the hooks that fill the recorder.
func (r *recorder) context(ctx context.Context) context.Context {
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) {
			r.mu.Lock()
			r.dnsStart = time.Now()
			r.mu.Unlock()
		},
		DNSDone: func(httptrace.DNSDoneInfo) {
			r.mu.Lock()
			if !r.dnsStart.IsZero() {
				r.t[StageLookup] += time.Since(r.dnsStart)
				r.dnsStart = time.Time{}
			}
			r.mu.Unlock()
		},
		ConnectStart: func(network, addr string) {
			r.mu.Lock()
			r.connect[network+addr] = time.Now()
			r.mu.Unlock()
		},
		ConnectDone: func(network, addr string, err error) {
			r.mu.Lock()
			// Only the connection that was made counts. An attempt that failed, for example on a broken IPv6 route
			// while IPv4 answers, is part of the total but not of the connect stage.
			if start, ok := r.connect[network+addr]; ok && err == nil {
				r.t[StageConnect] += time.Since(start)
			}
			delete(r.connect, network+addr)
			r.mu.Unlock()
		},
		TLSHandshakeStart: func() {
			r.mu.Lock()
			r.tlsStart = time.Now()
			r.mu.Unlock()
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, _ error) {
			r.mu.Lock()
			if !r.tlsStart.IsZero() {
				r.t[StageTLS] += time.Since(r.tlsStart)
				r.tlsStart = time.Time{}
			}
			r.mu.Unlock()
		},
	})
}

// add books d on a stage.
func (r *recorder) add(stage string, d time.Duration) {
	if d < 0 {
		d = 0
	}
	r.mu.Lock()
	r.t[stage] += d
	r.mu.Unlock()
}

// timings returns a copy of what was recorded.
func (r *recorder) timings() Timings {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(Timings, len(r.t))
	for k, v := range r.t {
		out[k] = v
	}
	return out
}

// rest books on stage whatever of total the stages recorded so far do not explain, so that the stages add up to the
// time of the request.
func (r *recorder) rest(stage string, total time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var known time.Duration
	for name, d := range r.t {
		if name != stage {
			known += d
		}
	}
	if left := total - known; left > 0 {
		r.t[stage] = left
	}
}

// total is the time a request counts as: all of it, or without the lookup when the check leaves that out.
func (o Options) total(took time.Duration, t Timings) time.Duration {
	if o.ExcludeLookup {
		took -= t[StageLookup]
	}
	if took < 0 {
		took = 0
	}
	return took
}

// stageMedians returns, for every stage, the median over the attempts that reached it.
func stageMedians(list []Timings) map[string]time.Duration {
	if len(list) == 0 {
		return nil
	}
	by := map[string][]time.Duration{}
	for _, t := range list {
		for stage, d := range t {
			by[stage] = append(by[stage], d)
		}
	}
	out := make(map[string]time.Duration, len(by))
	for stage, ds := range by {
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		n := len(ds)
		if n%2 == 1 {
			out[stage] = ds[n/2]
		} else {
			out[stage] = (ds[n/2-1] + ds[n/2]) / 2
		}
	}
	return out
}

// dialTimed opens a TCP connection and records the lookup and the connect stage.
func dialTimed(ctx context.Context, d *net.Dialer, network, target string, rec *recorder) (net.Conn, error) {
	return d.DialContext(rec.context(ctx), network, target)
}

// StagesMillis turns the stages of a result into milliseconds for storage and the API.
func StagesMillis(stages map[string]time.Duration) map[string]float64 {
	if len(stages) == 0 {
		return nil
	}
	out := make(map[string]float64, len(stages))
	for stage, d := range stages {
		out[stage] = float64(d) / float64(time.Millisecond)
	}
	return out
}

// maxStageMillis is the longest time one stage can have in a stored breakdown: a day. A satellite that reports more
// is wrong.
const maxStageMillis = 24 * 60 * 60 * 1000

// CleanStages keeps the stages a satellite reported that this version knows and whose time is plausible.
func CleanStages(in map[string]float64) map[string]float64 {
	var out map[string]float64
	for stage, v := range in {
		if !ValidStage(stage) || !(v >= 0 && v <= maxStageMillis) {
			continue
		}
		if out == nil {
			out = make(map[string]float64, len(in))
		}
		out[stage] = v
	}
	return out
}
