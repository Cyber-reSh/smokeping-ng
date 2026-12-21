package probe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// How far a sign-in check goes.
const (
	// DepthReady stops once the server is ready for a sign-in: connection, TLS, greeting and capabilities. No
	// credentials are needed or sent.
	DepthReady = "ready"
	// DepthLogin signs in with the credentials of the check and measures the time until the server accepts.
	DepthLogin = "login"
	// DepthReject signs in with credentials that must fail and measures the time until the server refuses.
	DepthReject = "reject"
)

// How a check of the depth reject chooses its wrong credentials.
const (
	// RejectUnknownUser signs in as a user that does not exist, so that no real account can be locked.
	RejectUnknownUser = "unknown_user"
	// RejectWrongPassword signs in as the user of the check with a wrong password.
	RejectWrongPassword = "wrong_password"
)

// depth returns the depth of the check; a check from before depths existed signs in.
func (m *MailLogin) depth() string {
	if m.Depth == "" {
		return DepthLogin
	}
	return m.Depth
}

// secretLength is the number of random bytes of a wrong password.
const secretLength = 12

// credentials returns the user name and the password a sign-in sends, and whether the server is expected to refuse.
// A wrong password is new for every attempt, so that a server cannot learn it.
func (m *MailLogin) credentials() (user, pass string, expectRefusal bool) {
	if m.depth() != DepthReject {
		return m.Username, m.Password, false
	}
	buf := make([]byte, secretLength)
	_, _ = rand.Read(buf)
	pass = "x" + hex.EncodeToString(buf) // plain ASCII, so that LOGIN can carry it
	if m.RejectWith == RejectWrongPassword {
		return m.Username, pass, true
	}
	name := m.InvalidUsername
	if name == "" {
		name = "smokeping-ng-probe"
	}
	return name, pass, true
}

// settle turns what the server said about a sign-in into the state of the attempt. refused says the server refused
// the credentials. It reports whether the attempt counts as a measurement: a sign-in that the server accepts for a
// check of the depth login, a refusal for a check of the depth reject.
func (a *attempt) settle(m *MailLogin, user, pass string, refused bool, serverText string) bool {
	if m.depth() == DepthReject {
		if refused {
			return true
		}
		a.note = fmt.Sprintf("The server accepted the sign-in of %s, which should have failed. Check that the server refuses unknown users and wrong passwords.", user)
		return false
	}
	if refused {
		a.refused, a.note = true, refusedNote(user, serverText, pass)
		return false
	}
	return true
}

// rejectBook remembers when a check with wrong credentials last signed in, so that it cannot be run faster than
// the setting allows: a server may block an address that fails too often.
type rejectBook struct {
	mu   sync.Mutex
	last map[string]time.Time
}

// allow reports whether a round for key may run now. When it may, the round counts as started.
func (b *rejectBook) allow(key string, every time.Duration, now time.Time) (time.Time, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.last == nil {
		b.last = map[string]time.Time{}
	}
	if at, ok := b.last[key]; ok && now.Before(at.Add(every)) {
		return at.Add(every), false
	}
	for k, at := range b.last {
		if now.After(at.Add(every)) {
			delete(b.last, k)
		}
	}
	b.last[key] = now
	return time.Time{}, true
}

func tooSoonError(until time.Time, every time.Duration) error {
	return apperr.New("sign_in_too_soon",
		fmt.Sprintf("A check with wrong credentials signs in at most every %s, and the next time is %s.", seconds(every), until.UTC().Format("15:04:05 UTC")),
		"Wait a moment, or set a longer step on the check. The limit is the setting probe.login.reject_min_interval_seconds.")
}

// loginState is what the sign-in probes of one kind share: the clock, the pause after a refusal and the limit for
// checks with wrong credentials.
type loginState struct {
	now     func() time.Time
	book    refusalBook
	rejects rejectBook
}

// run runs a round of sign-ins. attemptFn makes one sign-in on a new connection.
func (st *loginState) run(ctx context.Context, kind, address string, o Options, attemptFn func(context.Context, *net.Dialer) attempt) (Result, error) {
	m := o.Mail
	switch m.depth() {
	case DepthReady, DepthLogin, DepthReject:
	default:
		return Result{}, apperr.New("invalid_setting", fmt.Sprintf("The %s check has no valid depth.", kind), "Choose ready, login or reject in the check.")
	}
	if err := CheckSourceAddress(o.SourceAddress); err != nil {
		return Result{}, err
	}
	dialer, err := GuardedDialer(o.Guard, o.IPVersion, o.SourceAddress, o.Timeout)
	if err != nil {
		return Result{}, err
	}
	key := mailKey(kind, address, o)
	switch m.depth() {
	case DepthLogin:
		if until := st.book.pausedUntil(key, st.now()); !until.IsZero() {
			return Result{}, pausedError(until)
		}
	case DepthReject:
		if m.RejectMinInterval > 0 {
			if until, ok := st.rejects.allow(key, m.RejectMinInterval, st.now()); !ok {
				return Result{}, tooSoonError(until, m.RejectMinInterval)
			}
		}
	}
	res := Result{Sent: o.Count}
	var seen []Timings
	for i := 0; i < o.Count; i++ {
		if i > 0 {
			if err := sleep(ctx, o.PacketInterval); err != nil {
				return Result{}, err
			}
		}
		a := attemptFn(ctx, dialer)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if !a.expires.IsZero() {
			res.CertExpires = a.expires
		}
		switch {
		case a.dialErr != nil && i == 0 && isUnresolvable(a.dialErr):
			return Result{}, ErrHostUnresolvable
		case a.refused:
			res.Sent, res.Note = i+1, a.note
			res.Stages = stageMedians(seen)
			if m.PauseAfterRefusal > 0 {
				now := st.now()
				st.book.refuse(key, now.Add(m.PauseAfterRefusal), now)
			}
			return res, nil
		case a.note != "":
			res.Note = a.note
		default:
			seen = append(seen, a.stages)
			res.RTTs = append(res.RTTs, a.took)
		}
	}
	res.Stages = stageMedians(seen)
	return res, nil
}

func noLoginError(name string) error {
	return apperr.New("no_mail_login", fmt.Sprintf("The %s check has no sign-in to run.", name), "Open the check and save it again.")
}

func invalidPortError(name string) error {
	return apperr.New("invalid_port", fmt.Sprintf("The %s check has no valid port.", name), "Use a port from 1 to 65535.")
}

func invalidTLSError(name string) error {
	return apperr.New("invalid_setting", fmt.Sprintf("The %s check has no valid TLS mode.", name), "Choose implicit, starttls or none in the check.")
}

func plainSecretError(name string) error {
	return apperr.New("plain_secret", fmt.Sprintf("The %s check would send a password without encryption.", name),
		"Choose the TLS mode implicit or starttls, or use the depth ready, which sends no password.")
}
