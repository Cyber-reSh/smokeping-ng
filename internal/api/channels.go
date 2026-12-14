package api

import (
	"net/http"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/auth"
	"github.com/brightcolor/smokeping-ng/internal/notify"
)

// channelRequest holds the fields a person sent for a channel. The address is only sent when it is new or changed.
type channelRequest struct {
	Name      *string `json:"name"`
	URL       *string `json:"url"`
	Enabled   *bool   `json:"enabled"`
	SendEnded *bool   `json:"sendEnded"`
}

func (c channelRequest) input() notify.ChannelInput {
	return notify.ChannelInput{Name: c.Name, URL: c.URL, Enabled: c.Enabled, SendEnded: c.SendEnded}
}

// notifier returns the notification service or answers with a readable error when it is not wired.
func (s *server) notifier(w http.ResponseWriter, r *http.Request) Notifier {
	if s.Notify == nil {
		writeError(w, r, apperr.New("notifications_unavailable", "Notifications are not available in this server.",
			"Restart Smokeping-ng with the normal serve command."))
		return nil
	}
	return s.Notify
}

func (s *server) listChannels(w http.ResponseWriter, r *http.Request, _ auth.User) {
	n := s.notifier(w, r)
	if n == nil {
		return
	}
	channels, err := n.List(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": channels, "services": n.Schemes()})
}

func (s *server) createChannel(w http.ResponseWriter, r *http.Request, _ auth.User) {
	n := s.notifier(w, r)
	if n == nil {
		return
	}
	var req channelRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	ch, err := n.Save(r.Context(), 0, req.input())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"channel": ch})
}

func (s *server) patchChannel(w http.ResponseWriter, r *http.Request, _ auth.User) {
	n := s.notifier(w, r)
	if n == nil {
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req channelRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	ch, err := n.Save(r.Context(), id, req.input())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channel": ch})
}

func (s *server) deleteChannel(w http.ResponseWriter, r *http.Request, _ auth.User) {
	n := s.notifier(w, r)
	if n == nil {
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := n.Remove(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// testRequest asks for a test message: to a saved channel (id), to an address that is not saved yet (url), or to
// a saved channel with a changed address (both).
type testRequest struct {
	ID  int64  `json:"id"`
	URL string `json:"url"`
}

func (s *server) testChannel(w http.ResponseWriter, r *http.Request, _ auth.User) {
	n := s.notifier(w, r)
	if n == nil {
		return
	}
	var req testRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if req.ID == 0 && req.URL == "" {
		writeError(w, r, apperr.New("test_target_missing", "Nothing was named for the test message.",
			"Send the id of a saved channel or the address to try, for example {\"url\": \"ntfy://ntfy.sh/my-topic\"}."))
		return
	}
	res, err := n.Test(r.Context(), req.ID, req.URL)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
