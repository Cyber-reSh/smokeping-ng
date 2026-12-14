// Package notify carries alarms to people: channels hold an address of a messaging or mail service, and every
// alarm that starts or ends goes to each enabled channel.
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// Service manages the channels and delivers alarms to them.
type Service struct {
	st     *store.Store
	sender Sender
	cipher *Cipher
	log    *slog.Logger
	now    func() time.Time

	mu    sync.Mutex
	vals  config.Values
	queue chan store.AlertEvent
}

// New creates the service. The queue size comes from the setting notify.queue_size and is read once.
func New(st *store.Store, sender Sender, c *Cipher, vals config.Values, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{st: st, sender: sender, cipher: c, vals: vals, now: now, log: slog.Default(),
		queue: make(chan store.AlertEvent, vals.Int("notify.queue_size"))}
}

// SetValues replaces the settings.
func (s *Service) SetValues(v config.Values) {
	s.mu.Lock()
	s.vals = v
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

// Run delivers queued alarms until ctx ends.
func (s *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-s.queue:
			s.deliver(ctx, ev)
		}
	}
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

// deliver sends one alarm to every enabled channel, the channels in parallel.
func (s *Service) deliver(ctx context.Context, ev store.AlertEvent) {
	channels, err := s.st.ListChannels(ctx)
	if err != nil {
		s.log.Error("The channels could not be read, so an alarm was not announced.", "problem", err.Error())
		return
	}
	var wg sync.WaitGroup
	for _, ch := range channels {
		if !ch.Enabled || (ev.Kind == store.EventCleared && !ch.SendEnded) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.send(ctx, ch, Title(ev), Body(ev))
		}()
	}
	wg.Wait()
}

// send delivers one message to a channel, tries again after a failure and records the result.
func (s *Service) send(ctx context.Context, ch store.Channel, title, body string) error {
	raw, err := s.cipher.Open(ch.URLSealed)
	if err != nil {
		msg := fmt.Sprintf("The address of the channel %q cannot be read: %v. Open the channel and enter the address again.", ch.Name, err)
		_ = s.st.RecordDelivery(ctx, ch.ID, s.now(), false, msg)
		s.log.Error(msg)
		return err
	}
	err = s.attempt(ctx, raw, title, body)
	if err != nil {
		msg := Failure(raw, err)
		_ = s.st.RecordDelivery(ctx, ch.ID, s.now(), false, msg)
		s.log.Warn("A notification could not be delivered.", "channel", ch.Name, "problem", msg)
		return fmt.Errorf("%s", msg)
	}
	_ = s.st.RecordDelivery(ctx, ch.ID, s.now(), true, "")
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
		_ = s.st.RecordDelivery(ctx, id, s.now(), err == nil, problem)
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
