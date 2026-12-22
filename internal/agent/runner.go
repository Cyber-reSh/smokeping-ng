package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/agenthub"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/contain"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/trace"
)

type running struct {
	sig    string
	cancel context.CancelFunc
}

// Runner is the agent at work: it asks for its checks every satellite.poll_seconds, measures each at the slots of its
// step and delivers the rounds every satellite.push_seconds. Rounds wait in a buffer while the server cannot be reached.
type Runner struct {
	srv     Server
	probes  map[string]probe.Probe
	tracer  trace.Tracer
	local   probe.Guard
	clock   scheduler.Clock
	version string
	log     *slog.Logger
	buf     Buffer

	delivering sync.Mutex // one delivery at a time; it guards spool
	spool      *spool     // nil keeps the waiting rounds in memory only

	mu      sync.Mutex
	poll    time.Duration
	push    time.Duration
	keep    time.Duration
	most    int // largest delivery in bytes, from the server
	server  probe.Guard
	limit   *probe.Limiter // the budget of every address, with the limits of the server
	jobs    map[int64]*running
	problem string

	statusPath   string
	statusErr    string
	connected    bool
	lastContact  *time.Time
	lastDelivery *time.Time
}

// NewRunner builds a runner. local is the guard of the allowed networks of the agent; nil allows what the server
// allows. The intervals start at the defaults of the settings and follow the server from its first answer.
func NewRunner(srv Server, probes map[string]probe.Probe, tracer trace.Tracer, local probe.Guard, clock scheduler.Clock, version string) *Runner {
	return &Runner{srv: srv, probes: probes, tracer: tracer, local: local, clock: clock, version: version, log: slog.Default(),
		poll: 15 * time.Second, push: 10 * time.Second, keep: 24 * time.Hour, most: agenthub.DefaultMaxBatchBytes, jobs: map[int64]*running{},
		limit: probe.NewLimiter(clock.Now)}
}

// Problem returns the latest reason the agent could not reach or use the server; empty when all is well.
func (r *Runner) Problem() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.problem
}

func (r *Runner) buffered() int { return r.buf.Len() }

func (r *Runner) setProblem(err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	r.mu.Lock()
	changed := msg != r.problem
	r.problem = msg
	r.connected = err == nil
	if err == nil {
		r.lastContact = timePtr(r.clock.Now())
	}
	r.mu.Unlock()
	switch {
	case changed && msg != "":
		r.log.Error("The satellite cannot work with the server.", "problem", msg)
	case changed:
		r.log.Info("The satellite reaches the server again.")
	}
}

func (r *Runner) wait(ctx context.Context, d time.Duration) bool {
	t := r.clock.NewTimer(d)
	select {
	case <-ctx.Done():
		t.Stop()
		return false
	case <-t.C():
		return true
	}
}

// Run works until ctx ends.
func (r *Runner) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.refresh(ctx, &wg)
	wg.Add(1)
	go func() {
		defer wg.Done()
		r.pushLoop(ctx)
	}()
	for {
		r.mu.Lock()
		poll := r.poll
		r.mu.Unlock()
		if !r.wait(ctx, poll) {
			r.stop()
			return nil
		}
		r.refresh(ctx, &wg)
	}
}

// refresh asks the server for the work and follows it.
func (r *Runner) refresh(ctx context.Context, wg *sync.WaitGroup) {
	jobs, err := r.srv.Jobs(ctx)
	if ctx.Err() != nil {
		return
	}
	defer r.writeStatus()
	if err != nil {
		r.setProblem(err)
		return
	}
	r.setProblem(nil)
	guard, gerr := probe.TargetGuard(jobs.AllowedNetworks, jobs.DeniedNetworks)
	r.mu.Lock()
	if jobs.PollSeconds > 0 {
		r.poll = time.Duration(jobs.PollSeconds) * time.Second
	}
	if jobs.PushSeconds > 0 {
		r.push = time.Duration(jobs.PushSeconds) * time.Second
	}
	r.keep = time.Duration(jobs.BufferHours) * time.Hour
	if jobs.MaxBatchBytes > 0 {
		r.most = jobs.MaxBatchBytes
	}
	if gerr == nil {
		r.server = guard
	}
	if jobs.RateWindowSeconds > 0 {
		r.limit.Set(jobs.MaxPacketsPerSecond, jobs.MaxConnectionsPerSecond, time.Duration(jobs.RateWindowSeconds)*time.Second)
		r.limit.RememberNames(time.Duration(jobs.NameCacheSeconds) * time.Second)
	}
	want := map[int64]agenthub.Job{}
	for _, j := range jobs.Jobs {
		want[j.ID] = j
	}
	for id, run := range r.jobs {
		if j, ok := want[id]; !ok || signature(j) != run.sig {
			run.cancel()
			delete(r.jobs, id)
		}
	}
	for id, j := range want {
		if _, ok := r.jobs[id]; ok || j.StepSeconds <= 0 {
			continue
		}
		jctx, cancel := context.WithCancel(ctx)
		r.jobs[id] = &running{sig: signature(j), cancel: cancel}
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.loop(jctx, j)
		}()
	}
	r.mu.Unlock()
	if gerr != nil {
		r.log.Error("The allowed networks of the server cannot be read; the checks keep the previous list.", "problem", gerr.Error())
	}
	for _, tj := range jobs.Traces {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.runTrace(ctx, tj)
		}()
	}
}

func signature(j agenthub.Job) string {
	b, _ := json.Marshal(j)
	return string(b)
}

func (r *Runner) loop(ctx context.Context, j agenthub.Job) {
	step := time.Duration(j.StepSeconds) * time.Second
	off := scheduler.OffsetFor(j.ID, step)
	for {
		now := r.clock.Now()
		if !r.wait(ctx, scheduler.NextSlot(now, step, off).Sub(now)) {
			return
		}
		slot := scheduler.LatestSlot(r.clock.Now(), step, off)
		r.mu.Lock()
		server := r.server
		r.mu.Unlock()
		round := measure(ctx, r.probes, j, server, r.local, r.limit, slot)
		if ctx.Err() != nil {
			return
		}
		r.buf.Add(round)
	}
}

func (r *Runner) pushLoop(ctx context.Context) {
	for {
		r.mu.Lock()
		push := r.push
		r.mu.Unlock()
		if !r.wait(ctx, push) {
			return
		}
		r.deliver(ctx)
	}
}

// deliver sends the buffer in parts no larger than the server takes. When a part fails, it and the rest go back,
// marked late, and wait for the next try, also across a restart when there is a buffer file.
func (r *Runner) deliver(ctx context.Context) {
	r.delivering.Lock()
	defer r.delivering.Unlock()
	defer r.writeStatus()
	forget := func(n int) {
		if r.spool != nil {
			r.spool.forget(n)
		}
	}
	r.mu.Lock()
	keep, most := r.keep, r.most
	r.mu.Unlock()
	if n := r.buf.Trim(r.clock.Now(), keep); n > 0 {
		forget(n)
		r.log.Warn("Rounds waited longer than satellite.buffer_hours and were dropped.", "rounds", n)
	}
	rest := r.buf.Take(r.buf.Len())
	for len(rest) > 0 {
		b := agenthub.Batch{Version: r.version, SentAt: r.clock.Now().UTC()}
		b.Rounds, rest = part(b, rest, most)
		if _, err := r.srv.Push(ctx, b); err != nil {
			r.buf.Return(append(b.Rounds, rest...))
			r.setProblem(err)
			r.keepWaiting()
			return
		}
		forget(len(b.Rounds))
		r.setProblem(nil)
		r.mu.Lock()
		r.lastDelivery = timePtr(r.clock.Now())
		r.mu.Unlock()
	}
	if r.spool != nil {
		r.spool.clear()
	}
}

// part takes rounds from the front while the batch stays within most bytes as JSON; it takes at least one round.
func part(b agenthub.Batch, rounds []agenthub.Round, most int) ([]agenthub.Round, []agenthub.Round) {
	b.Rounds = []agenthub.Round{}
	envelope, _ := json.Marshal(b)
	size := len(envelope)
	n := 0
	for n < len(rounds) {
		raw, _ := json.Marshal(rounds[n])
		if n > 0 && size+len(raw)+1 > most {
			break
		}
		size += len(raw) + 1 // the comma between rounds
		n++
	}
	return rounds[:n:n], rounds[n:]
}

func (r *Runner) runTrace(ctx context.Context, tj agenthub.TraceJob) {
	res := agenthub.TraceResult{ID: tj.ID}
	r.mu.Lock()
	server := r.server
	r.mu.Unlock()
	// A trace stays inside the same networks as every check of this agent, and the server cannot ask for
	// more hops, packets or waiting than its own trace settings allow.
	opts := registryTraceLimits().bound(tj.Options)
	tctx, cancel := context.WithTimeout(ctx, time.Duration(opts.MaxHops+1)*max(opts.Timeout, time.Second))
	defer cancel()
	var out trace.Result
	err := probe.CheckAddress(tctx, tj.Address, both(server, r.local))
	if err == nil {
		if crash := contain.Do("a path trace", func() { out, err = r.tracer.Trace(tctx, tj.Address, opts) }); crash != nil {
			err = crash
		}
	}
	if err != nil {
		res.Problem = err.Error()
	} else {
		res.Result = out
	}
	if err := r.srv.Trace(ctx, res); err != nil && ctx.Err() == nil {
		r.log.Warn("The result of a trace could not be delivered.", "address", tj.Address, "problem", err.Error())
	}
}

// traceLimits are the largest trace options the agent runs.
type traceLimits struct {
	maxHops, probesPerHop, silentHops int
	timeout                           time.Duration
}

// registryTraceLimits takes the limits from the upper bounds of the trace settings, which the server checks
// for its own traces as well.
func registryTraceLimits() traceLimits {
	upper := func(key string) int {
		if s, ok := config.Lookup(key); ok && s.Max != nil {
			return int(*s.Max)
		}
		return 0
	}
	return traceLimits{
		maxHops:      upper("trace.max_hops"),
		probesPerHop: upper("trace.probes_per_hop"),
		silentHops:   upper("trace.give_up_after_silent_hops"),
		timeout:      time.Duration(upper("trace.timeout_ms")) * time.Millisecond,
	}
}

// bound lowers every option above its limit to the limit. Zero values keep their meaning for the tracer; a
// limit of zero means the registry gave none.
func (l traceLimits) bound(o trace.Options) trace.Options {
	clamp := func(v, most int) int {
		if v < 0 {
			return 0
		}
		if most > 0 && v > most {
			return most
		}
		return v
	}
	o.MaxHops = clamp(o.MaxHops, l.maxHops)
	o.ProbesPerHop = clamp(o.ProbesPerHop, l.probesPerHop)
	o.GiveUpAfterSilentHops = clamp(o.GiveUpAfterSilentHops, l.silentHops)
	if o.Timeout < 0 {
		o.Timeout = 0
	}
	if l.timeout > 0 && o.Timeout > l.timeout {
		o.Timeout = l.timeout
	}
	return o
}

// both applies two guards; a nil guard allows every address.
func both(a, b probe.Guard) probe.Guard {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	return func(ip netip.Addr) error {
		if err := a(ip); err != nil {
			return err
		}
		return b(ip)
	}
}

// measure runs one round of a job, the way the scheduler of the server does.
func measure(ctx context.Context, probes map[string]probe.Probe, j agenthub.Job, server, local probe.Guard, limit *probe.Limiter, slot time.Time) agenthub.Round {
	round := agenthub.Round{CheckID: j.ID, At: slot.UTC()}
	p := probes[j.Kind]
	if p == nil {
		round.Problem = fmt.Sprintf("This agent cannot measure checks of the kind %q. Update the agent to the version of the server.", j.Kind)
		return round
	}
	// A ping has no connection the guard could watch, so its address is checked here as well as in the probe. The
	// other kinds apply the guard to every connection they make, for DNS to the resolver.
	guard := both(server, local)
	if j.Kind == "icmp" {
		// A silent name server must not hold the round: the probe judges the address it really pings once more.
		c, cancel := context.WithTimeout(ctx, max(j.Options.Timeout, time.Second))
		err := probe.CheckAddress(c, j.Address, guard)
		cancel()
		if err != nil {
			round.Problem = err.Error()
			return round
		}
	}
	opts := j.Options
	opts.Guard = guard
	if err := limit.Charge(ctx, j.Kind, j.Address, opts); err != nil {
		round.Problem = err.Error()
		return round
	}
	var res probe.Result
	var err error
	if crash := contain.Do(fmt.Sprintf("the check %d (%s)", j.ID, j.Kind), func() { res, err = p.Run(ctx, j.Address, opts) }); crash != nil {
		err = crash
	}
	switch {
	case err == nil:
		if len(res.RTTs) == 0 {
			round.Problem = res.Note
		}
		round.Notice = res.Notice
	case errors.Is(err, probe.ErrHostUnresolvable):
		res = probe.Result{Sent: opts.Count}
		round.Problem = err.Error()
	default:
		round.Problem = err.Error() // a local problem says nothing about the host: a gap
		return round
	}
	round.Sent = res.Sent
	round.RTTs = make([]float64, len(res.RTTs))
	for i, d := range res.RTTs {
		round.RTTs[i] = float64(d) / float64(time.Millisecond)
	}
	round.Stages = probe.StagesMillis(res.Stages)
	return round
}
