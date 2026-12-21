package trace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/contain"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/store"
)

// Sources of a trace.
const (
	SourceAlarm  = "alarm"
	SourceManual = "manual"
)

// Record is a saved trace as the API shows it.
type Record struct {
	ID           int64     `json:"id"`
	TargetID     int64     `json:"targetId"`
	AlertEventID int64     `json:"alertEventId"` // 0 for a trace that a person asked for
	At           time.Time `json:"at"`
	Source       string    `json:"source"` // "alarm" or "manual"
	Address      string    `json:"address"`
	Status       string    `json:"status"` // "done" or "failed"
	Error        string    `json:"error,omitempty"`
	Reached      bool      `json:"reached"`
	Hops         []Hop     `json:"hops"`
	Path         string    `json:"path"` // the path the trace measured over
}

func recordOf(t store.Trace) (Record, error) {
	r := Record{ID: t.ID, TargetID: t.TargetID, AlertEventID: t.AlertEventID, At: t.At, Source: t.Source,
		Address: t.Address, Status: t.Status, Error: t.Error, Reached: t.Reached, Hops: []Hop{}, Path: t.PathName}
	if len(t.Hops) > 0 {
		if err := json.Unmarshal(t.Hops, &r.Hops); err != nil {
			return Record{}, fmt.Errorf("trace %d has unreadable hops: %w", t.ID, err)
		}
	}
	if r.Hops == nil {
		r.Hops = []Hop{}
	}
	return r, nil
}

// Service runs traces for alarms and on request, keeps their number within the limits of the settings and
// saves the results. It reads the settings trace.* at every use, so a change applies to the next trace.
type Service struct {
	st  *store.Store
	t   Tracer
	now func() time.Time
	log *slog.Logger

	root   context.Context // ends with Close; traces and waiting alarms stop with it
	cancel context.CancelFunc

	mu      sync.Mutex
	cond    *sync.Cond
	vals    config.Values
	running int
	last    map[hostPath]time.Time  // the latest automatic trace per host and path
	pending map[int64]chan struct{} // alarm number to a channel that closes when its trace is saved or dropped
	agents  func(path int64) Tracer // measures from the agent of a path; nil when agents are not wired
}

// SetAgentTracers sets where the traces of agent paths run: f returns a Tracer that asks the agent of the path.
func (s *Service) SetAgentTracers(f func(path int64) Tracer) {
	s.mu.Lock()
	s.agents = f
	s.mu.Unlock()
}

// NewService creates the service. Call Close when the program stops.
func NewService(st *store.Store, t Tracer, vals config.Values, now func() time.Time) *Service {
	root, cancel := context.WithCancel(context.Background())
	s := &Service{st: st, t: t, now: now, log: slog.Default(), root: root, cancel: cancel, vals: vals,
		last: map[hostPath]time.Time{}, pending: map[int64]chan struct{}{}}
	s.cond = sync.NewCond(&s.mu)
	context.AfterFunc(root, func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	})
	return s
}

// Close stops running traces and the alarms that wait for a free place.
func (s *Service) Close() { s.cancel() }

// SetValues replaces the settings.
func (s *Service) SetValues(v config.Values) {
	s.mu.Lock()
	s.vals = v
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *Service) values() config.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vals
}

func errBusy() error {
	return apperr.New("trace_busy", "Other traces are running and all places are taken.",
		"Wait until one has finished and try again. The setting trace.max_concurrent sets how many traces run at the same time.")
}

// ErrDisabled is returned while the path trace is switched off or not available.
var ErrDisabled = apperr.New("trace_disabled", "The path trace is switched off.",
	"Switch it on with the setting trace.enabled under Settings.")

// acquire takes one of the places for running traces. With wait it waits for a free place, without it
// answers trace_busy at once.
func (s *Service) acquire(wait bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.running >= s.vals.Int("trace.max_concurrent") {
		if !wait {
			return errBusy()
		}
		if err := s.root.Err(); err != nil {
			return err
		}
		s.cond.Wait()
	}
	s.running++
	return nil
}

func (s *Service) release() {
	s.mu.Lock()
	s.running--
	s.cond.Broadcast()
	s.mu.Unlock()
}

// OnAlarm is part of the alarm sink: when an alarm starts it measures the path to the host in the background.
// It never blocks. A host that was traced less than trace.min_interval_seconds ago is skipped.
func (s *Service) OnAlarm(ev store.AlertEvent) {
	if ev.Kind != store.EventRaised || ev.ID == 0 {
		return
	}
	v := s.values()
	if v.String("trace.enabled") != "on" || v.String("trace.on_alarm") != "on" {
		return
	}
	path, ok := s.pathOf(ev.CheckID)
	if !ok {
		return // an agent measures this path and agents are not wired
	}
	now := s.now()
	key := hostPath{ev.TargetID, path.ID}
	s.mu.Lock()
	if last, ok := s.last[key]; ok && now.Sub(last) < v.Duration("trace.min_interval_seconds") {
		s.mu.Unlock()
		return
	}
	s.last[key] = now
	done := make(chan struct{})
	s.pending[ev.ID] = done
	s.mu.Unlock()
	go s.alarmTrace(ev, path, done)
}

// hostPath is the key of the pause between automatic traces.
type hostPath struct{ target, path int64 }

// pathOf returns the path of the row that raised an alarm: the path Server for a check itself or when the row is
// unknown. It reports false for a path that an agent measures while agents are not wired.
func (s *Service) pathOf(checkID int64) (store.Path, bool) {
	ctx := s.root
	id := store.ServerPathID
	if checkID != 0 {
		if c, err := s.st.GetCheck(ctx, checkID); err == nil && c.ParentID != 0 {
			id = c.PathID
		}
	}
	p, err := s.st.GetPath(ctx, id)
	if err != nil {
		return store.Path{ID: store.ServerPathID}, true
	}
	s.mu.Lock()
	agents := s.agents
	s.mu.Unlock()
	return p, p.Kind == store.PathServer || agents != nil
}

func (s *Service) alarmTrace(ev store.AlertEvent, path store.Path, done chan struct{}) {
	defer contain.Catch("the path trace of an alarm")
	defer func() {
		s.mu.Lock()
		delete(s.pending, ev.ID)
		s.mu.Unlock()
		close(done)
	}()
	if err := s.acquire(true); err != nil {
		return
	}
	defer s.release()
	if limit := s.values().Duration("trace.queue_max_seconds"); s.now().Sub(ev.At) > limit {
		s.log.Info("A path trace for an alarm was left out because it had waited too long.", "target", ev.TargetName)
		return
	}
	if _, err := s.measure(s.root, ev.TargetID, path, SourceAlarm, ev.ID); err != nil && s.root.Err() == nil {
		s.log.Warn("The path to a host could not be measured for an alarm.", "target", ev.TargetName, "problem", err.Error())
	}
}

// Run measures the path to a host now, for the button on the host page. It answers trace_busy at once when
// all places are taken. A failed measurement is saved and returned as an error as well.
func (s *Service) Run(ctx context.Context, targetID int64) (Record, error) {
	if s.values().String("trace.enabled") != "on" {
		return Record{}, ErrDisabled
	}
	if err := s.acquire(false); err != nil {
		return Record{}, err
	}
	defer s.release()
	server, err := s.st.GetPath(ctx, store.ServerPathID)
	if err != nil {
		server = store.Path{ID: store.ServerPathID}
	}
	return s.measure(ctx, targetID, server, SourceManual, 0)
}

// options builds the options of a trace: the settings trace.*, with the IP version and source address of the
// host's ping check where that check has its own.
func (s *Service) options(ctx context.Context, tg store.Target) (Options, error) {
	checks, err := s.st.ListChecksForTarget(ctx, tg.ID)
	if err != nil {
		return Options{}, err
	}
	own := config.CheckOverrides{}
	for _, c := range checks {
		if c.Kind == "icmp" && c.Enabled && c.ParentID == 0 {
			own = config.ParseCheckSettings(c.Settings)
			break
		}
	}
	return OptionsFromSettings(s.values(), own), nil
}

// OptionsFromSettings builds the options of a trace from the settings trace.* and the ping settings. The own
// settings of a ping check decide the IP version and the source address where they have them.
func OptionsFromSettings(v config.Values, own config.CheckOverrides) Options {
	eff := own.Resolve(v)
	return Options{
		MaxHops:               v.Int("trace.max_hops"),
		ProbesPerHop:          v.Int("trace.probes_per_hop"),
		Timeout:               v.Duration("trace.timeout_ms"),
		GiveUpAfterSilentHops: v.Int("trace.give_up_after_silent_hops"),
		ResolveNames:          v.String("trace.resolve_names") == "on",
		IPVersion:             eff.IPVersion,
		SourceAddress:         eff.SourceAddress,
	}
}

// readable turns the error of a trace into one that carries a message for people.
func readable(err error, timedOut bool) *apperr.Error {
	var ae *apperr.Error
	switch {
	case errors.As(err, &ae):
		return ae
	case timedOut || errors.Is(err, context.DeadlineExceeded):
		return apperr.New("trace_timeout", "The trace did not finish in the time that the settings allow.",
			"Raise trace.timeout_ms or lower trace.max_hops, or try again later.")
	}
	return apperr.New("trace_failed", fmt.Sprintf("The path could not be measured: %v.", err), "Try again in a moment.")
}

// measure runs one trace and saves it, also when it failed.
// measure traces the route to a host over a path: with the source address of the path when it has one, else with
// the settings of the host's ping check.
func (s *Service) measure(ctx context.Context, targetID int64, path store.Path, source string, eventID int64) (Record, error) {
	tg, err := s.st.GetTarget(ctx, targetID)
	if err != nil {
		return Record{}, err
	}
	if tg.Kind != store.KindHost {
		return Record{}, apperr.New("target_not_host", "Only hosts can be traced.", "Choose a host, not a folder.")
	}
	opts, err := s.options(ctx, tg)
	if err != nil {
		return Record{}, err
	}
	if path.SourceAddress != "" {
		opts.SourceAddress = path.SourceAddress
	}
	tracer, limit := s.t, time.Duration(opts.MaxHops+1)*opts.Timeout
	if path.Kind == store.PathAgent {
		s.mu.Lock()
		agents := s.agents
		s.mu.Unlock()
		if agents == nil {
			return Record{}, ErrDisabled
		}
		// The agent picks the trace up with its next question, so the wait grows by that interval.
		tracer, limit = agents(path.ID), limit+s.values().Duration("satellite.poll_seconds")+s.values().Duration("satellite.push_seconds")
	}
	tctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// A trace leaves no connection the guard could watch, so the address of the host is judged before it starts,
	// for a trace from an agent too: the agent applies its own networks on top.
	var res Result
	guard, terr := probe.TargetGuard(s.values().List("target.allowed_networks"), s.values().List("target.denied_networks"))
	if terr == nil {
		terr = probe.CheckAddress(tctx, tg.Address, guard)
	}
	if terr == nil {
		res, terr = tracer.Trace(tctx, tg.Address, opts)
	}
	if ctx.Err() != nil {
		return Record{}, ctx.Err()
	}

	rec := Record{TargetID: tg.ID, AlertEventID: eventID, At: s.now().UTC(), Source: source, Address: tg.Address, Hops: []Hop{}, Path: path.Name}
	if terr != nil {
		terr = readable(terr, tctx.Err() != nil)
		rec.Status, rec.Error = "failed", terr.Error()
	} else {
		MarkForSettings(res.Hops, s.values())
		rec.Status, rec.Address, rec.Reached = "done", res.Address, res.Reached
		if res.Hops != nil {
			rec.Hops = res.Hops
		}
	}
	hops, err := json.Marshal(rec.Hops)
	if err != nil {
		return Record{}, err
	}
	id, err := s.st.SaveTrace(ctx, store.Trace{TargetID: rec.TargetID, AlertEventID: rec.AlertEventID, At: rec.At, Source: rec.Source,
		Address: rec.Address, Status: rec.Status, Error: rec.Error, Reached: rec.Reached, Hops: hops, PathID: path.ID})
	if err != nil {
		s.log.Warn("A trace could not be saved.", "target", tg.Name, "problem", err.Error())
		return Record{}, apperr.New("trace_not_saved", "The trace could not be saved. The host may have been deleted while the trace ran.",
			"Reload the page and try again.")
	}
	rec.ID = id
	return rec, terr
}

// Get returns one saved trace.
func (s *Service) Get(ctx context.Context, id int64) (Record, error) {
	t, err := s.st.GetTrace(ctx, id)
	if err != nil {
		return Record{}, err
	}
	return recordOf(t)
}

// List returns the newest traces of a host first.
func (s *Service) List(ctx context.Context, targetID int64, limit int) ([]Record, error) {
	rows, err := s.st.ListTraces(ctx, targetID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	for _, t := range rows {
		r, err := recordOf(t)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// Summary returns the text about the path that belongs to an alarm: it waits up to wait for a trace that is
// still running and returns the empty text when the alarm has no trace in time.
func (s *Service) Summary(ctx context.Context, eventID int64, wait time.Duration) string {
	s.mu.Lock()
	done, running := s.pending[eventID]
	s.mu.Unlock()
	if running && wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-done:
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()
	}
	t, ok, err := s.st.TraceForEvent(ctx, eventID)
	if err != nil || !ok {
		return ""
	}
	if t.Status == "failed" {
		return "The path could not be measured: " + t.Error
	}
	r, err := recordOf(t)
	if err != nil {
		return ""
	}
	return Summarize(Result{Address: r.Address, Reached: r.Reached, Hops: r.Hops})
}

// Maintain deletes traces older than trace.keep_days.
func (s *Service) Maintain(ctx context.Context, now time.Time) {
	days := s.values().Int("trace.keep_days")
	n, err := s.st.PruneTraces(ctx, now.Add(-time.Duration(days)*24*time.Hour))
	if err != nil {
		s.log.Error("old traces could not be deleted", "problem", err.Error())
		return
	}
	if n > 0 {
		s.log.Info("old traces deleted", "traces", n)
	}
}
