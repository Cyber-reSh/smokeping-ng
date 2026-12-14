// Package scheduler runs the checks on their steps, stores the rounds and keeps the database tidy.
package scheduler

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"sync"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/probe"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// Observer is told about every finished round and about the maintenance times, for example to raise alarms.
type Observer interface {
	// Observe is called from the goroutine of the check, once per stored round. It must return quickly.
	Observe(r store.Round)
	// Maintain is called on the interval of retention.consolidate_interval_minutes.
	Maintain(ctx context.Context, now time.Time)
}

// Scheduler measures every enabled check once per step. Each check has its own fixed offset inside the
// step so that hundreds of checks do not fire at the same instant.
//
// After a pause (the machine slept, the clock jumped, a round took longer than the step) the scheduler
// continues with the next slot. Missed rounds stay a gap in the graph and are never made up in a burst.
type Scheduler struct {
	st     *store.Store
	probes map[string]probe.Probe
	clock  Clock
	log    *slog.Logger
	obs    Observer // set before Run with SetObserver

	mu      sync.Mutex
	vals    config.Values
	runCtx  context.Context
	sem     chan struct{}
	running map[int64]*runner
	lastErr map[int64]string
	stats   map[int64]*checkStat
	wg      sync.WaitGroup

	// Finished rounds wait in writeQueue for the writer, which saves many of them per transaction.
	writeQueue chan store.Round
	writerStop chan struct{}
	writerWG   sync.WaitGroup
}

// runner is the loop of one check. spec is what the loop was started with; a change restarts it.
type runner struct {
	spec   spec
	cancel context.CancelFunc
}

type spec struct {
	kind    string
	address string
	step    time.Duration
	own     config.CheckOverrides // the own ping settings of the check; empty fields follow the settings
}

// New creates a scheduler. probes maps a check kind such as "icmp" to its probe.
func New(st *store.Store, probes map[string]probe.Probe, vals config.Values, clock Clock) *Scheduler {
	return &Scheduler{
		st: st, probes: probes, vals: vals, clock: clock, log: slog.Default(),
		running: map[int64]*runner{}, lastErr: map[int64]string{}, stats: map[int64]*checkStat{},
	}
}

// SetObserver sets who is told about finished rounds. Call it before Run.
func (s *Scheduler) SetObserver(o Observer) { s.obs = o }

// SetValues replaces the settings. Steps, packet counts and retention take effect at the next round or run;
// check.max_parallel is read when Run starts.
func (s *Scheduler) SetValues(v config.Values) {
	s.mu.Lock()
	s.vals = v
	s.mu.Unlock()
}

func (s *Scheduler) values() config.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vals
}

// LastError returns the readable problem of the latest round of a check, or false when it went well.
func (s *Scheduler) LastError(checkID int64) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	msg, ok := s.lastErr[checkID]
	return msg, ok && msg != ""
}

func (s *Scheduler) setErr(checkID int64, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if msg == "" {
		delete(s.lastErr, checkID)
		return
	}
	s.lastErr[checkID] = msg
}

// Run starts all checks, the writer and the maintenance loop and blocks until ctx is cancelled.
// Rounds that are finished when the checks stop are still saved before Run returns.
func (s *Scheduler) Run(ctx context.Context) error {
	s.mu.Lock()
	s.runCtx = ctx
	s.sem = make(chan struct{}, s.vals.Int("check.max_parallel"))
	s.writeQueue = make(chan store.Round, s.vals.Int("store.write_queue_rounds"))
	s.writerStop = make(chan struct{})
	batch := s.vals.Int("store.write_batch_rounds")
	s.mu.Unlock()
	s.writerWG.Add(1)
	go s.writer(s.writeQueue, s.writerStop, batch)

	if err := s.Reload(ctx); err != nil {
		return err
	}
	s.wg.Add(1)
	go s.maintenance(ctx)

	<-ctx.Done()
	s.mu.Lock()
	for _, r := range s.running {
		r.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
	close(s.writerStop)
	s.writerWG.Wait()
	return nil
}

// writer saves the finished rounds. It takes everything that has queued up while the previous transaction
// ran, up to batch rounds, and writes it in one step: a single round is saved at once, and the steps grow
// by themselves when many checks finish together. After stop it saves what is left and ends.
func (s *Scheduler) writer(queue <-chan store.Round, stop <-chan struct{}, batch int) {
	defer s.writerWG.Done()
	rounds := make([]store.Round, 0, batch)
	flush := func() {
		if len(rounds) == 0 {
			return
		}
		if err := s.st.AppendRounds(context.Background(), rounds); err != nil {
			s.log.Error("rounds could not be saved", "rounds", len(rounds), "problem", err.Error())
		}
		rounds = rounds[:0]
	}
	fill := func() {
		for len(rounds) < batch {
			select {
			case r := <-queue:
				rounds = append(rounds, r)
			default:
				return
			}
		}
	}
	for {
		select {
		case r := <-queue:
			rounds = append(rounds[:0], r)
			fill()
			flush()
		case <-stop:
			for {
				fill()
				if len(rounds) == 0 {
					return
				}
				flush()
			}
		}
	}
}

// Reload reads the checks again: new ones start, removed or disabled ones stop and changed ones restart.
func (s *Scheduler) Reload(ctx context.Context) error {
	checks, err := s.st.ListChecks(ctx)
	if err != nil {
		return err
	}
	targets, err := s.st.ListTargets(ctx)
	if err != nil {
		return err
	}
	addr := make(map[int64]string, len(targets))
	for _, t := range targets {
		if t.Kind == store.KindHost {
			addr[t.ID] = t.Address
		}
	}

	vals := s.values()
	desired := map[int64]spec{}
	for _, c := range checks {
		a, isHost := addr[c.TargetID]
		if !c.Enabled || !isHost {
			continue
		}
		if s.probes[c.Kind] == nil {
			s.setErr(c.ID, fmt.Sprintf("No probe is available for the check kind %q. Update Smokeping-ng or change the check.", c.Kind))
			continue
		}
		desired[c.ID] = spec{kind: c.Kind, address: a, step: stepFor(c, vals), own: config.ParseCheckSettings(c.Settings)}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runCtx == nil {
		return apperr.New("scheduler_not_running", "The scheduler is not running.", "Start the server before reloading checks.")
	}
	for id, r := range s.running {
		if want, ok := desired[id]; !ok || want != r.spec {
			r.cancel()
			delete(s.running, id)
			if !ok {
				delete(s.lastErr, id)
			}
			delete(s.stats, id)
		}
	}
	for id, sp := range desired {
		if _, ok := s.running[id]; ok {
			continue
		}
		cctx, cancel := context.WithCancel(s.runCtx)
		s.running[id] = &runner{spec: sp, cancel: cancel}
		s.wg.Add(1)
		go s.loop(cctx, id, sp)
	}
	return nil
}

// stepFor returns the step of a check: its own, or the setting check.step_seconds.
func stepFor(c store.Check, vals config.Values) time.Duration {
	if c.StepSeconds > 0 {
		return time.Duration(c.StepSeconds) * time.Second
	}
	return vals.Duration("check.step_seconds")
}

// offsetFor spreads checks over the step: a stable offset in [0, step) derived from the check ID.
func offsetFor(id int64, step time.Duration) time.Duration {
	ms := step.Milliseconds()
	if ms < 1 {
		return 0
	}
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(id))
	h := fnv.New64a()
	h.Write(buf[:])
	return time.Duration(h.Sum64()%uint64(ms)) * time.Millisecond
}

// latestSlot returns the newest slot at or before now. Slots lie at k*step+offset on the Unix timeline.
func latestSlot(now time.Time, step, offset time.Duration) time.Time {
	n, st, off := now.UnixMilli(), step.Milliseconds(), offset.Milliseconds()
	k := (n - off) / st
	if (n-off)%st < 0 {
		k--
	}
	return time.UnixMilli(k*st + off).UTC()
}

// nextSlot returns the first slot strictly after now.
func nextSlot(now time.Time, step, offset time.Duration) time.Time {
	return latestSlot(now, step, offset).Add(step)
}

func (s *Scheduler) loop(ctx context.Context, id int64, sp spec) {
	defer s.wg.Done()
	off := offsetFor(id, sp.step)
	var previous time.Time
	for {
		now := s.clock.Now()
		t := s.clock.NewTimer(nextSlot(now, sp.step, off).Sub(now))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C():
		}
		slot := latestSlot(s.clock.Now(), sp.step, off)
		if !previous.IsZero() && slot.Sub(previous) > sp.step {
			s.noteSkip(id, sp.step)
		}
		previous = slot
		s.measure(ctx, id, sp, slot)
	}
}

// options returns the settings of one round: the own settings of the check where it has them, the
// global settings otherwise. A change of a global setting applies from the next round on.
func (s *Scheduler) options(sp spec) probe.Options {
	v := s.values()
	switch sp.kind {
	default: // "icmp"
		eff := sp.own.Resolve(v)
		return probe.Options{
			Count:          eff.Count,
			PacketSize:     eff.PacketSize,
			IPVersion:      eff.IPVersion,
			SourceAddress:  eff.SourceAddress,
			PacketInterval: v.Duration("probe.icmp.packet_interval_ms"),
			Timeout:        v.Duration("probe.icmp.timeout_ms"),

			ResolveCacheTTL:    v.Duration("probe.icmp.dns_cache_seconds"),
			ReceiveBufferBytes: v.Int("probe.icmp.receive_buffer_kb") * 1024,
		}
	}
}

func (s *Scheduler) measure(ctx context.Context, id int64, sp spec, slot time.Time) {
	s.mu.Lock()
	sem := s.sem
	s.mu.Unlock()
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-ctx.Done():
		return
	}

	started := s.clock.Now()
	opts := s.options(sp)
	res, err := s.probes[sp.kind].Run(ctx, sp.address, opts)
	if ctx.Err() != nil {
		return
	}
	s.noteRound(id, sp.step, started.Sub(slot), s.clock.Now().Sub(started))
	switch {
	case err == nil:
		s.setErr(id, "")
	case errors.Is(err, probe.ErrHostUnresolvable):
		// A name that does not resolve is an unreachable target: store a fully lost round and keep the reason.
		s.setErr(id, err.Error())
		res = probe.Result{Sent: opts.Count}
	default:
		// A local problem (for example a forbidden socket) says nothing about the target: leave a gap.
		s.setErr(id, err.Error())
		s.log.Warn("check could not run", "check", id, "address", sp.address, "problem", err.Error())
		return
	}

	rtts := make([]float64, len(res.RTTs))
	for i, d := range res.RTTs {
		rtts[i] = float64(d) / float64(time.Millisecond)
	}
	round := store.Round{CheckID: id, At: slot, Sent: res.Sent, RTTs: rtts}
	if s.obs != nil {
		s.obs.Observe(round)
	}
	s.mu.Lock()
	queue := s.writeQueue
	s.mu.Unlock()
	select {
	case queue <- round:
	case <-ctx.Done():
	}
}

// maintenance condenses old rounds and deletes expired data on the interval of
// retention.consolidate_interval_minutes.
func (s *Scheduler) maintenance(ctx context.Context) {
	defer s.wg.Done()
	for {
		t := s.clock.NewTimer(s.values().Duration("retention.consolidate_interval_minutes"))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C():
		}
		v := s.values()
		levels, err := store.ParseLevels(v.List("retention.rollups"))
		if err != nil {
			s.log.Error("condensing skipped", "problem", err.Error())
			continue
		}
		if err := s.st.Consolidate(ctx, s.clock.Now(), levels, v.Int("retention.raw_days")); err != nil && ctx.Err() == nil {
			s.log.Error("condensing failed", "problem", err.Error())
		}
		if s.obs != nil {
			s.obs.Maintain(ctx, s.clock.Now())
		}
	}
}
