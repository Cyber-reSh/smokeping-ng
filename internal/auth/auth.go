// Package auth handles the first-run setup, passwords, login with lockout, and sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/secret"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// Errors that callers compare with errors.Is.
var (
	ErrSetupClosed  = apperr.New("setup_closed", "The setup is already complete.", "Sign in with the administrator account.")
	ErrBadSetupCode = apperr.New("bad_setup_code", "The setup code is wrong.",
		"Run \"spng setup-code\" on the server (in Docker: docker exec <container> spng setup-code) or look for the code in the server log.")
	ErrInvalidCredentials = apperr.New("invalid_credentials", "The user name or the password is wrong.", "Check both and try again.")
	ErrLocked             = apperr.New("account_locked", "Too many failed sign-in attempts. The account is locked for now.", "Try again later.")
	ErrUnauthenticated    = apperr.New("unauthenticated", "You are not signed in, or your session has ended.", "Please sign in again.")
)

const (
	maxPasswordLength = 256
	minUsernameLength = 3
	maxUsernameLength = 64
	metaSetupCode     = "setup_code"
)

// User is a signed-in person. In stage 1 the only role is "admin".
type User struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// Session is a login. ID is the secret for the cookie and is never stored in plain text.
type Session struct {
	ID        string
	User      User
	ExpiresAt time.Time
}

// Service implements the account rules on top of the store.
type Service struct {
	st  *store.Store
	now func() time.Time

	mu        sync.Mutex
	vals      config.Values
	dummyOnce sync.Once
	dummyHash string

	gate     hashGate
	failures addressFailures
	sealer   *secret.Cipher // seals the keys of authenticator apps; nil turns two-step sign-in off
}

// New creates the service. now is the clock; pass time.Now outside tests.
func New(st *store.Store, vals config.Values, now func() time.Time) *Service {
	return &Service{st: st, vals: vals, now: now}
}

// SetSealer sets the cipher that seals the keys of authenticator apps. Without it two-step sign-in cannot be used.
func (s *Service) SetSealer(c *secret.Cipher) {
	s.mu.Lock()
	s.sealer = c
	s.mu.Unlock()
}

// SetValues replaces the settings (for example after an administrator changed one).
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

// CookieName returns the name of the session cookie (setting session.cookie_name).
func (s *Service) CookieName() string { return s.values().String("session.cookie_name") }

// SessionTTL returns how long a session lasts (setting auth.session_ttl_hours).
func (s *Service) SessionTTL() time.Duration { return s.values().Duration("auth.session_ttl_hours") }

// NeedsSetup reports whether no administrator exists yet.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	var n int
	if err := s.st.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n); err != nil {
		return false, err
	}
	return n == 0, nil
}

func newSetupCode() (string, error) {
	raw := make([]byte, 10)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	c := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw) // 16 characters
	return c[0:4] + "-" + c[4:8] + "-" + c[8:12] + "-" + c[12:16], nil
}

func normalizeCode(c string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(c)))
}

// SetupCode returns the one-time code for the first-run setup and creates it on first use.
// Only the operator can see it: through `spng setup-code` or in the server log.
func (s *Service) SetupCode(ctx context.Context) (string, error) {
	need, err := s.NeedsSetup(ctx)
	if err != nil {
		return "", err
	}
	if !need {
		return "", ErrSetupClosed
	}
	code, err := newSetupCode()
	if err != nil {
		return "", err
	}
	db := s.st.DB()
	if _, err := db.ExecContext(ctx, "INSERT OR IGNORE INTO meta (key, value) VALUES (?, ?)", metaSetupCode, code); err != nil {
		return "", err
	}
	var stored string
	if err := db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", metaSetupCode).Scan(&stored); err != nil {
		return "", err
	}
	return stored, nil
}

func (s *Service) checkPassword(username, password string) error {
	min := s.values().Int("auth.password_min_length")
	n := utf8.RuneCountInString(password)
	switch {
	case n < min:
		return apperr.New("weak_password", fmt.Sprintf("The password is too short: it needs at least %d characters, yours has %d.", min, n),
			"Choose a longer password, for example a few words in a row.")
	case n > maxPasswordLength:
		return apperr.New("weak_password", fmt.Sprintf("The password is longer than %d characters.", maxPasswordLength), "Choose a shorter password.")
	case strings.EqualFold(strings.TrimSpace(password), strings.TrimSpace(username)):
		return apperr.New("weak_password", "The password must differ from the user name.", "Choose another password.")
	}
	return nil
}

func cleanUsername(name string) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n < minUsernameLength || n > maxUsernameLength {
		return "", apperr.New("invalid_username", fmt.Sprintf("The user name needs %d to %d characters.", minUsernameLength, maxUsernameLength), "Choose another user name.")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", apperr.New("invalid_username", "The user name contains control characters.", "Use letters, digits and common punctuation.")
		}
	}
	return name, nil
}

// CreateFirstAdmin creates the first administrator when code matches the setup code, and signs them in.
// It works only while no administrator exists.
func (s *Service) CreateFirstAdmin(ctx context.Context, code, username, password string) (Session, error) {
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()

	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n); err != nil {
		return Session{}, err
	}
	if n > 0 {
		return Session{}, ErrSetupClosed
	}
	var stored string
	err = tx.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", metaSetupCode).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && subtle.ConstantTimeCompare([]byte(normalizeCode(code)), []byte(normalizeCode(stored))) != 1) {
		return Session{}, ErrBadSetupCode
	}
	if err != nil {
		return Session{}, err
	}
	name, err := cleanUsername(username)
	if err != nil {
		return Session{}, err
	}
	if err := s.checkPassword(name, password); err != nil {
		return Session{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return Session{}, err
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO users (name, password_hash, role, created_at) VALUES (?, ?, 'admin', ?)", name, hash, s.now().UnixMilli())
	if err != nil {
		return Session{}, err
	}
	uid, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, "DELETE FROM meta WHERE key = ?", metaSetupCode); err != nil {
		return Session{}, err
	}
	sess, err := s.createSession(ctx, tx, User{ID: uid, Name: name, Role: "admin"})
	if err != nil {
		return Session{}, err
	}
	return sess, tx.Commit()
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func hashID(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func (s *Service) createSession(ctx context.Context, db execer, u User) (Session, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Session{}, err
	}
	id := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	exp := now.Add(s.SessionTTL())
	if _, err := db.ExecContext(ctx, "INSERT INTO sessions (id_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)",
		hashID(id), u.ID, now.UnixMilli(), exp.UnixMilli()); err != nil {
		return Session{}, err
	}
	return Session{ID: id, User: u, ExpiresAt: exp}, nil
}

// Login checks the credentials and opens a session. It is SignIn without a code, for accounts without an
// authenticator app.
func (s *Service) Login(ctx context.Context, username, password string) (Session, error) {
	return s.SignIn(ctx, username, password, "")
}

// SignIn checks the password and, when the account uses two-step sign-in, the code of the authenticator app or a
// recovery code, and opens a session. After auth.max_failed_logins wrong passwords or codes in a row the account is
// locked for auth.lockout_minutes, even for the right ones. Without a code such an account answers ErrCodeRequired.
func (s *Service) SignIn(ctx context.Context, username, password, code string) (Session, error) {
	// Every password check needs much memory; only auth.max_concurrent_logins run at once, the rest wait.
	release, err := s.hashSlot(ctx)
	if err != nil {
		return Session{}, err
	}
	defer release()

	db := s.st.DB()
	now := s.now()
	_, _ = db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", now.UnixMilli())

	a, err := s.loadAccount(ctx, "name = ?", strings.TrimSpace(username))
	if errors.Is(err, sql.ErrNoRows) {
		// Spend the same time as for a real user so the answer time does not reveal which names exist.
		s.dummyOnce.Do(func() { s.dummyHash, _ = hashPassword("dummy-password-for-timing") })
		verify(password, s.dummyHash)
		return Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return Session{}, err
	}
	if err := s.authenticate(ctx, a, password, code, now); err != nil {
		return Session{}, err
	}
	return s.createSession(ctx, db, a.User)
}

// account is the row of a user as the sign-in needs it.
type account struct {
	User
	hash        string
	lockedUntil int64
	otpKey      string // sealed key of the authenticator app, empty when two-step sign-in is off
}

func (s *Service) loadAccount(ctx context.Context, where string, arg any) (account, error) {
	var a account
	err := s.st.DB().QueryRowContext(ctx, "SELECT id, name, role, password_hash, locked_until, totp_key FROM users WHERE "+where, arg).
		Scan(&a.ID, &a.Name, &a.Role, &a.hash, &a.lockedUntil, &a.otpKey)
	return a, err
}

// authenticate checks the password and, when the account has an authenticator app, the code. Wrong passwords and
// codes count toward the lockout; a complete success clears the count. The caller holds a slot of the hash gate.
func (s *Service) authenticate(ctx context.Context, a account, password, code string, now time.Time) error {
	db := s.st.DB()
	if a.lockedUntil > now.UnixMilli() {
		return lockedError(now, a.lockedUntil)
	}
	if !verify(password, a.hash) {
		if err := s.countFailure(ctx, a.ID, now); err != nil {
			return err
		}
		return ErrInvalidCredentials
	}
	if a.otpKey != "" {
		// A right password alone neither counts nor clears the count, so that it cannot reset the guesses of a code.
		if strings.TrimSpace(code) == "" {
			return ErrCodeRequired
		}
		if err := s.checkSecondFactor(ctx, a.ID, a.otpKey, code, now); err != nil {
			if isCodeFailure(err) {
				if cerr := s.countFailure(ctx, a.ID, now); cerr != nil {
					return cerr
				}
			}
			return err
		}
	}
	// The right password counts only while the account is not locked: attempts running in parallel may have
	// locked it after this one read the row.
	res, err := db.ExecContext(ctx, "UPDATE users SET failed_logins = 0, locked_until = 0 WHERE id = ? AND locked_until <= ?", a.ID, now.UnixMilli())
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		var lockedUntil int64
		if err := db.QueryRowContext(ctx, "SELECT locked_until FROM users WHERE id = ?", a.ID).Scan(&lockedUntil); err != nil {
			return err
		}
		return lockedError(now, lockedUntil)
	}
	return nil
}

// countFailure counts one wrong password or code and locks the account once auth.max_failed_logins is reached.
func (s *Service) countFailure(ctx context.Context, userID int64, now time.Time) error {
	db := s.st.DB()
	// Counted in the database itself, so that parallel attempts cannot overwrite each other's count.
	var failed int
	if err := db.QueryRowContext(ctx, "UPDATE users SET failed_logins = failed_logins + 1 WHERE id = ? RETURNING failed_logins", userID).Scan(&failed); err != nil {
		return err
	}
	if failed >= s.values().Int("auth.max_failed_logins") {
		until := now.Add(s.values().Duration("auth.lockout_minutes")).UnixMilli()
		if _, err := db.ExecContext(ctx, "UPDATE users SET failed_logins = 0, locked_until = ? WHERE id = ?", until, userID); err != nil {
			return err
		}
	}
	return nil
}

func lockedError(now time.Time, lockedUntil int64) error {
	remaining := time.Duration(lockedUntil-now.UnixMilli()) * time.Millisecond
	minutes := max(int((remaining+time.Minute-1)/time.Minute), 1)
	return apperr.New(ErrLocked.Code,
		fmt.Sprintf("Too many failed sign-in attempts. The account is locked for another %d minute(s).", minutes),
		"Try again after that time, or ask another administrator.")
}

// Logout ends a session. Unknown IDs are ignored.
func (s *Service) Logout(ctx context.Context, sessionID string) error {
	_, err := s.st.DB().ExecContext(ctx, "DELETE FROM sessions WHERE id_hash = ?", hashID(sessionID))
	return err
}

// Session returns the user of a session ID, or ErrUnauthenticated when it is unknown or expired.
func (s *Service) Session(ctx context.Context, sessionID string) (User, error) {
	if sessionID == "" || len(sessionID) > 128 {
		return User{}, ErrUnauthenticated
	}
	var u User
	var exp int64
	err := s.st.DB().QueryRowContext(ctx,
		`SELECT u.id, u.name, u.role, s.expires_at FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.id_hash = ?`,
		hashID(sessionID)).Scan(&u.ID, &u.Name, &u.Role, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, err
	}
	if exp <= s.now().UnixMilli() {
		_ = s.Logout(ctx, sessionID)
		return User{}, ErrUnauthenticated
	}
	return u, nil
}
