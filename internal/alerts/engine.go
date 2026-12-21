package alerts

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/store"
)

// Engine checks every finished round against the alert rules. The state of each rule and check is kept in
// memory; alarms that start or end are written to the database together with a history entry.
type Engine struct {
	reloadMu sync.Mutex

	st  *store.Store
	log *slog.Logger
	now func() time.Time

	sink        func(store.AlertEvent) // told about every alarm that started or ended, after it is saved
	maintainers []func(context.Context, time.Time)

	mu    sync.Mutex
	vals  config.Values
	byChk map[int64][]*ruleRef // the rules that apply to a check
	pairs map[pairKey]*pair
}

type pairKey struct{ rule, check int64 }

// ruleRef is a rule as the engine uses it.
type ruleRef struct {
	rule store.AlertRule
	sig  string // changes when the limits change, so that counting starts again
}

// pair is the state of one rule on one check.
type pair struct {
	rule        store.AlertRule
	target      string
	targetID    int64
	kind        string // the kind of the check, which decides how the messages call what was sent
	pathName    string // the path of the row; empty for a check that measures one path only
	pathGroup   int64  // the check of the row when it measures two or more paths
	pathCount   int
	sig         string
	active      bool
	since       time.Time
	over, under int
}

// New creates an engine. now tells the time of a history entry.
func New(st *store.Store, vals config.Values, now func() time.Time) *Engine {
	if now == nil {
		now = time.Now
	}
	return &Engine{st: st, vals: vals, now: now, log: slog.Default(),
		byChk: map[int64][]*ruleRef{}, pairs: map[pairKey]*pair{}}
}

// SetSink sets the function that is told about every alarm that starts or ends, for example to send notifications.
// It runs after the alarm is saved and must not block. Call it before the engine observes rounds.
func (e *Engine) SetSink(f func(store.AlertEvent)) { e.sink = f }

// AddMaintainer registers a function that runs after the engine's own upkeep in every call of Maintain, for
// example to delete old data that belongs to alarms. Call it before the scheduler starts.
func (e *Engine) AddMaintainer(f func(context.Context, time.Time)) {
	e.maintainers = append(e.maintainers, f)
}

// announce passes a saved event on to the sink.
func (e *Engine) announce(ev store.AlertEvent) {
	if e.sink != nil {
		e.sink(ev)
	}
}

// SetValues replaces the settings.
func (e *Engine) SetValues(v config.Values) {
	e.mu.Lock()
	e.vals = v
	e.mu.Unlock()
}

func sigOf(r store.AlertRule) string {
	return fmt.Sprintf("%s|%v|%d|%v|%d", r.Metric, r.RaiseAbove, r.RaiseRounds, r.ClearBelow, r.ClearRounds)
}

// Reload reads rules, targets and checks again. Counting continues for rules whose limits did not change;
// alarms whose rule was turned off or removed, or whose endpoint is gone, end with a note in the history.
func (e *Engine) Reload(ctx context.Context) error {
	// One reload at a time: the one that started later reads the newer data and has to be applied last.
	e.reloadMu.Lock()
	defer e.reloadMu.Unlock()
	rules, err := e.st.ListAlertRules(ctx)
	if err != nil {
		return err
	}
	targets, err := e.st.ListTargets(ctx)
	if err != nil {
		return err
	}
	checks, err := e.st.ListChecks(ctx)
	if err != nil {
		return err
	}
	states, err := e.st.ListAlertStates(ctx)
	if err != nil {
		return err
	}

	byID := make(map[int64]store.Target, len(targets))
	for _, t := range targets {
		byID[t.ID] = t
	}
	checkByID := make(map[int64]store.Check, len(checks))
	for _, c := range checks {
		checkByID[c.ID] = c
	}
	paths, err := e.st.ListPaths(ctx)
	if err != nil {
		return err
	}
	groups, err := e.st.ListPathGroups(ctx)
	if err != nil {
		return err
	}
	pathName := make(map[int64]string, len(paths))
	for _, p := range paths {
		pathName[p.ID] = p.Name
	}
	pathOf := func(id int64) string { return TargetPath(byID, id) }
	within := func(id, ancestor int64) bool { // the target is the ancestor or lies below it
		for id != 0 {
			if id == ancestor {
				return true
			}
			t, ok := byID[id]
			if !ok {
				return false
			}
			id = t.ParentID
		}
		return false
	}
	ruleByID := make(map[int64]store.AlertRule, len(rules))
	for _, r := range rules {
		ruleByID[r.ID] = r
	}

	effective := store.EffectiveSelections(checks, targets)
	e.mu.Lock()
	byChk := map[int64][]*ruleRef{}
	next := map[pairKey]*pair{}
	for _, row := range checks {
		t, ok := byID[row.TargetID]
		if !ok || t.Kind != store.KindHost || !row.Enabled {
			continue
		}
		// A path row is watched like its check: same kind, same label, and the name of its path at the end.
		c, pathID := row, store.ServerPathID
		if row.ParentID != 0 {
			parent, known := checkByID[row.ParentID]
			if !known || !parent.Enabled {
				continue
			}
			c, pathID = parent, row.PathID
		} else if !store.ServerSelected(effective[row.ID], groups) {
			continue // the check measures over other paths only; their rows carry the alarms
		}
		name := pathOf(c.TargetID)
		if c.Kind != "icmp" { // a ping keeps the plain path of its host, every other kind adds its label
			name += " / " + config.CheckLabel(c.Kind, c.Settings, t.Address)
		}
		via, group, count := "", int64(0), len(store.SelectedPaths(effective[c.ID], groups))
		if count > 1 {
			via, group = pathName[pathID], c.ID
			name += " via " + via
		}
		for _, r := range rules {
			if !r.Enabled || (r.TargetID != 0 && !within(c.TargetID, r.TargetID)) || (r.CheckKind != "" && r.CheckKind != c.Kind) {
				continue
			}
			ref := &ruleRef{rule: r, sig: sigOf(r)}
			byChk[row.ID] = append(byChk[row.ID], ref)
			k := pairKey{r.ID, row.ID}
			p := e.pairs[k]
			if p == nil {
				p = &pair{}
			}
			if p.sig != ref.sig {
				p.over, p.under = 0, 0
			}
			p.rule, p.sig, p.target, p.targetID, p.kind = r, ref.sig, name, c.TargetID, c.Kind
			p.pathName, p.pathGroup, p.pathCount = via, group, count
			next[k] = p
		}
	}
	// Alarms that were active before a restart come back with their original start.
	for _, st := range states {
		if p := next[pairKey{st.RuleID, st.CheckID}]; p != nil && !p.active {
			p.active, p.since = true, st.Since
		}
	}
	type ending struct {
		key    pairKey
		rule   string
		target string
		tid    int64
		reason string
	}
	var ended []ending
	reasonFor := func(ruleID, checkID int64) string {
		r, known := ruleByID[ruleID]
		c, hasCheck := checkByID[checkID]
		switch {
		case !known:
			return "the rule was removed"
		case !r.Enabled:
			return "the rule was turned off"
		case hasCheck && c.Enabled && r.CheckKind != "" && r.CheckKind != c.Kind:
			return "the rule no longer applies to this kind of check"
		default:
			return "the endpoint was removed or its check turned off"
		}
	}
	for k, p := range e.pairs { // alarms of this process whose rule or endpoint is gone
		if next[k] == nil && p.active {
			ended = append(ended, ending{k, p.rule.Name, p.target, p.targetID, reasonFor(k.rule, k.check)})
		}
	}
	for _, st := range states { // alarms from before a restart that have no match any more
		if next[pairKey{st.RuleID, st.CheckID}] != nil || e.pairs[pairKey{st.RuleID, st.CheckID}] != nil {
			continue
		}
		name := ruleByID[st.RuleID].Name
		if name == "" {
			name = "(removed rule)"
		}
		ended = append(ended, ending{pairKey{st.RuleID, st.CheckID}, name, "an endpoint that no longer exists", 0, reasonFor(st.RuleID, st.CheckID)})
	}
	e.byChk, e.pairs = byChk, next
	e.mu.Unlock()

	for _, en := range ended {
		ev := store.AlertEvent{At: e.now().UTC(), Kind: store.EventCleared, RuleID: en.key.rule, RuleName: en.rule, TargetID: en.tid, TargetName: en.target,
			Message: fmt.Sprintf("The alarm on %q ended because %s.", en.target, en.reason), CheckID: en.key.check}
		id, err := e.st.ClearAlert(ctx, en.key.rule, en.key.check, ev)
		if err != nil {
			e.log.Error("an alarm could not be ended", "rule", en.key.rule, "check", en.key.check, "problem", err.Error())
			continue
		}
		ev.ID = id
		e.announce(ev)
	}
	return nil
}

// Observe checks one finished round of a check against the rules that apply to it.
func (e *Engine) Observe(r store.Round) {
	e.mu.Lock()
	refs := e.byChk[r.CheckID]
	if len(refs) == 0 || r.Sent <= 0 {
		e.mu.Unlock()
		return
	}
	type change struct {
		p       *pair
		raised  bool
		value   float64
		message string
		since   time.Time
	}
	var changes []change
	for _, ref := range refs {
		p := e.pairs[pairKey{ref.rule.ID, r.CheckID}]
		if p == nil {
			continue
		}
		value, defined := valueOf(p.rule.Metric, r)
		switch {
		case !p.active:
			if !defined || value > p.rule.RaiseAbove {
				p.over++
			} else {
				p.over = 0
			}
			if p.over >= p.rule.RaiseRounds {
				p.active, p.since, p.over, p.under = true, e.now().UTC(), 0, 0
				changes = append(changes, change{p: p, raised: true, value: value, since: p.since, message: raisedMessage(p, value, defined)})
			}
		default:
			if defined && value <= p.rule.ClearBelow {
				p.under++
			} else {
				p.under = 0
			}
			if p.under >= p.rule.ClearRounds {
				p.active, p.over, p.under = false, 0, 0
				changes = append(changes, change{p: p, raised: false, value: value, message: clearedMessage(p, value)})
			}
		}
	}
	// Snapshot what the writes need while the lock is held.
	type write struct {
		change
		rule      store.AlertRule
		target    string
		targetID  int64
		eventTime time.Time
		pathName  string
		pathGroup int64
		pathCount int
	}
	var writes []write
	for _, c := range changes {
		writes = append(writes, write{change: c, rule: c.p.rule, target: c.p.target, targetID: c.p.targetID, eventTime: e.now().UTC(),
			pathName: c.p.pathName, pathGroup: c.p.pathGroup, pathCount: c.p.pathCount})
	}
	e.mu.Unlock()

	ctx := context.Background()
	for _, w := range writes {
		ev := store.AlertEvent{At: w.eventTime, RuleID: w.rule.ID, RuleName: w.rule.Name, TargetID: w.targetID, TargetName: w.target, Value: w.value, Message: w.message,
			CheckID: r.CheckID, PathName: w.pathName, PathGroup: w.pathGroup, PathCount: w.pathCount}
		var err error
		if w.raised {
			ev.Kind = store.EventRaised
			ev.ID, err = e.st.RaiseAlert(ctx, store.AlertState{RuleID: w.rule.ID, CheckID: r.CheckID, Since: w.since, Value: w.value, Message: w.message}, ev)
		} else {
			ev.Kind = store.EventCleared
			ev.ID, err = e.st.ClearAlert(ctx, w.rule.ID, r.CheckID, ev)
		}
		if err != nil {
			e.log.Error("an alarm could not be saved; the next round tries again", "rule", w.rule.ID, "check", r.CheckID, "problem", err.Error())
			e.undo(pairKey{w.rule.ID, r.CheckID}, w.p, w.raised)
			continue
		}
		e.announce(ev)
	}
}

// undo takes back a change of state that could not be saved, so that the next round that confirms it makes it again.
func (e *Engine) undo(k pairKey, p *pair, raised bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.pairs[k] != p {
		return
	}
	p.active = !raised
	if raised {
		p.over = p.rule.RaiseRounds - 1
	} else {
		p.under = p.rule.ClearRounds - 1
	}
}

// valueOf returns the value of the metric for a round. A median needs at least one answer; without one it is undefined.
func valueOf(metric string, r store.Round) (float64, bool) {
	if metric == store.MetricLoss {
		return r.Loss() * 100, true
	}
	if len(r.RTTs) == 0 {
		return 0, false
	}
	s := append([]float64(nil), r.RTTs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2], true
	}
	return (s[n/2-1] + s[n/2]) / 2, true
}

func raisedMessage(p *pair, value float64, defined bool) string {
	switch {
	case !defined:
		return fmt.Sprintf("%q gave no answer to any %s for %s in a row, so the median is above %s ms.", p.target, sentNoun(p.kind), rounds(p.rule.RaiseRounds), num(p.rule.RaiseAbove))
	case p.rule.Metric == store.MetricLoss:
		return fmt.Sprintf("Loss on %q is %s %% and stayed above %s %% for %s in a row.", p.target, num(round1(value)), num(p.rule.RaiseAbove), rounds(p.rule.RaiseRounds))
	default:
		return fmt.Sprintf("The median on %q is %s ms and stayed above %s ms for %s in a row.", p.target, num(round1(value)), num(p.rule.RaiseAbove), rounds(p.rule.RaiseRounds))
	}
}

// sentNoun names what a check of this kind sends, for the messages.
func sentNoun(kind string) string {
	switch kind {
	case "tcp":
		return "connection"
	case "http":
		return "request"
	case "dns":
		return "query"
	case "imap", "jmap", "pop3", "smtp", "ftp", "ssh", "sftp", "redis", "postgres", "mysql", "ldap":
		return "sign-in"
	case "ntp":
		return "request"
	case "tls":
		return "handshake"
	case "socket":
		return "exchange"
	}
	return "ping"
}

func clearedMessage(p *pair, value float64) string {
	if p.rule.Metric == store.MetricLoss {
		return fmt.Sprintf("Loss on %q is back to %s %% and stayed at or below %s %% for %s in a row.", p.target, num(round1(value)), num(p.rule.ClearBelow), rounds(p.rule.ClearRounds))
	}
	return fmt.Sprintf("The median on %q is back to %s ms and stayed at or below %s ms for %s in a row.", p.target, num(round1(value)), num(p.rule.ClearBelow), rounds(p.rule.ClearRounds))
}

func round1(v float64) float64 { return float64(int64(v*10+0.5)) / 10 }

// Maintain deletes history entries older than alerts.history_days.
func (e *Engine) Maintain(ctx context.Context, now time.Time) {
	e.mu.Lock()
	days := e.vals.Int("alerts.history_days")
	e.mu.Unlock()
	if n, err := e.st.PruneAlertEvents(ctx, now.Add(-time.Duration(days)*24*time.Hour)); err != nil {
		e.log.Error("old alarms could not be deleted from the history", "problem", err.Error())
	} else if n > 0 {
		e.log.Info("old alarms deleted from the history", "entries", n)
	}
	for _, f := range e.maintainers {
		f(ctx, now)
	}
}

// TargetPath is the readable path of a target, for example "Berlin / Core / router1".
func TargetPath(byID map[int64]store.Target, id int64) string {
	var parts []string
	for id != 0 {
		t, ok := byID[id]
		if !ok {
			break
		}
		parts = append([]string{t.Name}, parts...)
		id = t.ParentID
	}
	return strings.Join(parts, " / ")
}
