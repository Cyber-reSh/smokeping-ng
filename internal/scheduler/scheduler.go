// Package scheduler runs the checks on their steps, stores the rounds and keeps the database tidy.
package scheduler

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/contain"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/store"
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
	reloadMu sync.Mutex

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
	hints   map[int64]Hints
	stats   map[int64]*checkStat
	others  []func() []string // problems of other parts of the server, see AddProblems
	secrets SecretOpener
	version string
	limit   *probe.Limiter // the budget of every address, shared by all checks and test rounds
	wg      sync.WaitGroup

	// Finished rounds wait in writeQueue for the writer, which saves many of them per transaction.
	writeQueue chan store.Round
	writerStop chan struct{}
	writerWG   sync.WaitGroup
	// writeProblem is why finished rounds cannot be saved at the moment; empty when all is well. mu guards it.
	writeProblem string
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
	// settings is the canonical JSON of the own settings of the check (keys sorted), so that a spec stays
	// comparable and any change of the settings restarts the loop. Empty when the check has none.
	settings string
	// source is the source address of the path of a path row; empty for a check itself.
	source string
}

// SecretOpener opens a value that the server sealed before saving it, for example the headers of an HTTP check.
type SecretOpener interface {
	Open(sealed string) (string, error)
}

// Hints are facts a probe noticed on the side of a round, kept per check for the host view.
type Hints struct {
	// CertExpires is when the certificate of an HTTPS check ends; zero when the check has none.
	CertExpires time.Time
	// Notice says what is wrong around the latest round although it ran, for example that the name server gives no
	// answer and the pings went to the last known address; empty when all is well.
	Notice string
}

// New creates a scheduler. probes maps a check kind such as "icmp" to its probe.
func New(st *store.Store, probes map[string]probe.Probe, vals config.Values, clock Clock) *Scheduler {
	s := &Scheduler{
		st: st, probes: probes, vals: vals, clock: clock, log: slog.Default(),
		running: map[int64]*runner{}, lastErr: map[int64]string{}, hints: map[int64]Hints{}, stats: map[int64]*checkStat{},
		version: "dev", limit: probe.NewLimiter(clock.Now),
	}
	SetLimits(s.limit, vals)
	return s
}

// SetLimits gives a limiter the settings target.max_packets_per_second, target.max_connections_per_second,
// target.rate_window_seconds and target.dns_cache_seconds.
func SetLimits(l *probe.Limiter, v config.Values) {
	l.Set(v.Int("target.max_packets_per_second"), v.Int("target.max_connections_per_second"), v.Duration("target.rate_window_seconds"))
	l.RememberNames(v.Duration("target.dns_cache_seconds"))
}

// charge takes a round from the budget of the address it goes to.
func (s *Scheduler) charge(ctx context.Context, kind, address string, opts probe.Options) error {
	return s.limit.Charge(ctx, kind, address, opts)
}

// SetSecrets sets who opens the sealed header values of HTTP checks. Call it before Run.
func (s *Scheduler) SetSecrets(o SecretOpener) {
	s.mu.Lock()
	s.secrets = o
	s.mu.Unlock()
}

// SetVersion sets the version that replaces {version} in the User-Agent of HTTP checks.
func (s *Scheduler) SetVersion(v string) {
	s.mu.Lock()
	s.version = v
	s.mu.Unlock()
}

// Hints returns what the latest rounds of a check noticed on the side; the zero value when nothing is known.
func (s *Scheduler) Hints(checkID int64) Hints {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hints[checkID]
}

// SetObserver sets who is told about finished rounds. Call it before Run.
func (s *Scheduler) SetObserver(o Observer) { s.obs = o }

// SetValues replaces the settings. Steps, packet counts and retention take effect at the next round or run;
// check.max_parallel is read when Run starts.
func (s *Scheduler) SetValues(v config.Values) {
	s.mu.Lock()
	s.vals = v
	s.mu.Unlock()
	SetLimits(s.limit, v)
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

// clearNotice forgets the notice of a check whose latest round says more than the notice does.
func (s *Scheduler) clearNotice(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.hints[id]
	if !ok {
		return
	}
	if h.Notice = ""; h == (Hints{}) {
		delete(s.hints, id)
	} else {
		s.hints[id] = h
	}
}

// reportProblem remembers why a check could not run and writes it to the log when it is new. A check that stays
// broken would otherwise write the same line every round.
func (s *Scheduler) reportProblem(id int64, address, problem string) {
	s.mu.Lock()
	known := s.lastErr[id] == problem
	s.lastErr[id] = problem
	s.mu.Unlock()
	if !known {
		s.log.Warn("check could not run", "check", id, "address", address, "problem", problem)
	}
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
	retries, wait := s.vals.Int("store.write_retries"), s.vals.Duration("store.write_retry_wait_ms")
	s.mu.Unlock()
	s.writerWG.Add(1)
	go s.writer(s.writeQueue, s.writerStop, batch, retries, wait)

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
// by themselves when many checks finish together. While the database refuses them the rounds wait: the writer tries
// again every wait, and after retries tries the health report names the problem. After stop it saves what is left,
// with at most retries tries, and ends.
func (s *Scheduler) writer(queue <-chan store.Round, stop <-chan struct{}, batch, retries int, wait time.Duration) {
	defer s.writerWG.Done()
	rounds := make([]store.Round, 0, batch)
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
			if !s.save(rounds, stop, retries, wait) {
				s.giveUp(len(rounds) + len(queue))
				return
			}
		case <-stop:
			for rounds = rounds[:0]; ; rounds = rounds[:0] {
				fill()
				if len(rounds) == 0 {
					return
				}
				if !s.save(rounds, stop, retries, wait) {
					s.giveUp(len(rounds) + len(queue))
					return
				}
			}
		}
	}
}

func (s *Scheduler) giveUp(rounds int) {
	s.log.Error("Smokeping-ng stops while the database refuses the latest rounds, so they are lost. Check the disk space and whether another program holds the database.",
		"rounds", rounds)
}

// save writes the rounds and tries again until the database takes them. It returns false when the scheduler stops and
// the database still refused them after retries more tries.
func (s *Scheduler) save(rounds []store.Round, stop <-chan struct{}, retries int, wait time.Duration) bool {
	stopping := false
	for try, last := 0, 0; ; try++ {
		var err error
		if crash := contain.Do("the saving of rounds", func() { err = s.st.AppendRounds(context.Background(), rounds) }); crash != nil {
			err = crash
		}
		var invalid *apperr.Error
		if errors.As(err, &invalid) && invalid.Code == "invalid_round" {
			s.log.Error("A round was left out; the others are saved.", "problem", err.Error()) // no further try can change it
			err = nil
		}
		if err == nil {
			s.setWriteProblem("")
			return true
		}
		if try == retries {
			s.setWriteProblem(err.Error())
		}
		if stopping {
			if last++; last > retries {
				return false
			}
			time.Sleep(wait)
			continue
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-stop:
			t.Stop()
			stopping = true
		}
	}
}

// setWriteProblem remembers why rounds cannot be saved, for the health report, and logs when that starts and ends.
func (s *Scheduler) setWriteProblem(problem string) {
	s.mu.Lock()
	before := s.writeProblem
	s.writeProblem = problem
	s.mu.Unlock()
	switch {
	case before == "" && problem != "":
		s.log.Error("Finished rounds cannot be saved. They wait in memory and are saved as soon as the database takes them. Check the disk space and whether another program holds the database.",
			"problem", problem)
	case before != "" && problem == "":
		s.log.Info("The database takes the finished rounds again.")
	}
}

// Reload reads the checks again: new ones start, removed or disabled ones stop and changed ones restart.
func (s *Scheduler) Reload(ctx context.Context) error {
	// One reload at a time: the one that started later reads the newer data and has to be applied last.
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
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

	paths, err := s.st.ListPaths(ctx)
	if err != nil {
		return err
	}
	groups, err := s.st.ListPathGroups(ctx)
	if err != nil {
		return err
	}
	pathByID := make(map[int64]store.Path, len(paths))
	for _, p := range paths {
		pathByID[p.ID] = p
	}
	byID := make(map[int64]store.Check, len(checks))
	for _, c := range checks {
		byID[c.ID] = c
	}

	vals := s.values()
	effective := store.EffectiveSelections(checks, targets)
	desired := map[int64]spec{}
	for _, c := range checks {
		a, isHost := addr[c.TargetID]
		if !c.Enabled || !isHost {
			continue
		}
		// A check measures from the server when its selection holds the path Server; a path row measures with
		// the kind, settings and step of its check and the source address of its path. Agents measure their own.
		own, source := c, pathByID[store.ServerPathID].SourceAddress
		if c.ParentID != 0 {
			parent, ok := byID[c.ParentID]
			path, known := pathByID[c.PathID]
			if !ok || !parent.Enabled || !known || path.Kind != store.PathServer {
				continue
			}
			own, source = parent, path.SourceAddress
		} else if !store.ServerSelected(effective[c.ID], groups) {
			continue
		}
		if s.probes[own.Kind] == nil {
			s.setErr(c.ID, fmt.Sprintf("No probe is available for the check kind %q. Update Smokeping-ng or change the check.", own.Kind))
			continue
		}
		desired[c.ID] = spec{kind: own.Kind, address: a, step: stepFor(own, vals), settings: canonicalSettings(own.Settings), source: source}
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
			delete(s.hints, id)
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

// canonicalSettings writes the own settings of a check as JSON with sorted keys; empty when there are none.
func canonicalSettings(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m) // encoding/json sorts the keys of a map
	if err != nil {
		return ""
	}
	return string(b)
}

// parseSettings reads the canonical JSON back; numbers come out as float64, which the Resolve functions accept.
func parseSettings(text string) map[string]any {
	if text == "" {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		return nil
	}
	return m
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
		if err := contain.Do(fmt.Sprintf("the check %d (%s)", id, sp.kind), func() { s.measure(ctx, id, sp, slot) }); err != nil {
			s.setErr(id, err.Error()) // a bug in the check says nothing about the target: leave a gap and say why
		}
	}
}

// JobOptions builds the options of a round that an agent measures: kind, address and settings come from the check.
// The source address and the guard stay empty: the agent leaves from its own address and builds the guard itself
// from target.allowed_networks, target.denied_networks and its own list of allowed networks.
func (s *Scheduler) JobOptions(kind, address string, settings map[string]any) (probe.Options, error) {
	o, err := s.kindOptions(kind, address, settings)
	o.SourceAddress, o.Guard = "", nil
	return o, err
}

// StepOf returns the step of a check: its own, else the setting check.step_seconds.
func StepOf(c store.Check, vals config.Values) time.Duration { return stepFor(c, vals) }

// OffsetFor and the two functions below, LatestSlot and NextSlot, place the rounds of a check on the timeline, for the server and the agents alike.
func OffsetFor(id int64, step time.Duration) time.Duration { return offsetFor(id, step) }

// LatestSlot returns the newest slot of a check at or before now.
func LatestSlot(now time.Time, step, offset time.Duration) time.Time {
	return latestSlot(now, step, offset)
}

// NextSlot returns the first slot of a check strictly after now.
func NextSlot(now time.Time, step, offset time.Duration) time.Time {
	return nextSlot(now, step, offset)
}

// options builds the options of one round. A non-empty source replaces the source address of every kind: it is the
// source address of the path the round measures over.
func (s *Scheduler) options(kind, address string, settings map[string]any, source string) (probe.Options, error) {
	o, err := s.kindOptions(kind, address, settings)
	if err == nil && source != "" {
		o.SourceAddress = source
	}
	return o, err
}

// kindOptions returns the settings of one round: the own settings of the check where it has them, the global
// settings of its kind otherwise. A change of a global setting applies from the next round on. The error is a local
// problem (for example headers that cannot be opened), not a verdict about the target.
func (s *Scheduler) kindOptions(kind, address string, settings map[string]any) (probe.Options, error) {
	v := s.values()
	var o probe.Options
	switch kind {
	case "tcp":
		c := config.ResolveTCP(settings, v)
		o = probe.Options{
			Count: c.Count, Port: c.Port, IPVersion: c.IPVersion, SourceAddress: c.SourceAddress,
			PacketInterval: v.Duration("probe.tcp.interval_ms"), Timeout: v.Duration("probe.tcp.timeout_ms"),
		}
	case "http":
		c := config.ResolveHTTP(settings, v)
		ok, err := probe.ParseStatusList(c.OKStatus)
		if err != nil {
			return probe.Options{}, err
		}
		headers, err := s.openHeaders(c)
		if err != nil {
			return probe.Options{}, err
		}
		s.mu.Lock()
		version := s.version
		s.mu.Unlock()
		o = probe.Options{
			Count: c.Count, IPVersion: c.IPVersion, SourceAddress: c.SourceAddress,
			PacketInterval: v.Duration("probe.http.interval_ms"), Timeout: v.Duration("probe.http.timeout_ms"),
			HTTP: &probe.HTTPRequest{
				Scheme: c.Scheme, Port: c.Port, Path: c.Path, Method: c.Method, Body: c.Body, Headers: headers,
				ServerName: c.ServerName, OKStatus: ok, ExpectText: c.ExpectText, FollowRedirects: c.FollowRedirects,
				ExpectRegex: c.ExpectRegex, ExpectJSON: c.ExpectJSON, ExpectHeader: c.ExpectHeader, BodyType: c.BodyType, Version: c.Version,
				VerifyCertificate: c.VerifyCertificate, MaxBodyBytes: v.Int("probe.http.max_body_kb") * 1024,
				UserAgent: strings.ReplaceAll(v.String("probe.http.user_agent"), "{version}", version),
			},
		}
	case "tls":
		c := config.ResolveTLS(settings, v)
		o = probe.Options{
			Count: c.Count, IPVersion: c.IPVersion, SourceAddress: c.SourceAddress,
			PacketInterval: v.Duration("probe.tls.interval_ms"), Timeout: v.Duration("probe.tls.timeout_ms"),
			TLS: &probe.TLSHandshake{
				Port: c.Port, ServerName: c.ServerName, StartTLS: c.StartTLS, MinVersion: c.MinVersion, ALPN: c.ALPN,
				VerifyCertificate: c.VerifyCertificate, HelloName: c.HelloName,
			},
		}
	case "socket":
		c := config.ResolveSocket(settings, v)
		o = probe.Options{
			Count: c.Count, IPVersion: c.IPVersion, SourceAddress: c.SourceAddress,
			PacketInterval: v.Duration("probe.socket.interval_ms"), Timeout: v.Duration("probe.socket.timeout_ms"),
			Socket: &probe.SocketExchange{Protocol: c.Protocol, Port: c.Port, Send: c.Send, Expect: c.Expect, MaxReadBytes: c.MaxReadBytes},
		}
	case "ntp":
		c := config.ResolveNTP(settings, v)
		o = probe.Options{
			Count: c.Count, IPVersion: c.IPVersion, SourceAddress: c.SourceAddress,
			PacketInterval: v.Duration("probe.ntp.interval_ms"), Timeout: v.Duration("probe.ntp.timeout_ms"),
			NTP: &probe.NTPQuery{Port: c.Port, MaxStratum: c.MaxStratum},
		}
	case "imap", "jmap", "pop3", "smtp", "ftp", "ssh", "sftp", "redis", "postgres", "mysql", "ldap":
		c := config.ResolveMail(kind, settings, v)
		password := ""
		if c.SendsPassword() { // a check that sends none must not fail on a password it cannot open
			var err error
			if password, err = s.openPassword(c); err != nil {
				return probe.Options{}, err
			}
		}
		if !c.SendsUsername() {
			c.Username = ""
		}
		s.mu.Lock()
		version := s.version
		s.mu.Unlock()
		o = probe.Options{
			Count: c.Count, IPVersion: c.IPVersion, SourceAddress: c.SourceAddress,
			PacketInterval: v.Duration("probe." + kind + ".interval_ms"), Timeout: v.Duration("probe." + kind + ".timeout_ms"),
			Mail: &probe.MailLogin{
				Port: c.Port, TLS: c.TLS, Path: c.Path, Auth: c.Auth, Username: c.Username, Password: password,
				ServerName: c.ServerName, OpenMailbox: c.OpenMailbox, VerifyCertificate: c.VerifyCertificate,
				FollowRedirects: c.FollowRedirects, MaxBodyBytes: v.Int("probe.http.max_body_kb") * 1024,
				UserAgent:         strings.ReplaceAll(v.String("probe.http.user_agent"), "{version}", version),
				PauseAfterRefusal: v.Duration("probe.mail.pause_after_refusal_minutes"),
				Depth:             c.Depth, RejectWith: c.RejectWith, InvalidUsername: c.InvalidUsername, HelloName: c.HelloName,
				SSHAuth: c.SSHAuth, HostKey: c.HostKey, Database: c.Database, LegacyLogin: c.LegacyLogin,
				RejectMinInterval: time.Duration(v.Int("probe.login.reject_min_interval_seconds")) * time.Second,
			},
		}
	case "dns":
		c := config.ResolveDNS(settings, v)
		o = probe.Options{
			Count: c.Count, IPVersion: c.IPVersion, SourceAddress: c.SourceAddress,
			PacketInterval: v.Duration("probe.dns.interval_ms"), Timeout: v.Duration("probe.dns.timeout_ms"),
			DNS: &probe.DNSQuery{Name: c.Name, Type: c.Type, Server: c.Server, Expect: c.Expect, Resolver: v.String("probe.dns.resolver")},
		}
	default: // "icmp"
		eff := config.ParseCheckSettings(settings).Resolve(v)
		o = probe.Options{
			Count:          eff.Count,
			PacketSize:     eff.PacketSize,
			IPVersion:      eff.IPVersion,
			SourceAddress:  eff.SourceAddress,
			PacketInterval: v.Duration("probe.icmp.packet_interval_ms"),
			Timeout:        v.Duration("probe.icmp.timeout_ms"),

			ResolveCacheTTL:    v.Duration("probe.icmp.dns_cache_seconds"),
			ResolveTimeout:     v.Duration("probe.icmp.dns_timeout_ms"),
			LastKnownFor:       v.Duration("probe.icmp.dns_outage_hours"),
			ReceiveBufferBytes: v.Int("probe.icmp.receive_buffer_kb") * 1024,
		}
	}
	guard, err := probe.TargetGuard(v.List("target.allowed_networks"), v.List("target.denied_networks"))
	if err != nil {
		return probe.Options{}, err
	}
	o.Guard = guard
	o.ExcludeLookup = config.ExcludesLookup(kind, settings, v)
	return o, nil
}

// openPassword returns the password of a mail sign-in in plain form: as typed (a test run) or opened from the sealed
// form (a saved check).
func (s *Scheduler) openPassword(c config.MailCheck) (string, error) {
	if c.PasswordSealed == "" {
		return c.Password, nil
	}
	s.mu.Lock()
	opener := s.secrets
	s.mu.Unlock()
	unreadable := apperr.New("password_unreadable", "The saved password of this check cannot be read with the current key file.",
		"Restore the key file the password was saved with, or enter the password of the check again.")
	if opener == nil {
		return "", unreadable
	}
	plain, err := opener.Open(c.PasswordSealed)
	if err != nil {
		return "", unreadable
	}
	return plain, nil
}

// openHeaders returns the headers of an HTTP check as plain "Name: value" lines: the plain ones (a test run) and the
// ones opened from the sealed form (a saved check).
func (s *Scheduler) openHeaders(c config.HTTPCheck) ([]string, error) {
	headers := append([]string(nil), c.Headers...)
	if c.HeadersSealed == "" {
		return headers, nil
	}
	s.mu.Lock()
	opener := s.secrets
	s.mu.Unlock()
	unreadable := apperr.New("headers_unreadable", "The saved headers of this check cannot be read with the current key file.",
		"Restore the key file the headers were saved with, or enter the headers of the check again.")
	if opener == nil {
		return nil, unreadable
	}
	plain, err := opener.Open(c.HeadersSealed)
	if err != nil {
		return nil, unreadable
	}
	var opened []string
	if err := json.Unmarshal([]byte(plain), &opened); err != nil {
		return nil, unreadable
	}
	return append(headers, opened...), nil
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

	opts, err := s.options(sp.kind, sp.address, parseSettings(sp.settings), sp.source)
	if err != nil {
		// A check that cannot be set up says nothing about the target: leave a gap and say why.
		s.reportProblem(id, sp.address, err.Error())
		return
	}
	if err := s.charge(ctx, sp.kind, sp.address, opts); err != nil {
		// Too many rounds to one address: leave a gap and say why; the next round tries again.
		s.setErr(id, err.Error())
		return
	}
	started := s.clock.Now()
	res, err := s.probes[sp.kind].Run(ctx, sp.address, opts)
	if ctx.Err() != nil {
		return
	}
	s.noteRound(id, sp.step, started.Sub(slot), s.clock.Now().Sub(started))
	switch {
	case err == nil:
		if len(res.RTTs) == 0 && res.Note != "" {
			s.setErr(id, res.Note) // every packet was lost: the probe knows why
		} else {
			s.setErr(id, "")
		}
		s.mu.Lock()
		h := s.hints[id]
		if !res.CertExpires.IsZero() {
			h.CertExpires = res.CertExpires
		}
		h.Notice = res.Notice
		if h == (Hints{}) {
			delete(s.hints, id)
		} else {
			s.hints[id] = h
		}
		s.mu.Unlock()
	case errors.Is(err, probe.ErrHostUnresolvable):
		// A name that does not resolve is an unreachable target: store a fully lost round and keep the reason.
		s.setErr(id, err.Error())
		s.clearNotice(id)
		res = probe.Result{Sent: opts.Count}
	default:
		// A local problem (for example a forbidden socket) says nothing about the target: leave a gap.
		s.clearNotice(id)
		s.reportProblem(id, sp.address, err.Error())
		return
	}

	rtts := make([]float64, len(res.RTTs))
	for i, d := range res.RTTs {
		rtts[i] = float64(d) / float64(time.Millisecond)
	}
	round := store.Round{CheckID: id, At: slot, Sent: res.Sent, RTTs: rtts, Stages: probe.StagesMillis(res.Stages)}
	if s.obs != nil {
		// The round is saved also when the alarms crash; contain logs the reason.
		_ = contain.Do("the alarm rules", func() { s.obs.Observe(round) })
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
		_ = contain.Do("the tidying of the database", func() { s.tidy(ctx) })
		if s.obs != nil {
			_ = contain.Do("the maintenance of the alarms", func() { s.obs.Maintain(ctx, s.clock.Now()) })
		}
	}
}

// tidy condenses old rounds and deletes expired data.
func (s *Scheduler) tidy(ctx context.Context) {
	v := s.values()
	levels, err := store.ParseLevels(v.List("retention.rollups"))
	if err != nil {
		s.log.Error("condensing skipped", "problem", err.Error())
		return
	}
	if err := s.st.Consolidate(ctx, s.clock.Now(), levels, v.Int("retention.raw_days"), v.Duration("retention.late_rounds_minutes")); err != nil && ctx.Err() == nil {
		s.log.Error("condensing failed", "problem", err.Error())
	}
	if days := v.Int("trash.keep_days"); days > 0 {
		if n, err := s.st.PurgeTrash(ctx, s.clock.Now().AddDate(0, 0, -days)); err != nil && ctx.Err() == nil {
			s.log.Error("emptying the trash failed", "problem", err.Error())
		} else if n > 0 {
			s.log.Info("deleted old items in the trash for good", "items", n, "keep_days", days)
		}
	}
	if n, err := s.st.PurgeStages(ctx, s.clock.Now().AddDate(0, 0, -v.Int("retention.stage_days"))); err != nil && ctx.Err() == nil {
		s.log.Error("deleting old breakdowns failed", "problem", err.Error())
	} else if n > 0 {
		s.log.Debug("deleted old breakdowns of the time", "rounds", n)
	}
}
