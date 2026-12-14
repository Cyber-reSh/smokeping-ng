package api

import (
	"context"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/notify"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// fakeNotifier keeps channels in memory.
type fakeNotifier struct {
	channels []notify.ChannelView
	tested   []string
}

func (f *fakeNotifier) List(context.Context) ([]notify.ChannelView, error) { return f.channels, nil }
func (f *fakeNotifier) Schemes() []string                                  { return []string{"ntfy", "smtp"} }
func (f *fakeNotifier) Save(_ context.Context, id int64, in notify.ChannelInput) (notify.ChannelView, error) {
	if in.URL != nil && !strings.Contains(*in.URL, "://") {
		return notify.ChannelView{}, apperr.New("channel_address_invalid", "The address has no service in front of \"://\".", "Start the address with the service.")
	}
	v := notify.ChannelView{Channel: store.Channel{ID: id, Enabled: true}, Address: "ntfy://…"}
	if id == 0 {
		v.ID = int64(len(f.channels) + 1)
		f.channels = append(f.channels, v)
	}
	if in.Name != nil {
		v.Name = *in.Name
	}
	return v, nil
}
func (f *fakeNotifier) Remove(_ context.Context, id int64) error {
	if id != 1 {
		return apperr.New("not_found", "There is no such channel.", "")
	}
	return nil
}
func (f *fakeNotifier) Test(_ context.Context, id int64, raw string) (notify.TestResult, error) {
	f.tested = append(f.tested, raw)
	return notify.TestResult{OK: true, Message: "sent", Hint: notify.MailHint("smtp")}, nil
}

func TestChannelPathsNeedASignedInUser(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("DELETE", "/api/v1/session", nil)
	if resp, _ := h.call("GET", "/api/v1/notification-channels", nil); resp.StatusCode != 401 {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
	if resp, _ := h.call("POST", "/api/v1/notification-tests", map[string]any{"url": "ntfy://x/y"}); resp.StatusCode != 401 {
		t.Errorf("test status = %d, want 401", resp.StatusCode)
	}
}

func TestChannelPathsExplainWhenNotificationsAreNotWired(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, out := h.call("GET", "/api/v1/notification-channels", nil)
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "not available") {
		t.Errorf("status = %d, message %q", resp.StatusCode, errMessage(out))
	}
}

func TestCreateListPatchAndDeleteAChannel(t *testing.T) {
	h := newHarnessWith(t, func(d *Deps) { d.Notify = &fakeNotifier{} })
	h.setup()
	resp, out := h.call("POST", "/api/v1/notification-channels", map[string]any{"name": "Phone", "url": "ntfy://ntfy.sh/topic"})
	if resp.StatusCode != 201 || out["channel"].(map[string]any)["address"] != "ntfy://…" {
		t.Fatalf("create = %d %v; the address must stay hidden", resp.StatusCode, out)
	}
	resp, out = h.call("GET", "/api/v1/notification-channels", nil)
	if resp.StatusCode != 200 || len(out["channels"].([]any)) != 1 || len(out["services"].([]any)) != 2 {
		t.Errorf("list = %d %v, want one channel and the services", resp.StatusCode, out)
	}
	if resp, _ := h.call("PATCH", "/api/v1/notification-channels/1", map[string]any{"name": "Mobile"}); resp.StatusCode != 200 {
		t.Errorf("patch = %d", resp.StatusCode)
	}
	if resp, _ := h.call("DELETE", "/api/v1/notification-channels/1", nil); resp.StatusCode != 204 {
		t.Errorf("delete = %d", resp.StatusCode)
	}
	if resp, _ := h.call("DELETE", "/api/v1/notification-channels/abc", nil); resp.StatusCode != 404 {
		t.Errorf("delete of a bad id = %d, want 404", resp.StatusCode)
	}
	if resp, _ := h.call("PUT", "/api/v1/notification-channels", nil); resp.StatusCode != 405 {
		t.Errorf("PUT = %d, want 405", resp.StatusCode)
	}
}

func TestRefusedAddressComesBackReadable(t *testing.T) {
	h := newHarnessWith(t, func(d *Deps) { d.Notify = &fakeNotifier{} })
	h.setup()
	resp, out := h.call("POST", "/api/v1/notification-channels", map[string]any{"url": "just text"})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "service in front") {
		t.Errorf("status = %d, message %q", resp.StatusCode, errMessage(out))
	}
}

func TestTestMessageNeedsATargetAndPassesTheHint(t *testing.T) {
	n := &fakeNotifier{}
	h := newHarnessWith(t, func(d *Deps) { d.Notify = n })
	h.setup()
	resp, out := h.call("POST", "/api/v1/notification-tests", map[string]any{})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "Nothing was named") {
		t.Errorf("empty test = %d %q", resp.StatusCode, errMessage(out))
	}
	resp, out = h.call("POST", "/api/v1/notification-tests", map[string]any{"url": "smtp://u:p@h/?to=a@b"})
	if resp.StatusCode != 200 || out["ok"] != true || !strings.Contains(out["hint"].(string), "spam") || len(n.tested) != 1 {
		t.Errorf("test = %d %v, tested %v", resp.StatusCode, out, n.tested)
	}
}
