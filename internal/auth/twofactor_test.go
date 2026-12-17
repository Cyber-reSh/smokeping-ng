package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/secret"
)

func withSealer(t *testing.T, f *fixture) *fixture {
	t.Helper()
	c, err := secret.NewCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	f.svc.SetSealer(c)
	return f
}

// codeFor returns the app code of the enrollment at the fixture's clock, shifted by steps.
func (f *fixture) codeFor(t *testing.T, e Enrollment, steps int64) string {
	t.Helper()
	k := otpKey{Secret: e.Secret, Algorithm: e.Algorithm, Digits: e.Digits, Period: e.Period}
	c, err := k.codeAt(k.step(f.now) + steps)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// wrongCode returns a code of the right length that no step within a drift of 3 accepts.
func (f *fixture) wrongCode(t *testing.T, e Enrollment) string {
	t.Helper()
	for _, c := range []string{"00000000", "11111111", "22222222"} {
		c = c[:e.Digits]
		hit := false
		for d := int64(-3); d <= 3; d++ {
			hit = hit || f.codeFor(t, e, d) == c
		}
		if !hit {
			return c
		}
	}
	t.Fatal("no wrong code found")
	return ""
}

func loadValues(kv map[string]string) (config.Values, error) {
	return config.Load("", func(string) string { return "" }, kv)
}

// enable sets up and confirms an app for the administrator and returns the enrollment, the recovery codes and the
// session that turned it on.
func (f *fixture) enable(t *testing.T) (Enrollment, []string, Session) {
	t.Helper()
	sess := f.setup(t)
	ctx := context.Background()
	e, err := f.svc.BeginTwoFactor(ctx, sess.User.ID, goodPassword)
	if err != nil {
		t.Fatalf("BeginTwoFactor: %v", err)
	}
	codes, err := f.svc.EnableTwoFactor(ctx, sess.User.ID, f.codeFor(t, e, 0), sess.ID)
	if err != nil {
		t.Fatalf("EnableTwoFactor: %v", err)
	}
	f.now = f.now.Add(time.Duration(e.Period) * time.Second) // the confirming code is used up
	return e, codes, sess
}

func TestTwoFactorTurnsOnWithTheFirstCode(t *testing.T) {
	f := withSealer(t, newFixture(t, nil))
	e, codes, sess := f.enable(t)
	if e.Algorithm != "SHA1" || e.Digits != 6 || e.Period != 30 || !strings.HasPrefix(e.URI, "otpauth://totp/Smokeping-ng:admin?") {
		t.Errorf("enrollment with the defaults = %+v", e)
	}
	if len(codes) != 10 {
		t.Errorf("got %d recovery codes, want the default 10", len(codes))
	}
	st, err := f.svc.TwoFactorState(context.Background(), sess.User.ID)
	if err != nil || !st.Enabled || st.RecoveryCodesLeft != 10 {
		t.Fatalf("state = %+v, %v", st, err)
	}
	var stored string
	_ = f.st.DB().QueryRow("SELECT totp_key FROM users WHERE id = ?", sess.User.ID).Scan(&stored)
	if stored == "" || strings.Contains(stored, e.Secret) {
		t.Error("the key must be stored sealed")
	}
	var hashes string
	_ = f.st.DB().QueryRow("SELECT group_concat(code_hash) FROM recovery_codes").Scan(&hashes)
	if strings.Contains(hashes, codes[0]) || strings.Contains(hashes, normalizeCode(codes[0])) {
		t.Error("recovery codes must be stored hashed")
	}
}

func TestSignInWithTwoFactorNeedsAFreshCode(t *testing.T) {
	f := withSealer(t, newFixture(t, nil))
	e, _, _ := f.enable(t)
	ctx := context.Background()
	if _, err := f.svc.SignIn(ctx, "admin", goodPassword, ""); !errors.Is(err, ErrCodeRequired) {
		t.Fatalf("without code: %v, want ErrCodeRequired", err)
	}
	if _, err := f.svc.SignIn(ctx, "admin", "wrong password!", f.codeFor(t, e, 0)); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password with a right code: %v", err)
	}
	if _, err := f.svc.SignIn(ctx, "admin", goodPassword, f.wrongCode(t, e)); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("wrong code: %v, want ErrInvalidCode", err)
	}
	code := f.codeFor(t, e, 0)
	sess, err := f.svc.SignIn(ctx, "admin", goodPassword, code[:3]+" "+code[3:])
	if err != nil || sess.ID == "" {
		t.Fatalf("right code with a space: %v", err)
	}
	if _, err := f.svc.SignIn(ctx, "admin", goodPassword, code); !errors.Is(err, ErrCodeUsed) {
		t.Fatalf("the same code again: %v, want ErrCodeUsed", err)
	}
}

func TestWrongCodesLockTheAccountAndAPasswordAloneDoesNotClearTheCount(t *testing.T) {
	f := withSealer(t, newFixture(t, map[string]string{"auth.max_failed_logins": "3", "auth.lockout_minutes": "7"}))
	e, _, _ := f.enable(t)
	ctx := context.Background()
	wrong := f.wrongCode(t, e)
	for i := range 3 {
		_, err := f.svc.SignIn(ctx, "admin", goodPassword, wrong)
		if !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		// The right password without a code in between must not reset the count of wrong codes.
		if _, err := f.svc.SignIn(ctx, "admin", goodPassword, ""); i < 2 && !errors.Is(err, ErrCodeRequired) {
			t.Fatalf("after attempt %d: %v", i+1, err)
		}
	}
	_, err := f.svc.SignIn(ctx, "admin", goodPassword, f.codeFor(t, e, 0))
	if !errors.Is(err, ErrLocked) || !strings.Contains(err.Error(), "7 minute") {
		t.Fatalf("after 3 wrong codes even the right code must be refused for 7 minutes: %v", err)
	}
	f.now = f.now.Add(7 * time.Minute)
	if _, err := f.svc.SignIn(ctx, "admin", goodPassword, f.codeFor(t, e, 0)); err != nil {
		t.Fatalf("after the lock: %v", err)
	}
}

func TestDriftSettingDecidesWhichOlderCodesCount(t *testing.T) {
	for _, tc := range []struct {
		drift string
		steps int64
		ok    bool
	}{{"0", -1, false}, {"1", -1, true}, {"1", -2, false}, {"3", -3, true}, {"3", 3, true}} {
		f := withSealer(t, newFixture(t, map[string]string{"auth.totp_drift_steps": tc.drift}))
		e, _, _ := f.enable(t)
		f.now = f.now.Add(10 * time.Duration(e.Period) * time.Second) // well past the step that confirmed the app
		_, err := f.svc.SignIn(context.Background(), "admin", goodPassword, f.codeFor(t, e, tc.steps))
		if tc.ok && err != nil {
			t.Errorf("drift %s, code %d steps away: %v, want success", tc.drift, tc.steps, err)
		}
		if !tc.ok && !isCodeFailure(err) {
			t.Errorf("drift %s, code %d steps away: %v, want refused", tc.drift, tc.steps, err)
		}
	}
}

func TestOtherParametersApplyToNewApps(t *testing.T) {
	f := withSealer(t, newFixture(t, map[string]string{
		"auth.totp_algorithm": "SHA512", "auth.totp_digits": "8", "auth.totp_period_seconds": "60",
		"auth.totp_issuer": "Spng Office", "auth.totp_recovery_codes": "3",
	}))
	e, codes, sess := f.enable(t)
	if e.Algorithm != "SHA512" || e.Digits != 8 || e.Period != 60 || len(codes) != 3 {
		t.Fatalf("enrollment %+v with %d codes", e, len(codes))
	}
	if !strings.Contains(e.URI, "Spng%20Office:admin") || !strings.Contains(e.URI, "digits=8") {
		t.Errorf("uri = %q", e.URI)
	}
	// A later change of the settings keeps the app working with the parameters it was set up with.
	vals, _ := loadValues(map[string]string{"auth.totp_digits": "6", "auth.totp_period_seconds": "30"})
	f.svc.SetValues(vals)
	if _, err := f.svc.SignIn(context.Background(), "admin", goodPassword, f.codeFor(t, e, 0)); err != nil {
		t.Fatalf("8-digit code after the setting changed: %v", err)
	}
	st, _ := f.svc.TwoFactorState(context.Background(), sess.User.ID)
	if st.Digits != 8 || st.Period != 60 {
		t.Errorf("state = %+v", st)
	}
}

func TestRecoveryCodesWorkOnceEach(t *testing.T) {
	f := withSealer(t, newFixture(t, map[string]string{"auth.totp_recovery_codes": "2"}))
	_, codes, sess := f.enable(t)
	ctx := context.Background()
	if _, err := f.svc.SignIn(ctx, "admin", goodPassword, strings.ToLower(codes[0])); err != nil {
		t.Fatalf("recovery code in small letters: %v", err)
	}
	if _, err := f.svc.SignIn(ctx, "admin", goodPassword, codes[0]); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("used recovery code: %v", err)
	}
	if st, _ := f.svc.TwoFactorState(ctx, sess.User.ID); st.RecoveryCodesLeft != 1 {
		t.Errorf("left = %d, want 1", st.RecoveryCodesLeft)
	}
}

func TestNewRecoveryCodesReplaceTheOldOnes(t *testing.T) {
	f := withSealer(t, newFixture(t, nil))
	e, old, sess := f.enable(t)
	ctx := context.Background()
	if _, err := f.svc.NewRecoveryCodes(ctx, sess.User.ID, goodPassword, ""); !errors.Is(err, ErrCodeRequired) {
		t.Fatalf("without a code: %v", err)
	}
	fresh, err := f.svc.NewRecoveryCodes(ctx, sess.User.ID, goodPassword, f.codeFor(t, e, 0))
	if err != nil || len(fresh) != 10 {
		t.Fatalf("new codes: %d, %v", len(fresh), err)
	}
	if _, err := f.svc.SignIn(ctx, "admin", goodPassword, old[1]); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("an old recovery code must stop working: %v", err)
	}
	if _, err := f.svc.SignIn(ctx, "admin", goodPassword, fresh[1]); err != nil {
		t.Errorf("a new recovery code: %v", err)
	}
}

func TestEnableEndsOtherSessionsOnly(t *testing.T) {
	f := withSealer(t, newFixture(t, nil))
	sess := f.setup(t)
	ctx := context.Background()
	other, err := f.svc.Login(ctx, "admin", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := f.svc.BeginTwoFactor(ctx, sess.User.ID, goodPassword)
	if _, err := f.svc.EnableTwoFactor(ctx, sess.User.ID, f.codeFor(t, e, 0), sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Session(ctx, sess.ID); err != nil {
		t.Errorf("the session that turned it on must stay: %v", err)
	}
	if _, err := f.svc.Session(ctx, other.ID); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("other sessions must end: %v", err)
	}
}

func TestSetupNeedsThePasswordAndExpires(t *testing.T) {
	f := withSealer(t, newFixture(t, map[string]string{"auth.totp_setup_minutes": "2"}))
	sess := f.setup(t)
	ctx := context.Background()
	if _, err := f.svc.BeginTwoFactor(ctx, sess.User.ID, "not the password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := f.svc.EnableTwoFactor(ctx, sess.User.ID, "123456", sess.ID); !errors.Is(err, ErrNoEnrollment) {
		t.Fatalf("without setup: %v", err)
	}
	e, err := f.svc.BeginTwoFactor(ctx, sess.User.ID, goodPassword)
	if err != nil || !e.ExpiresAt.Equal(f.now.Add(2*time.Minute)) {
		t.Fatalf("setup: %v, expires %v", err, e.ExpiresAt)
	}
	f.now = f.now.Add(2 * time.Minute)
	if _, err := f.svc.EnableTwoFactor(ctx, sess.User.ID, f.codeFor(t, e, 0), sess.ID); !errors.Is(err, ErrEnrollmentExpired) {
		t.Fatalf("after 2 minutes: %v", err)
	}
	// A pending app does not change the sign-in.
	if _, err := f.svc.SignIn(ctx, "admin", goodPassword, ""); err != nil {
		t.Fatalf("sign-in while an app waits: %v", err)
	}
}

func TestWrongFirstCodeKeepsTwoFactorOff(t *testing.T) {
	f := withSealer(t, newFixture(t, nil))
	sess := f.setup(t)
	ctx := context.Background()
	e, _ := f.svc.BeginTwoFactor(ctx, sess.User.ID, goodPassword)
	wrong := "12345"
	if _, err := f.svc.EnableTwoFactor(ctx, sess.User.ID, wrong, sess.ID); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("wrong first code: %v", err)
	}
	if st, _ := f.svc.TwoFactorState(ctx, sess.User.ID); st.Enabled {
		t.Fatal("two-step sign-in must stay off")
	}
	if _, err := f.svc.EnableTwoFactor(ctx, sess.User.ID, f.codeFor(t, e, 0), sess.ID); err != nil {
		t.Fatalf("right code afterwards: %v", err)
	}
	if _, err := f.svc.BeginTwoFactor(ctx, sess.User.ID, goodPassword); !errors.Is(err, ErrTwoFactorOn) {
		t.Fatalf("second setup while on: %v", err)
	}
}

func TestDisableNeedsPasswordAndCode(t *testing.T) {
	f := withSealer(t, newFixture(t, nil))
	e, codes, sess := f.enable(t)
	ctx := context.Background()
	if err := f.svc.DisableTwoFactor(ctx, sess.User.ID, "not the password", f.codeFor(t, e, 0)); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := f.svc.DisableTwoFactor(ctx, sess.User.ID, goodPassword, "ZZZZ-ZZZZ-ZZZZ-ZZZZ"); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("wrong recovery code: %v", err)
	}
	if err := f.svc.DisableTwoFactor(ctx, sess.User.ID, goodPassword, codes[0]); err != nil {
		t.Fatalf("with a recovery code: %v", err)
	}
	if _, err := f.svc.Login(ctx, "admin", goodPassword); err != nil {
		t.Fatalf("sign-in after turning it off: %v", err)
	}
	var left int
	_ = f.st.DB().QueryRow("SELECT COUNT(*) FROM recovery_codes").Scan(&left)
	if left != 0 {
		t.Errorf("%d recovery codes left after turning it off", left)
	}
	if err := f.svc.DisableTwoFactor(ctx, sess.User.ID, goodPassword, ""); !errors.Is(err, ErrTwoFactorOff) {
		t.Fatalf("turning it off twice: %v", err)
	}
}

func TestOperatorResetTurnsTwoFactorOff(t *testing.T) {
	f := withSealer(t, newFixture(t, nil))
	f.enable(t)
	ctx := context.Background()
	if err := f.svc.ResetTwoFactor(ctx, "nobody"); !errors.Is(err, ErrUnknownUser) {
		t.Fatalf("unknown user: %v", err)
	}
	if err := f.svc.ResetTwoFactor(ctx, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Login(ctx, "admin", goodPassword); err != nil {
		t.Fatalf("sign-in after the reset: %v", err)
	}
}

func TestTwoFactorNeedsTheKeyFile(t *testing.T) {
	f := newFixture(t, nil)
	sess := f.setup(t)
	if _, err := f.svc.BeginTwoFactor(context.Background(), sess.User.ID, goodPassword); !errors.Is(err, ErrTwoFactorUnavailable) {
		t.Fatalf("without key file: %v", err)
	}
}
