// Package agenthub is the side of the server that agents talk to: it hands out the checks of an agent, takes the
// rounds it measured, keeps a note per row and sends one message when an agent goes silent.
package agenthub

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/contain"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/store"
)

// OptionSource builds the options of a round from a check, as the scheduler does for the server.
type OptionSource interface {
	JobOptions(kind, address string, settings map[string]any) (probe.Options, error)
}

// Observer is told about every live round an agent delivered, for example to raise alarms.
type Observer interface{ Observe(store.Round) }

// Job is one row an agent measures.
type Job struct {
	ID          int64         `json:"id"`
	Kind        string        `json:"kind"`
	Address     string        `json:"address"`
	StepSeconds int           `json:"stepSeconds"`
	Options     probe.Options `json:"options"`
}

// DefaultMaxBatchBytes is the largest delivery the server asks of an agent: half of the 1 MiB the API reads per
// request, so that a long buffer after an outage goes out in parts the server takes.
const DefaultMaxBatchBytes = 512 << 10

// Jobs is the answer to an agent that asks for its work. The settings of the agents travel with it, so that they are
// changed in one place, on the server.
type Jobs struct {
	Jobs            []Job      `json:"jobs"`
	Traces          []TraceJob `json:"traces"`
	AllowedNetworks []string   `json:"allowedNetworks"`
	DeniedNetworks  []string   `json:"deniedNetworks"`
	PollSeconds     int        `json:"pollSeconds"`
	PushSeconds     int        `json:"pushSeconds"`
	BufferHours     int        `json:"bufferHours"`
	ServerTime      time.Time  `json:"serverTime"`
	MaxBatchBytes   int        `json:"maxBatchBytes"`
	// MaxClockSkewSeconds is the setting satellite.max_clock_skew_seconds, so that an agent can check its clock.
	MaxClockSkewSeconds int `json:"maxClockSkewSeconds"`
	// The limits per address (target.max_packets_per_second, target.max_connections_per_second and
	// target.rate_window_seconds) apply to the rounds of an agent too. A window of 0 comes from an older server.
	MaxPacketsPerSecond     int `json:"maxPacketsPerSecond"`
	MaxConnectionsPerSecond int `json:"maxConnectionsPerSecond"`
	RateWindowSeconds       int `json:"rateWindowSeconds"`
	// NameCacheSeconds is the setting target.dns_cache_seconds; an older server sends none, and 0 remembers no name.
	NameCacheSeconds int `json:"nameCacheSeconds"`
}

// Round is one round an agent measured. Problem says why a round could not run or why every packet was lost; a
// round without packets and with a problem leaves a gap. Late marks a round that waited in the buffer of the agent.
type Round struct {
	CheckID int64     `json:"checkId"`
	At      time.Time `json:"at"`
	Sent    int       `json:"sent"`
	RTTs    []float64 `json:"rtts"`
	// Stages is where the time went, per stage in milliseconds; older satellites send none.
	Stages  map[string]float64 `json:"stages,omitempty"`
	Problem string             `json:"problem,omitempty"`
	// Notice says what is wrong around a round that ran; older satellites send none.
	Notice string `json:"notice,omitempty"`
	Late   bool   `json:"late,omitempty"`
}

// Batch is what an agent delivers at once.
type Batch struct {
	Version string    `json:"version"`
	SentAt  time.Time `json:"sentAt"`
	Rounds  []Round   `json:"rounds"`
}

// Accepted says what became of a batch.
type Accepted struct {
	Accepted int `json:"accepted"`
	Dropped  int `json:"dropped"`
}

// Hub serves the agents. It is safe for concurrent use.
type Hub struct {
	st   *store.Store
	opts OptionSource
	now  func() time.Time
	log  *slog.Logger

	mu    sync.Mutex
	vals  config.Values
	obs   Observer
	sink  func(store.AlertEvent)
	notes map[int64]string // the latest note per row of an agent
	// notices holds what is wrong around the latest round of a row although it ran.
	notices map[int64]string
	traces  *traceQueue
}

// New builds a hub.
func New(st *store.Store, opts OptionSource, vals config.Values, now func() time.Time) *Hub {
	return &Hub{st: st, opts: opts, vals: vals, now: now, log: slog.Default(), notes: map[int64]string{}, notices: map[int64]string{}, traces: newTraceQueue()}
}

// SetValues replaces the settings.
func (h *Hub) SetValues(v config.Values) {
	h.mu.Lock()
	h.vals = v
	h.mu.Unlock()
}

// SetObserver sets who hears about live rounds. Call it before agents deliver.
func (h *Hub) SetObserver(o Observer) {
	h.mu.Lock()
	h.obs = o
	h.mu.Unlock()
}

// SetSink sets the function that is told when an agent goes offline or comes back, for example to send messages.
func (h *Hub) SetSink(f func(store.AlertEvent)) {
	h.mu.Lock()
	h.sink = f
	h.mu.Unlock()
}

func (h *Hub) values() config.Values {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.vals
}

func (h *Hub) setNote(id int64, note string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if note == "" {
		delete(h.notes, id)
	} else {
		h.notes[id] = note
	}
}

func (h *Hub) setNotice(id int64, notice string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if notice == "" {
		delete(h.notices, id)
	} else {
		h.notices[id] = notice
	}
}

// Notice returns what is wrong around the latest round of a row an agent measures although the round ran, for example
// that the name server of the agent gives no answer; empty when all is well.
func (h *Hub) Notice(id int64) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.notices[id]
}

// LastError returns the latest note of a row an agent measures, for the state lines of the checks.
func (h *Hub) LastError(id int64) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	note, ok := h.notes[id]
	return note, ok
}

// sendsCredentials reports whether a check carries credentials: a mail sign-in always, an HTTP check when it sends
// headers or a body, which may hold passwords or tokens.
func sendsCredentials(c store.Check, v config.Values) bool {
	if config.IsLoginKind(c.Kind) {
		m := config.ResolveMail(c.Kind, c.Settings, v)
		return m.SendsPassword() || m.SendsUsername() // a check at the depth ready carries nothing
	}
	if c.Kind != "http" {
		return false
	}
	h := config.ResolveHTTP(c.Settings, v)
	return len(h.Headers) > 0 || h.HeadersSealed != "" || h.Body != ""
}

// Jobs returns the work of an agent and notes the contact. secure says that the request of the agent came over TLS: a
// check with credentials goes out only then, as long as the setting satellite.credentials_need_tls is on.
func (h *Hub) Jobs(ctx context.Context, p store.Path, version string, secure bool) (Jobs, error) {
	now := h.now().UTC()
	if err := h.st.NoteAgentContact(ctx, p.ID, now, version, ""); err != nil {
		return Jobs{}, err
	}
	v := h.values()
	checks, err := h.st.ListChecks(ctx)
	if err != nil {
		return Jobs{}, err
	}
	targets, err := h.st.ListTargets(ctx)
	if err != nil {
		return Jobs{}, err
	}
	hosts := map[int64]string{}
	for _, t := range targets {
		if t.Kind == store.KindHost {
			hosts[t.ID] = t.Address
		}
	}
	byID := make(map[int64]store.Check, len(checks))
	for _, c := range checks {
		byID[c.ID] = c
	}
	out := Jobs{Jobs: []Job{}, Traces: h.traces.take(p.ID), AllowedNetworks: v.List("target.allowed_networks"),
		PollSeconds: v.Int("satellite.poll_seconds"), PushSeconds: v.Int("satellite.push_seconds"), BufferHours: v.Int("satellite.buffer_hours"), ServerTime: now,
		MaxBatchBytes: DefaultMaxBatchBytes, MaxClockSkewSeconds: v.Int("satellite.max_clock_skew_seconds"),
		MaxPacketsPerSecond: v.Int("target.max_packets_per_second"), MaxConnectionsPerSecond: v.Int("target.max_connections_per_second"),
		RateWindowSeconds: v.Int("target.rate_window_seconds"), NameCacheSeconds: v.Int("target.dns_cache_seconds")}
	if out.AllowedNetworks == nil {
		out.AllowedNetworks = []string{}
	}
	if out.DeniedNetworks = v.List("target.denied_networks"); out.DeniedNetworks == nil {
		out.DeniedNetworks = []string{}
	}
	for _, row := range checks {
		if row.ParentID == 0 || row.PathID != p.ID || !row.Enabled {
			continue
		}
		parent, ok := byID[row.ParentID]
		address, isHost := hosts[row.TargetID]
		if !ok || !parent.Enabled || !isHost {
			continue
		}
		if sendsCredentials(parent, v) && !p.AllowCredentials {
			h.setNote(row.ID, fmt.Sprintf("The satellite %s skips this check because it sends headers or a body, which can hold credentials. Allow it with the switch May run checks with credentials on the page Satellites.", p.Name))
			continue
		}
		if sendsCredentials(parent, v) && !secure && v.String("satellite.credentials_need_tls") == "on" {
			h.setNote(row.ID, fmt.Sprintf("The server keeps this check from the satellite %s: the satellite reaches the server over plain http, and the check carries credentials that would cross the network unencrypted. Give the satellite an https address of the server. If the server sits behind a proxy that ends TLS, add the proxy to the setting server.trusted_proxies so that its header X-Forwarded-Proto counts. The setting satellite.credentials_need_tls lifts the rule.", p.Name))
			continue
		}
		opts, err := h.opts.JobOptions(parent.Kind, address, parent.Settings)
		if err != nil {
			h.setNote(row.ID, err.Error())
			continue
		}
		if note, _ := h.LastError(row.ID); note != "" && sendsCredentials(parent, v) {
			h.setNote(row.ID, "") // the reason of the skip no longer holds
		}
		out.Jobs = append(out.Jobs, Job{ID: row.ID, Kind: parent.Kind, Address: address,
			StepSeconds: int(scheduler.StepOf(parent, v) / time.Second), Options: opts})
	}
	return out, nil
}

// ClockSkew is the error for a batch from an agent whose clock is off.
func clockSkew(name string, off, limit time.Duration) error {
	return apperr.New("clock_skew",
		fmt.Sprintf("The clock of the satellite %s is off by %s, more than the %s Smokeping-ng accepts, so its rounds were refused.", name, off.Round(time.Second), limit),
		"Set up time synchronisation (NTP) on the machine of the satellite, or raise the setting satellite.max_clock_skew_seconds.")
}

// MaxVersionLength is the number of characters kept of the version an agent reports.
const MaxVersionLength = 40

// Clip cuts s down to at most n characters.
func Clip(s string, n int) string {
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}

// Accept stores the rounds of a batch. It refuses the whole batch when the clock of the agent is off, and drops
// rounds of rows that do not belong to the agent or are switched off, and rounds older than the buffer of an agent
// can hold. Only live rounds reach the observer: the server judges by the time of a round, also when the agent does
// not mark it as late.
func (h *Hub) Accept(ctx context.Context, p store.Path, b Batch) (Accepted, error) {
	now := h.now().UTC()
	v := h.values()
	limit := v.Duration("satellite.max_clock_skew_seconds")
	if off := b.SentAt.Sub(now); off > limit || -off > limit {
		err := clockSkew(p.Name, max(off, -off), limit)
		if noteErr := h.st.NoteAgentProblem(ctx, p.ID, err.Error()); noteErr != nil {
			return Accepted{}, noteErr
		}
		return Accepted{}, err
	}
	if err := h.st.NoteAgentContact(ctx, p.ID, now, Clip(b.Version, MaxVersionLength), ""); err != nil {
		return Accepted{}, err
	}
	counts, err := h.counts(ctx, p)
	if err != nil {
		return Accepted{}, err
	}
	// A round waits at most for the next push and the silence after which an agent counts as offline before it is
	// late, and at most as long as the buffer holds before it is too old to be true.
	lateAfter := v.Duration("satellite.push_seconds") + v.Duration("satellite.offline_after_seconds") + limit
	oldest := now.Add(-v.Duration("satellite.buffer_hours") - lateAfter)
	longest := v.Int("satellite.max_problem_characters")
	var res Accepted
	var keep []store.Round
	var live []store.Round
	for _, r := range b.Rounds {
		count, own := counts[r.CheckID]
		if !own || !plausible(r, count, oldest, now.Add(limit)) {
			res.Dropped++
			continue
		}
		res.Accepted++
		h.setNote(r.CheckID, Clip(r.Problem, longest))
		h.setNotice(r.CheckID, Clip(r.Notice, longest))
		if r.Sent == 0 {
			continue // the round could not run: a gap, its note says why
		}
		round := store.Round{CheckID: r.CheckID, At: r.At.UTC(), Sent: r.Sent, RTTs: r.RTTs, Stages: probe.CleanStages(r.Stages)}
		keep = append(keep, round)
		if !r.Late && now.Sub(r.At) <= lateAfter {
			live = append(live, round)
		}
	}
	if res.Dropped > 0 {
		h.log.Warn("A satellite delivered rounds of checks it does not measure, or rounds that cannot be true; they were dropped.", "path", p.Name, "dropped", res.Dropped)
	}
	if len(keep) > 0 {
		if err := h.st.AppendRounds(ctx, keep); err != nil {
			return Accepted{}, err
		}
	}
	h.mu.Lock()
	obs := h.obs
	h.mu.Unlock()
	if obs != nil {
		for _, r := range live {
			obs.Observe(r)
		}
	}
	return res, nil
}

// CheckOffline sends one message for every agent that stayed silent longer than satellite.offline_after_seconds and one
// when it is back. An agent that never called in is not counted as offline.
func (h *Hub) CheckOffline(ctx context.Context) {
	paths, err := h.st.ListPaths(ctx)
	if err != nil {
		h.log.Error("The satellites could not be read, so their contact was not checked.", "problem", err.Error())
		return
	}
	now := h.now().UTC()
	after := h.values().Duration("satellite.offline_after_seconds")
	for _, p := range paths {
		if p.Kind != store.PathAgent || p.LastSeen.IsZero() {
			continue
		}
		silent := now.Sub(p.LastSeen) > after
		if silent == p.Offline {
			continue
		}
		ev := store.AlertEvent{At: now, RuleName: "Satellite offline", TargetName: "Satellite " + p.Name}
		if silent {
			ev.Kind = store.EventRaised
			ev.Message = fmt.Sprintf("Satellite %s is offline: it was last heard of at %s. Its graphs show a gap until it is back.", p.Name, p.LastSeen.Format(time.RFC3339))
		} else {
			ev.Kind = store.EventCleared
			ev.Message = fmt.Sprintf("Satellite %s is back online.", p.Name)
		}
		id, err := h.st.RecordAgentEvent(ctx, p.ID, silent, ev)
		if err != nil {
			h.log.Error("The change of a satellite could not be saved.", "path", p.Name, "problem", err.Error())
			continue
		}
		ev.ID = id
		h.mu.Lock()
		sink := h.sink
		h.mu.Unlock()
		if sink != nil {
			sink(ev)
		}
	}
}

// Watch checks the contact of the agents until ctx ends, several times within satellite.offline_after_seconds.
func (h *Hub) Watch(ctx context.Context) {
	for {
		every := max(5*time.Second, h.values().Duration("satellite.offline_after_seconds")/6)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
			_ = contain.Do("the watch over the satellites", func() { h.CheckOffline(ctx) })
		}
	}
}

// counts returns the rows of the agent of p with the number of packets a round of each sends.
func (h *Hub) counts(ctx context.Context, p store.Path) (map[int64]int, error) {
	checks, err := h.st.ListChecks(ctx)
	if err != nil {
		return nil, err
	}
	targets, err := h.st.ListTargets(ctx)
	if err != nil {
		return nil, err
	}
	hosts := map[int64]string{}
	for _, t := range targets {
		hosts[t.ID] = t.Address
	}
	byID := make(map[int64]store.Check, len(checks))
	for _, c := range checks {
		byID[c.ID] = c
	}
	out := map[int64]int{}
	for _, row := range checks {
		if row.ParentID == 0 || row.PathID != p.ID {
			continue
		}
		parent, ok := byID[row.ParentID]
		if !ok || !parent.Enabled || !row.Enabled {
			continue
		}
		opts, err := h.opts.JobOptions(parent.Kind, hosts[row.TargetID], parent.Settings)
		if err != nil {
			out[row.ID] = 0 // the check cannot run: only rounds without packets fit
			continue
		}
		out[row.ID] = opts.Count
	}
	return out, nil
}

// plausible says whether a round can be true: no more packets than its check sends, no more answers than packets,
// no negative times and no time before oldest or after latest.
func plausible(r Round, count int, oldest, latest time.Time) bool {
	if r.Sent < 0 || r.Sent > count || len(r.RTTs) > r.Sent || r.At.Before(oldest) || r.At.After(latest) {
		return false
	}
	for _, v := range r.RTTs {
		if v < 0 {
			return false
		}
	}
	return true
}
