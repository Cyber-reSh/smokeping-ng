package auth

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

const goodPassword = "correct horse battery"

type fixture struct {
	svc *Service
	st  *store.Store
	now time.Time
}

func newFixture(t *testing.T, kv map[string]string) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	vals, err := config.Load("", func(string) string { return "" }, kv)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{st: st, now: time.Unix(1_700_000_000, 0).UTC()}
	f.svc = New(st, vals, func() time.Time { return f.now })
	return f
}

func (f *fixture) setup(t *testing.T) Session {
	t.Helper()
	code, err := f.svc.SetupCode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sess, err := f.svc.CreateFirstAdmin(context.Background(), code, "admin", goodPassword)
	if err != nil {
		t.Fatalf("CreateFirstAdmin: %v", err)
	}
	return sess
}

func TestNeedsSetupUntilFirstAdmin(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	if need, err := f.svc.NeedsSetup(ctx); err != nil || !need {
		t.Fatalf("NeedsSetup = %v, %v; want true", need, err)
	}
	f.setup(t)
	if need, _ := f.svc.NeedsSetup(ctx); need {
		t.Fatal("NeedsSetup must be false once an administrator exists")
	}
}

func TestSetupCodeIsStableUntilUsedAndHasReadableShape(t *testing.T) {
	f := newFixture(t, nil)
	a, err := f.svc.SetupCode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := f.svc.SetupCode(context.Background())
	if a != b {
		t.Errorf("the code must stay the same until it is used: %q vs %q", a, b)
	}
	if len(strings.ReplaceAll(a, "-", "")) < 16 || strings.Count(a, "-") != 3 {
		t.Errorf("code %q should be 16 characters in four groups", a)
	}
}

func TestSetupRequiresCorrectCode(t *testing.T) {
	f := newFixture(t, nil)
	if _, err := f.svc.SetupCode(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.CreateFirstAdmin(context.Background(), "WRONG-CODE-0000-0000", "admin", goodPassword)
	if !errors.Is(err, ErrBadSetupCode) {
		t.Fatalf("err = %v, want ErrBadSetupCode", err)
	}
	if !strings.Contains(err.Error(), "spng setup-code") {
		t.Errorf("the message must say where to find the code: %v", err)
	}
	if need, _ := f.svc.NeedsSetup(context.Background()); !need {
		t.Error("a wrong code must not create an administrator")
	}
}

func TestSetupCodeIsCaseAndDashInsensitive(t *testing.T) {
	f := newFixture(t, nil)
	code, _ := f.svc.SetupCode(context.Background())
	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	if _, err := f.svc.CreateFirstAdmin(context.Background(), typed, "admin", goodPassword); err != nil {
		t.Fatalf("a code typed in lower case without dashes must work: %v", err)
	}
}

func TestSetupClosesAfterFirstAdmin(t *testing.T) {
	f := newFixture(t, nil)
	code, _ := f.svc.SetupCode(context.Background())
	f.setup(t)
	if _, err := f.svc.CreateFirstAdmin(context.Background(), code, "second", goodPassword); !errors.Is(err, ErrSetupClosed) {
		t.Errorf("second setup: err = %v, want ErrSetupClosed", err)
	}
	if _, err := f.svc.SetupCode(context.Background()); !errors.Is(err, ErrSetupClosed) {
		t.Errorf("SetupCode after setup: err = %v, want ErrSetupClosed", err)
	}
	var n int
	_ = f.st.DB().QueryRow("SELECT COUNT(*) FROM meta WHERE key = 'setup_code'").Scan(&n)
	if n != 0 {
		t.Error("the setup code must be deleted once it was used")
	}
}

func TestPasswordMinLengthFollowsSetting(t *testing.T) {
	for _, tc := range []struct {
		min      string
		password string
		ok       bool
	}{
		{"12", "elevenchars", false}, // 11 characters
		{"12", "twelve chars", true},
		{"8", "eightchr", true},
		{"20", "twelve chars", false},
	} {
		f := newFixture(t, map[string]string{"auth.password_min_length": tc.min})
		code, _ := f.svc.SetupCode(context.Background())
		_, err := f.svc.CreateFirstAdmin(context.Background(), code, "admin", tc.password)
		if (err == nil) != tc.ok {
			t.Errorf("min=%s password=%q: err = %v, want ok=%v", tc.min, tc.password, err, tc.ok)
		}
		if err != nil && !strings.Contains(err.Error(), tc.min) {
			t.Errorf("the message must name the minimum %s: %v", tc.min, err)
		}
	}
}

func TestPasswordEqualToUsernameIsRejected(t *testing.T) {
	f := newFixture(t, nil)
	code, _ := f.svc.SetupCode(context.Background())
	if _, err := f.svc.CreateFirstAdmin(context.Background(), code, "administrator", "Administrator"); err == nil {
		t.Fatal("a password equal to the user name must be rejected")
	}
}

func TestUsernameRules(t *testing.T) {
	f := newFixture(t, nil)
	code, _ := f.svc.SetupCode(context.Background())
	for _, name := range []string{"", "ab", "  ", strings.Repeat("x", 65), "bad\nname"} {
		if _, err := f.svc.CreateFirstAdmin(context.Background(), code, name, goodPassword); err == nil {
			t.Errorf("user name %q must be rejected", name)
		}
	}
}

func TestPasswordIsStoredAsArgon2idHash(t *testing.T) {
	f := newFixture(t, nil)
	f.setup(t)
	var hash string
	if err := f.st.DB().QueryRow("SELECT password_hash FROM users WHERE name = 'admin'").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, goodPassword) {
		t.Errorf("stored hash looks wrong: %q", hash)
	}
}

func TestFirstAdminIsLoggedIn(t *testing.T) {
	f := newFixture(t, nil)
	sess := f.setup(t)
	u, err := f.svc.Session(context.Background(), sess.ID)
	if err != nil || u.Name != "admin" || u.Role != "admin" {
		t.Fatalf("Session = %+v, %v", u, err)
	}
}

func TestLoginSuccessAndGenericFailure(t *testing.T) {
	f := newFixture(t, nil)
	f.setup(t)
	ctx := context.Background()
	if _, err := f.svc.Login(ctx, "ADMIN", goodPassword); err != nil {
		t.Fatalf("login (user name is case-insensitive): %v", err)
	}
	_, errWrong := f.svc.Login(ctx, "admin", "wrong password!!")
	_, errUnknown := f.svc.Login(ctx, "nobody", "wrong password!!")
	if !errors.Is(errWrong, ErrInvalidCredentials) || !errors.Is(errUnknown, ErrInvalidCredentials) {
		t.Fatalf("errors: %v / %v", errWrong, errUnknown)
	}
	if errWrong.Error() != errUnknown.Error() {
		t.Errorf("the message must not reveal whether the user exists:\n%q\n%q", errWrong, errUnknown)
	}
}

func TestLoginLocksAfterMaxFailuresAndUnlocksLater(t *testing.T) {
	for _, tc := range []struct {
		max, minutes int
	}{{3, 7}, {2, 1}} {
		f := newFixture(t, map[string]string{
			"auth.max_failed_logins": itoa(tc.max),
			"auth.lockout_minutes":   itoa(tc.minutes),
		})
		f.setup(t)
		ctx := context.Background()
		for i := 0; i < tc.max; i++ {
			_, err := f.svc.Login(ctx, "admin", "wrong password!!")
			if !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("attempt %d: err = %v", i+1, err)
			}
		}
		_, err := f.svc.Login(ctx, "admin", goodPassword)
		if !errors.Is(err, ErrLocked) {
			t.Fatalf("max=%d: err = %v, want ErrLocked even for the right password", tc.max, err)
		}
		if !strings.Contains(err.Error(), itoa(tc.minutes)) {
			t.Errorf("the message must name the remaining minutes (%d): %v", tc.minutes, err)
		}
		f.now = f.now.Add(time.Duration(tc.minutes)*time.Minute + time.Second)
		if _, err := f.svc.Login(ctx, "admin", goodPassword); err != nil {
			t.Errorf("after the lockout the login must work: %v", err)
		}
	}
}

func TestSuccessfulLoginResetsFailureCounter(t *testing.T) {
	f := newFixture(t, map[string]string{"auth.max_failed_logins": "3"})
	f.setup(t)
	ctx := context.Background()
	for round := 0; round < 3; round++ {
		_, _ = f.svc.Login(ctx, "admin", "wrong password!!")
		_, _ = f.svc.Login(ctx, "admin", "wrong password!!")
		if _, err := f.svc.Login(ctx, "admin", goodPassword); err != nil {
			t.Fatalf("round %d: failures with a success in between must not lock: %v", round, err)
		}
	}
}

func TestSessionExpiresAfterTTLSetting(t *testing.T) {
	for _, hours := range []int{2, 12} {
		f := newFixture(t, map[string]string{"auth.session_ttl_hours": itoa(hours)})
		sess := f.setup(t)
		ctx := context.Background()
		f.now = f.now.Add(time.Duration(hours)*time.Hour - time.Minute)
		if _, err := f.svc.Session(ctx, sess.ID); err != nil {
			t.Errorf("ttl=%dh: a minute before the end the session must work: %v", hours, err)
		}
		f.now = f.now.Add(2 * time.Minute)
		if _, err := f.svc.Session(ctx, sess.ID); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("ttl=%dh: after the end err = %v, want ErrUnauthenticated", hours, err)
		}
	}
}

func TestLogoutEndsSessionAndIDIsNotStoredInPlain(t *testing.T) {
	f := newFixture(t, nil)
	sess := f.setup(t)
	var n int
	_ = f.st.DB().QueryRow("SELECT COUNT(*) FROM sessions WHERE id_hash = ?", sess.ID).Scan(&n)
	if n != 0 {
		t.Error("the session ID must be stored hashed")
	}
	if err := f.svc.Logout(context.Background(), sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Session(context.Background(), sess.ID); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("err = %v, want ErrUnauthenticated", err)
	}
}

func TestUnknownSessionIDIsUnauthenticated(t *testing.T) {
	f := newFixture(t, nil)
	for _, id := range []string{"", "nonsense", strings.Repeat("A", 100)} {
		if _, err := f.svc.Session(context.Background(), id); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("id %q: err = %v", id, err)
		}
	}
}

func TestUnauthenticatedMessageSaysWhatToDo(t *testing.T) {
	if !strings.Contains(ErrUnauthenticated.Error(), "sign in") {
		t.Errorf("message = %q", ErrUnauthenticated.Error())
	}
}
