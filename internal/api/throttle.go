package api

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/auth"
)

// actionWindow is the span the setting api.max_tests_per_minute counts over; the name of the setting fixes it.
const actionWindow = time.Minute

// actionLimiter counts the actions of every account that send traffic on demand: test rounds, traces, port
// searches, path tests and test notifications. They share one budget per account and minute.
type actionLimiter struct {
	mu   sync.Mutex
	seen map[int64][]time.Time
}

func newActionLimiter() *actionLimiter { return &actionLimiter{seen: map[int64][]time.Time{}} }

// allow counts one action of the account at now. It returns false and the time to wait when the account already
// started most actions within the last minute. most of 0 or less allows everything.
func (l *actionLimiter) allow(user int64, most int, now time.Time) (time.Duration, bool) {
	if most <= 0 {
		return 0, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.seen[user][:0]
	for _, at := range l.seen[user] {
		if now.Sub(at) < actionWindow {
			kept = append(kept, at)
		}
	}
	for id, list := range l.seen { // forget accounts that were quiet for a minute
		if id != user && (len(list) == 0 || now.Sub(list[len(list)-1]) >= actionWindow) {
			delete(l.seen, id)
		}
	}
	if len(kept) >= most {
		l.seen[user] = kept
		return kept[len(kept)-most].Add(actionWindow).Sub(now), false
	}
	l.seen[user] = append(kept, now)
	return 0, true
}

// throttled lets an action through while the account stays within api.max_tests_per_minute, and answers 429 with
// the time to wait otherwise.
func (s *server) throttled(h func(http.ResponseWriter, *http.Request, auth.User)) func(http.ResponseWriter, *http.Request, auth.User) {
	return func(w http.ResponseWriter, r *http.Request, u auth.User) {
		most := s.Settings.Current().Int("api.max_tests_per_minute")
		wait, ok := s.actions.allow(u.ID, most, s.Now())
		if !ok {
			seconds := int(math.Ceil(wait.Seconds()))
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeError(w, r, apperr.New("too_many_tests",
				fmt.Sprintf("You started %d tests, traces or port searches within the last minute, the limit of the setting api.max_tests_per_minute.", most),
				fmt.Sprintf("Wait %d seconds and try again, or let an administrator raise the setting.", seconds)))
			return
		}
		h(w, r, u)
	}
}
