package notify

import (
	"context"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/store"
)

// ownState remembers what the server last knew about its own problems.
type ownState struct {
	badSince  time.Time // when the problems that are there now were first seen; zero when there are none
	wellSince time.Time // when an announced problem was first seen gone; zero otherwise
	announced bool      // the channels heard about a problem and wait for its end
}

// The titles of the messages about the server itself.
const (
	OwnProblemTitle = "Smokeping-ng has a problem"
	OwnWellTitle    = "Smokeping-ng works normally again"
)

// SetHealth sets the source of the problems the server has with itself, for example that rounds cannot be saved
// or start late. Run announces a problem that stays for health.notify_after_minutes to the channels.
func (s *Service) SetHealth(problems func() []string) {
	s.mu.Lock()
	s.health = problems
	s.mu.Unlock()
}

// OwnProblemBody lists the problems of the server and names the time.
func OwnProblemBody(problems []string, at time.Time) string {
	return "The server reports about itself:\n- " + strings.Join(problems, "\n- ") +
		"\nThe web interface shows the current state. Time: " + at.UTC().Format(time.RFC3339)
}

// checkOwn looks at the problems of the server itself. A problem that stays for health.notify_after_minutes is
// announced once; its end is announced after the server was well for as long. 0 switches both off.
func (s *Service) checkOwn(ctx context.Context) {
	s.mu.Lock()
	health := s.health
	s.mu.Unlock()
	after := s.values().Duration("health.notify_after_minutes")
	if health == nil || after == 0 {
		s.own = ownState{}
		return
	}
	now, problems := s.now(), health()
	if len(problems) > 0 {
		s.own.wellSince = time.Time{}
		if s.own.badSince.IsZero() {
			s.own.badSince = now
		}
		if !s.own.announced && now.Sub(s.own.badSince) >= after {
			s.own.announced = true
			s.fanOut(ctx, store.EventRaised, OwnProblemTitle, OwnProblemBody(problems, now))
		}
		return
	}
	s.own.badSince = time.Time{}
	if !s.own.announced {
		return
	}
	if s.own.wellSince.IsZero() {
		s.own.wellSince = now
	}
	if now.Sub(s.own.wellSince) >= after {
		s.own = ownState{}
		s.fanOut(ctx, store.EventCleared, OwnWellTitle, "The server reports no problem with itself any more. Time: "+now.UTC().Format(time.RFC3339))
	}
}
