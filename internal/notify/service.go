// Package notify carries alarms to people: channels hold an address of a messaging or mail service, and every
// alarm that starts or ends goes to each enabled channel.
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/contain"
	"github.com/brightcolor/spng/internal/secret"
	"github.com/brightcolor/spng/internal/store"
)

// PathSource tells what is known about the path to the host of an alarm. The trace service implements it.
// Summary waits up to wait for a trace that is still running and returns the empty text when there is none.
type PathSource interface {
	Summary(ctx context.Context, eventID int64, wait time.Duration) string
}

// Service manages the channels and delivers alarms to them.
type Service struct {
	st     *store.Store
	sender Sender
	cipher *secret.Cipher
	log    *slog.Logger
	now    func() time.Time
	after  func(time.Duration) <-chan time.Time // the waits of a collection; tests replace it

	mu    sync.Mutex
	vals  config.Values
	paths PathSource
	queue chan store.AlertEvent

	// lanes holds one queue per channel while Run runs, so a slow channel delays only its own messages.
	// Only the goroutine of Run touches it.
	lanes   map[int64]chan func()
	workers sync.WaitGroup
}

// New creates the service. The queue size comes from the setting notify.queue_size and is read once.
func New(st *store.Store, sender Sender, c *secret.Cipher, vals config.Values, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{st: st, sender: sender, cipher: c, vals: vals, now: now, after: time.After, log: slog.Default(),
		queue: make(chan store.AlertEvent, vals.Int("notify.queue_size"))}
}

// SetValues replaces the settings.
func (s *Service) SetValues(v config.Values) {
	s.mu.Lock()
	s.vals = v
	s.mu.Unlock()
}

// SetPaths sets the source of the path text that a message about a started alarm carries. Without one the
// messages stay as they are.
func (s *Service) SetPaths(p PathSource) {
	s.mu.Lock()
	s.paths = p
	s.mu.Unlock()
}

func (s *Service) values() config.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vals
}

// Event hands over an alarm that started or ended. It never blocks the measuring: when the queue is full the
// message is dropped and the log says so.
func (s *Service) Event(ev store.AlertEvent) {
	select {
	case s.queue <- ev:
	default:
		s.log.Warn("A notification was dropped because too many are waiting. Raise the setting notify.queue_size or check why the channels are slow.",
			"alarm", ev.Message)
	}
}

// Run delivers queued alarms until ctx ends. Alarms that arrive within notify.group_window_seconds of the
// first one are collected and announced together. When ctx ends, what is waiting is still sent for up to
// notify.shutdown_wait_seconds.
func (s *Service) Run(ctx context.Context) {
	send, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	wait := s.values().Duration("notify.shutdown_wait_seconds")
	stopLimit := context.AfterFunc(ctx, func() { time.AfterFunc(wait, cancel) })
	defer stopLimit()

	s.lanes = map[int64]chan func(){}
	var last []store.AlertEvent
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case ev := <-s.queue:
			batch := s.collect(ctx, ev)
			if ctx.Err() != nil {
				last = batch // the collection was cut short by the stop
				continue
			}
			_ = contain.Do("the delivery of notifications", func() { s.deliverBatch(send, batch) })
		}
	}
	for len(s.queue) > 0 {
		last = append(last, <-s.queue)
	}
	if len(last) > 0 {
		_ = contain.Do("the delivery of notifications", func() { s.deliverBatch(send, last) })
	}
	for _, lane := range s.lanes {
		close(lane)
	}
	s.workers.Wait()
	s.lanes = nil
}

// lane returns the queue of a channel and starts its worker on first use.
func (s *Service) lane(id int64) chan func() {
	if q, ok := s.lanes[id]; ok {
		return q
	}
	q := make(chan func(), s.values().Int("notify.queue_size"))
	s.lanes[id] = q
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		for job := range q {
			_ = contain.Do("the delivery of a notification", job)
		}
	}()
	return q
}

// collect gathers the alarms that follow first within the grouping window. An alarm of a check that measures
// several paths also waits alerts.place_settle_seconds for the alarms of the other paths, counted from the first
// such alarm. With both at 0 it returns first alone.
func (s *Service) collect(ctx context.Context, first store.AlertEvent) []store.AlertEvent {
	batch := []store.AlertEvent{first}
	vals := s.values()
	var windowC, settleC <-chan time.Time
	if window := vals.Duration("notify.group_window_seconds"); window > 0 {
		windowC = s.after(window)
	}
	settle, settled := vals.Duration("alerts.place_settle_seconds"), false
	waitForPaths := func(ev store.AlertEvent) {
		if ev.PathGroup != 0 && settle > 0 && settleC == nil && !settled {
			settleC = s.after(settle)
		}
	}
	waitForPaths(first)
	for windowC != nil || settleC != nil {
		select {
		case ev := <-s.queue:
			batch = append(batch, ev)
			waitForPaths(ev)
		case <-windowC:
			windowC = nil
		case <-settleC:
			settleC, settled = nil, true
		case <-ctx.Done():
			return batch
		}
	}
	return batch
}

// joinPaths turns the alarms of one check on several paths into one alarm per kind and rule. Its message says on
// which paths it happened and lists the single messages below; it keeps the number of the first, for its trace.
func joinPaths(batch []store.AlertEvent) []store.AlertEvent {
	type key struct {
		kind        string
		rule, group int64
	}
	index := map[key]int{}
	members := map[int][]store.AlertEvent{}
	var out []store.AlertEvent
	for _, ev := range batch {
		if ev.PathGroup == 0 {
			out = append(out, ev)
			continue
		}
		k := key{ev.Kind, ev.RuleID, ev.PathGroup}
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			out = append(out, ev)
		}
		members[i] = append(members[i], ev)
	}
	for i, evs := range members {
		out[i] = joinedEvent(evs)
	}
	return out
}

func joinedEvent(evs []store.AlertEvent) store.AlertEvent {
	first := evs[0]
	seen := map[string]bool{}
	var names, lines []string
	for _, ev := range evs {
		if !seen[ev.PathName] {
			seen[ev.PathName] = true
			names = append(names, ev.PathName)
		}
		lines = append(lines, ev.Message)
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	var head string
	switch {
	case len(names) >= first.PathCount:
		head = "On every place."
	case len(names) == 1:
		head = "Only on place " + names[0] + "."
	default:
		head = "Only on places " + strings.Join(names, ", ") + "."
	}
	joined := first
	joined.TargetName = strings.TrimSuffix(first.TargetName, " via "+first.PathName)
	joined.Message = head + "\n" + strings.Join(lines, "\n")
	joined.PathName, joined.PathGroup = "", 0
	return joined
}

// deliverBatch announces a collection: up to notify.group_threshold alarms of one kind one by one, more as one
// summary message per kind.
func (s *Service) deliverBatch(ctx context.Context, batch []store.AlertEvent) {
	batch = joinPaths(batch)
	var raised, cleared []store.AlertEvent
	for _, ev := range batch {
		if ev.Kind == store.EventRaised {
			raised = append(raised, ev)
		} else {
			cleared = append(cleared, ev)
		}
	}
	limit := s.values().Int("notify.group_threshold")
	for _, group := range [][]store.AlertEvent{raised, cleared} {
		switch {
		case len(group) == 0:
		case len(group) <= limit:
			// The traces of the alarms run side by side, so the whole group waits for them once.
			deadline := s.now().Add(s.values().Duration("trace.notification_wait_seconds"))
			for _, ev := range group {
				s.deliverWithin(ctx, ev, max(0, deadline.Sub(s.now())))
			}
		default:
			s.deliverSummary(ctx, group)
		}
	}
}

// SummaryTitle is the title of the message that stands for several alarms of one kind.
func SummaryTitle(kind string, n int) string {
	if kind == store.EventRaised {
		return fmt.Sprintf("%d alarms started", n)
	}
	return fmt.Sprintf("%d alarms ended", n)
}

// SummaryBody lists the first max hosts of a group of alarms and counts the rest.
func SummaryBody(group []store.AlertEvent, max int) string {
	var b strings.Builder
	verb := "started"
	if group[0].Kind != store.EventRaised {
		verb = "ended"
	}
	first, last := group[0].At, group[0].At
	for _, ev := range group {
		if ev.At.Before(first) {
			first = ev.At
		}
		if ev.At.After(last) {
			last = ev.At
		}
	}
	fmt.Fprintf(&b, "%d alarms %s at about the same time.\n", len(group), verb)
	for i, ev := range group {
		if i == max {
			fmt.Fprintf(&b, "... and %d more. The alarm history in the web interface lists all of them.\n", len(group)-max)
			break
		}
		fmt.Fprintf(&b, "- %s (%s)\n", ev.TargetName, ev.RuleName)
	}
	fmt.Fprintf(&b, "Time: %s", first.UTC().Format(time.RFC3339))
	if last.Sub(first) >= time.Second {
		fmt.Fprintf(&b, " to %s", last.UTC().Format(time.RFC3339))
	}
	return b.String()
}

// deliverSummary sends one message for a group of alarms of the same kind.
func (s *Service) deliverSummary(ctx context.Context, group []store.AlertEvent) {
	s.fanOut(ctx, group[0].Kind, SummaryTitle(group[0].Kind, len(group)), SummaryBody(group, s.values().Int("notify.group_list_max")))
}

// Title and Body are the text of a message about an alarm.
func Title(ev store.AlertEvent) string {
	if ev.Kind == store.EventRaised {
		return "Alarm started: " + ev.TargetName
	}
	return "Alarm ended: " + ev.TargetName
}

// Body is the text of a message about an alarm; it names the rule and the time, so it stands on its own.
func Body(ev store.AlertEvent) string {
	return fmt.Sprintf("%s\nRule: %s\nTime: %s", ev.Message, ev.RuleName, ev.At.UTC().Format(time.RFC3339))
}

// deliver sends one alarm to every enabled channel, the channels in parallel. A message about a started alarm
// carries the path to the host when the trace of the alarm is ready within trace.notification_wait_seconds.
func (s *Service) deliver(ctx context.Context, ev store.AlertEvent) {
	s.deliverWithin(ctx, ev, s.values().Duration("trace.notification_wait_seconds"))
}

// deliverWithin is deliver with a limit for the time the message may wait for the trace of its alarm.
func (s *Service) deliverWithin(ctx context.Context, ev store.AlertEvent, wait time.Duration) {
	body := Body(ev)
	s.mu.Lock()
	paths := s.paths
	s.mu.Unlock()
	if paths != nil && ev.Kind == store.EventRaised {
		if text := paths.Summary(ctx, ev.ID, wait); text != "" {
			body += "\n" + text
		}
	}
	s.fanOut(ctx, ev.Kind, Title(ev), body)
}

// fanOut sends a message to every enabled channel in parallel. Channels that do not want to hear about ended
// alarms are skipped for messages of kind cleared. While Run runs it only hands the message to the queues of the
// channels; otherwise it waits until every channel has it.
func (s *Service) fanOut(ctx context.Context, kind, title, body string) {
	channels, err := s.st.ListChannels(ctx)
	if err != nil {
		s.log.Error("The channels could not be read, so an alarm was not announced.", "problem", err.Error())
		return
	}
	var wg sync.WaitGroup
	for _, ch := range channels {
		if !ch.Enabled || (kind == store.EventCleared && !ch.SendEnded) {
			continue
		}
		if s.lanes != nil {
			select {
			case s.lane(ch.ID) <- func() { _ = s.send(ctx, ch, title, body) }:
			default:
				s.log.Warn("A notification was dropped because too many wait for this channel. Check why it is slow or raise the setting notify.queue_size.",
					"channel", ch.Name, "title", title)
			}
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.send(ctx, ch, title, body)
		}()
	}
	wg.Wait()
}

// send delivers one message to a channel, tries again after a failure and records the result.
func (s *Service) send(ctx context.Context, ch store.Channel, title, body string) error {
	raw, err := s.cipher.Open(ch.URLSealed)
	if err != nil {
		msg := fmt.Sprintf("The address of the channel %q cannot be read: %v. Open the channel and enter the address again.", ch.Name, err)
		_ = s.st.RecordDelivery(context.WithoutCancel(ctx), ch.ID, s.now(), false, msg)
		s.log.Error(msg)
		return err
	}
	err = s.attempt(ctx, raw, title, body)
	if err != nil {
		msg := Failure(raw, err)
		_ = s.st.RecordDelivery(context.WithoutCancel(ctx), ch.ID, s.now(), false, msg)
		s.log.Warn("A notification could not be delivered.", "channel", ch.Name, "problem", msg)
		return fmt.Errorf("%s", msg)
	}
	_ = s.st.RecordDelivery(context.WithoutCancel(ctx), ch.ID, s.now(), true, "")
	return nil
}

// attempt sends once and repeats after a failure as often as the setting notify.retries allows.
func (s *Service) attempt(ctx context.Context, raw, title, body string) error {
	v := s.values()
	tries := v.Int("notify.retries") + 1
	var err error
	for i := 0; i < tries; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return err
			case <-time.After(v.Duration("notify.retry_wait_seconds")):
			}
		}
		c, cancel := context.WithTimeout(ctx, v.Duration("notify.send_timeout_seconds"))
		err = s.sender.Send(c, raw, title, body)
		cancel()
		if err == nil {
			return nil
		}
	}
	return err
}

// ChannelView is a channel as the API shows it: the address is hidden.
type ChannelView struct {
	store.Channel
	Address string `json:"address"`
}

// List returns the channels with hidden addresses.
func (s *Service) List(ctx context.Context) ([]ChannelView, error) {
	channels, err := s.st.ListChannels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ChannelView, 0, len(channels))
	for _, c := range channels {
		out = append(out, ChannelView{Channel: c, Address: c.Scheme + "://…"})
	}
	return out, nil
}

// Schemes lists the supported services.
func (s *Service) Schemes() []string { return s.sender.Schemes() }

// ChannelInput holds the fields a person sent. A nil field stays as it is; on creation the address is required.
type ChannelInput struct {
	Name      *string
	URL       *string
	Enabled   *bool
	SendEnded *bool
}

// Save creates a channel (id 0) or changes one.
func (s *Service) Save(ctx context.Context, id int64, in ChannelInput) (ChannelView, error) {
	c := store.Channel{Enabled: true, SendEnded: true}
	if id != 0 {
		var err error
		if c, err = s.st.GetChannel(ctx, id); err != nil {
			return ChannelView{}, err
		}
	}
	if in.Name != nil {
		c.Name = strings.TrimSpace(*in.Name)
	}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	if in.SendEnded != nil {
		c.SendEnded = *in.SendEnded
	}
	if in.URL != nil {
		raw := strings.TrimSpace(*in.URL)
		if err := s.checkAddress(raw); err != nil {
			return ChannelView{}, err
		}
		sealed, err := s.cipher.Seal(raw)
		if err != nil {
			return ChannelView{}, err
		}
		c.URLSealed, c.Scheme = sealed, SchemeOf(raw)
	} else if id == 0 {
		return ChannelView{}, apperr.New("channel_address_missing", "The channel has no address.",
			"Enter the address of the service, for example ntfy://ntfy.sh/my-topic.")
	}
	if c.Name == "" {
		c.Name = c.Scheme
	}
	var saved store.Channel
	if id == 0 {
		var err error
		if saved, err = s.st.CreateChannel(ctx, c); err != nil {
			return ChannelView{}, err
		}
	} else {
		if err := s.st.UpdateChannel(ctx, c); err != nil {
			return ChannelView{}, err
		}
		saved, _ = s.st.GetChannel(ctx, id)
	}
	return ChannelView{Channel: saved, Address: saved.Scheme + "://…"}, nil
}

// checkAddress explains what is wrong with an address, without repeating its secret parts.
func (s *Service) checkAddress(raw string) error {
	scheme := SchemeOf(raw)
	if scheme == "" {
		return apperr.New("channel_address_invalid", "The address has no service in front of \"://\".",
			"Start the address with the service, for example ntfy://ntfy.sh/my-topic or telegram://TOKEN@telegram?chats=ID.")
	}
	known := s.sender.Schemes()
	found := false
	for _, k := range known {
		if k == scheme {
			found = true
		}
	}
	if !found {
		return apperr.New("channel_service_unknown", fmt.Sprintf("The service %q is not supported.", scheme),
			"Use one of these: "+strings.Join(known, ", ")+".")
	}
	if err := s.sender.Validate(raw); err != nil {
		return apperr.New("channel_address_invalid",
			fmt.Sprintf("The address for %s is not complete or not correct: %s.", scheme, strings.TrimRight(Redact(err.Error(), raw), ". ")),
			"Compare it with the example for this service in the documentation of Shoutrrr and enter it again.")
	}
	return nil
}

// Remove deletes a channel.
func (s *Service) Remove(ctx context.Context, id int64) error { return s.st.DeleteChannel(ctx, id) }

// TestResult is the outcome of a test message.
type TestResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Hint    string `json:"hint"`
}

// MailHint tells people to look in the spam folder; every text that announces a mail carries it.
func MailHint(scheme string) string {
	if scheme == "smtp" {
		return "If the mail does not arrive in the inbox, check the spam or junk folder."
	}
	return ""
}

// Test sends a test message to a saved channel (id) or to an address that is not saved yet (raw).
func (s *Service) Test(ctx context.Context, id int64, raw string) (TestResult, error) {
	var ch store.Channel
	if id != 0 {
		var err error
		if ch, err = s.st.GetChannel(ctx, id); err != nil {
			return TestResult{}, err
		}
		if raw = strings.TrimSpace(raw); raw == "" {
			if raw, err = s.cipher.Open(ch.URLSealed); err != nil {
				return TestResult{}, apperr.New("channel_address_unreadable", "The saved address of this channel cannot be read: "+err.Error()+".",
					"Enter the address again and save the channel.")
			}
		}
	}
	raw = strings.TrimSpace(raw)
	if err := s.checkAddress(raw); err != nil {
		return TestResult{}, err
	}
	scheme := SchemeOf(raw)
	err := s.attemptOnce(ctx, raw)
	if id != 0 {
		problem := ""
		if err != nil {
			problem = Failure(raw, err)
		}
		_ = s.st.RecordDelivery(context.WithoutCancel(ctx), id, s.now(), err == nil, problem)
	}
	if err != nil {
		return TestResult{OK: false, Message: Failure(raw, err), Hint: "Check the address, the access data of the service and that this server can reach it."}, nil
	}
	return TestResult{OK: true, Message: "The test message was handed to " + scheme + ".", Hint: MailHint(scheme)}, nil
}

// attemptOnce sends the test message a single time, with the timeout from the settings.
func (s *Service) attemptOnce(ctx context.Context, raw string) error {
	c, cancel := context.WithTimeout(ctx, s.values().Duration("notify.send_timeout_seconds"))
	defer cancel()
	return s.sender.Send(c, raw, "Smokeping-ng test message", "This is a test message from Smokeping-ng. Alarms will arrive in this channel.")
}
