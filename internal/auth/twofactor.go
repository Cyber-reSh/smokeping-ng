package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/secret"
)

// Errors of two-step sign-in that callers compare with errors.Is.
var (
	ErrCodeRequired = apperr.New("totp_required", "This account uses two-step sign-in, so a code is needed as well.",
		"Type the code your authenticator app shows for Smokeping-ng. Without the app, type one of your recovery codes.")
	ErrInvalidCode = apperr.New("invalid_totp", "The code is wrong or no longer valid.",
		"Type the code the app shows right now, or an unused recovery code. If app codes keep failing, set the clock of the phone to automatic time.")
	ErrCodeUsed = apperr.New("totp_used", "This code was already used.",
		"Wait until the app shows the next code and type that one.")
	ErrWrongPassword = apperr.New("wrong_password", "The password is wrong.",
		"Type the password you sign in with. After auth.max_failed_logins wrong tries the account is locked for a while.")
	ErrTwoFactorOn = apperr.New("totp_already_on", "Two-step sign-in is already on for this account.",
		"To move to another app, turn two-step sign-in off and set it up again.")
	ErrTwoFactorOff = apperr.New("totp_off", "Two-step sign-in is off for this account.",
		"Set up an authenticator app first.")
	ErrNoEnrollment = apperr.New("totp_no_setup", "No authenticator app is waiting to be confirmed.",
		"Start the setup again; it shows a new QR code.")
	ErrEnrollmentExpired = apperr.New("totp_setup_expired", "The setup of the authenticator app has expired.",
		"Start the setup again and type the first code within the time of the setting auth.totp_setup_minutes.")
	ErrTwoFactorUnavailable = apperr.New("totp_unavailable",
		"Two-step sign-in cannot be used, because the key file for sealed values is not loaded.",
		"Check the setting security.key_file and the server log, then restart Smokeping-ng.")
	ErrUnknownUser = apperr.New("unknown_user", "There is no account with this user name.", "Check the spelling of the user name.")
)

// isCodeFailure reports whether err is a wrong or reused code, which counts like a wrong password.
func isCodeFailure(err error) bool {
	return errors.Is(err, ErrInvalidCode) || errors.Is(err, ErrCodeUsed)
}

// IsSignInFailure reports whether err is a wrong password or code, which also counts toward the limit per address.
func IsSignInFailure(err error) bool {
	return errors.Is(err, ErrInvalidCredentials) || errors.Is(err, ErrWrongPassword) || isCodeFailure(err)
}

// TwoFactor is the state of two-step sign-in of one account.
type TwoFactor struct {
	Enabled           bool   `json:"enabled"`
	Algorithm         string `json:"algorithm,omitempty"`
	Digits            int    `json:"digits,omitempty"`
	Period            int    `json:"period,omitempty"`
	RecoveryCodesLeft int    `json:"recoveryCodesLeft"`
}

// Enrollment is a new authenticator app that waits for its first code.
type Enrollment struct {
	Secret    string    `json:"secret"`
	URI       string    `json:"uri"`
	Algorithm string    `json:"algorithm"`
	Digits    int       `json:"digits"`
	Period    int       `json:"period"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (s *Service) cipher() (*secret.Cipher, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sealer == nil {
		return nil, ErrTwoFactorUnavailable
	}
	return s.sealer, nil
}

func (s *Service) sealKey(k otpKey) (string, error) {
	c, err := s.cipher()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(k)
	if err != nil {
		return "", err
	}
	return c.Seal(string(raw))
}

func (s *Service) openKey(sealed string) (otpKey, error) {
	c, err := s.cipher()
	if err != nil {
		return otpKey{}, err
	}
	plain, err := c.Open(sealed)
	if err != nil {
		return otpKey{}, apperr.New("totp_key_unreadable",
			"The key of the authenticator app could not be read: "+err.Error()+".",
			"Restore the key file (security.key_file) from the backup that belongs to the database. Otherwise the operator can turn two-step sign-in off with: spng totp-reset <user name>")
	}
	var k otpKey
	if err := json.Unmarshal([]byte(plain), &k); err != nil || k.Digits == 0 || k.Period == 0 {
		return otpKey{}, apperr.New("totp_key_unreadable", "The stored key of the authenticator app is damaged.",
			"The operator can turn two-step sign-in off with: spng totp-reset <user name>, and the account can set it up again.")
	}
	return k, nil
}

// checkSecondFactor accepts a code of the app that was not used before, or an unused recovery code, which is used
// up by it.
func (s *Service) checkSecondFactor(ctx context.Context, userID int64, sealed, code string, now time.Time) error {
	db := s.st.DB()
	if clean, digits := otpShape(code); digits {
		k, err := s.openKey(sealed)
		if err != nil {
			return err
		}
		step, ok := k.match(clean, now, s.values().Int("auth.totp_drift_steps"))
		if !ok {
			return ErrInvalidCode
		}
		// Only a step newer than the last one counts, so a code that was seen once cannot be used again.
		res, err := db.ExecContext(ctx, "UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?", step, userID, step)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrCodeUsed
		}
		return nil
	}
	res, err := db.ExecContext(ctx, "UPDATE recovery_codes SET used_at = ? WHERE user_id = ? AND code_hash = ? AND used_at = 0",
		now.UnixMilli(), userID, hashID(normalizeCode(code)))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrInvalidCode
	}
	return nil
}

// reauthenticate checks the password and, when two-step sign-in is on, the code of a signed-in user before a change
// of the sign-in itself. Failures count like failed sign-ins.
func (s *Service) reauthenticate(ctx context.Context, userID int64, password, code string) (account, error) {
	release, err := s.hashSlot(ctx)
	if err != nil {
		return account{}, err
	}
	defer release()
	a, err := s.loadAccount(ctx, "id = ?", userID)
	if errors.Is(err, sql.ErrNoRows) {
		return account{}, ErrUnauthenticated
	}
	if err != nil {
		return account{}, err
	}
	if err := s.authenticate(ctx, a, password, code, s.now()); err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			return account{}, ErrWrongPassword
		}
		return account{}, err
	}
	return a, nil
}

// TwoFactorState returns whether two-step sign-in is on for the account and how many recovery codes are left.
func (s *Service) TwoFactorState(ctx context.Context, userID int64) (TwoFactor, error) {
	var sealed string
	if err := s.st.DB().QueryRowContext(ctx, "SELECT totp_key FROM users WHERE id = ?", userID).Scan(&sealed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TwoFactor{}, ErrUnauthenticated
		}
		return TwoFactor{}, err
	}
	if sealed == "" {
		return TwoFactor{}, nil
	}
	k, err := s.openKey(sealed)
	if err != nil {
		return TwoFactor{}, err
	}
	out := TwoFactor{Enabled: true, Algorithm: k.Algorithm, Digits: k.Digits, Period: k.Period}
	err = s.st.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM recovery_codes WHERE user_id = ? AND used_at = 0", userID).Scan(&out.RecoveryCodesLeft)
	return out, err
}

// BeginTwoFactor creates the key of a new authenticator app after the password was confirmed. The app becomes
// active once EnableTwoFactor gets its first code, within auth.totp_setup_minutes.
func (s *Service) BeginTwoFactor(ctx context.Context, userID int64, password string) (Enrollment, error) {
	if _, err := s.cipher(); err != nil {
		return Enrollment{}, err
	}
	if err := s.requireTwoFactor(ctx, userID); err == nil {
		return Enrollment{}, ErrTwoFactorOn
	} else if !errors.Is(err, ErrTwoFactorOff) {
		return Enrollment{}, err
	}
	a, err := s.reauthenticate(ctx, userID, password, "")
	if errors.Is(err, ErrCodeRequired) { // turned on by a parallel request
		return Enrollment{}, ErrTwoFactorOn
	}
	if err != nil {
		return Enrollment{}, err
	}
	v := s.values()
	k, err := newOTPKey(v.String("auth.totp_algorithm"), v.Int("auth.totp_digits"), v.Int("auth.totp_period_seconds"))
	if err != nil {
		return Enrollment{}, err
	}
	sealed, err := s.sealKey(k)
	if err != nil {
		return Enrollment{}, err
	}
	until := s.now().Add(v.Duration("auth.totp_setup_minutes"))
	if _, err := s.st.DB().ExecContext(ctx, "UPDATE users SET totp_pending = ?, totp_pending_until = ? WHERE id = ?", sealed, until.UnixMilli(), userID); err != nil {
		return Enrollment{}, err
	}
	return Enrollment{Secret: k.Secret, URI: k.uri(v.String("auth.totp_issuer"), a.Name), Algorithm: k.Algorithm, Digits: k.Digits, Period: k.Period, ExpiresAt: until}, nil
}

// EnableTwoFactor turns two-step sign-in on when code fits the waiting app, and returns the new recovery codes. Other
// sessions of the account end, so that only sign-ins with the code remain; keepSessionID stays signed in.
func (s *Service) EnableTwoFactor(ctx context.Context, userID int64, code, keepSessionID string) ([]string, error) {
	db := s.st.DB()
	var active, pending string
	var until int64
	if err := db.QueryRowContext(ctx, "SELECT totp_key, totp_pending, totp_pending_until FROM users WHERE id = ?", userID).Scan(&active, &pending, &until); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUnauthenticated
		}
		return nil, err
	}
	now := s.now()
	switch {
	case active != "":
		return nil, ErrTwoFactorOn
	case pending == "":
		return nil, ErrNoEnrollment
	case until <= now.UnixMilli():
		return nil, ErrEnrollmentExpired
	}
	k, err := s.openKey(pending)
	if err != nil {
		return nil, err
	}
	clean, digits := otpShape(code)
	if !digits {
		return nil, ErrInvalidCode
	}
	step, ok := k.match(clean, now, s.values().Int("auth.totp_drift_steps"))
	if !ok {
		return nil, ErrInvalidCode
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE users SET totp_key = totp_pending, totp_pending = '', totp_pending_until = 0, totp_last_step = ? WHERE id = ? AND totp_key = '' AND totp_pending = ?",
		step, userID, pending)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, ErrNoEnrollment // a parallel request finished or replaced the setup
	}
	codes, err := s.replaceRecoveryCodes(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND id_hash <> ?", userID, hashID(keepSessionID)); err != nil {
		return nil, err
	}
	return codes, tx.Commit()
}

// DisableTwoFactor turns two-step sign-in off after the password and a code were confirmed.
func (s *Service) DisableTwoFactor(ctx context.Context, userID int64, password, code string) error {
	if err := s.requireTwoFactor(ctx, userID); err != nil {
		return err
	}
	if _, err := s.reauthenticate(ctx, userID, password, code); err != nil {
		return err
	}
	return s.clearTwoFactor(ctx, userID)
}

// NewRecoveryCodes replaces the recovery codes after the password and a code were confirmed.
func (s *Service) NewRecoveryCodes(ctx context.Context, userID int64, password, code string) ([]string, error) {
	if err := s.requireTwoFactor(ctx, userID); err != nil {
		return nil, err
	}
	if _, err := s.reauthenticate(ctx, userID, password, code); err != nil {
		return nil, err
	}
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	codes, err := s.replaceRecoveryCodes(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	return codes, tx.Commit()
}

// ResetTwoFactor turns two-step sign-in off without any check. It is meant for the operator on the server, when
// the app and the recovery codes are lost.
func (s *Service) ResetTwoFactor(ctx context.Context, username string) error {
	var id int64
	err := s.st.DB().QueryRowContext(ctx, "SELECT id FROM users WHERE name = ?", username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUnknownUser
	}
	if err != nil {
		return err
	}
	return s.clearTwoFactor(ctx, id)
}

func (s *Service) requireTwoFactor(ctx context.Context, userID int64) error {
	var sealed string
	if err := s.st.DB().QueryRowContext(ctx, "SELECT totp_key FROM users WHERE id = ?", userID).Scan(&sealed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnauthenticated
		}
		return err
	}
	if sealed == "" {
		return ErrTwoFactorOff
	}
	return nil
}

func (s *Service) clearTwoFactor(ctx context.Context, userID int64) error {
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE users SET totp_key = '', totp_pending = '', totp_pending_until = 0, totp_last_step = 0 WHERE id = ?", userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM recovery_codes WHERE user_id = ?", userID); err != nil {
		return err
	}
	return tx.Commit()
}

// replaceRecoveryCodes stores auth.totp_recovery_codes new codes in place of the old ones and returns them. Only
// their hashes are kept, so this is the one moment they can be shown.
func (s *Service) replaceRecoveryCodes(ctx context.Context, tx *sql.Tx, userID int64) ([]string, error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM recovery_codes WHERE user_id = ?", userID); err != nil {
		return nil, err
	}
	n := s.values().Int("auth.totp_recovery_codes")
	codes := make([]string, 0, n)
	for len(codes) < n {
		c, err := newSetupCode() // 16 random base32 characters, 80 bits
		if err != nil {
			return nil, err
		}
		res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO recovery_codes (user_id, code_hash) VALUES (?, ?)", userID, hashID(normalizeCode(c)))
		if err != nil {
			return nil, err
		}
		if added, err := res.RowsAffected(); err != nil {
			return nil, err
		} else if added == 1 {
			codes = append(codes, c)
		}
	}
	return codes, nil
}
