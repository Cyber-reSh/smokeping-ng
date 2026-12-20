package auth

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

func TestParallelWrongPasswordsLockTheAccountAtTheLimit(t *testing.T) {
	for _, max := range []int{3, 7} {
		f := newFixture(t, map[string]string{"auth.max_failed_logins": itoa(max), "auth.max_concurrent_logins": "8"})
		f.setup(t)
		ctx := context.Background()
		var wg sync.WaitGroup
		for i := 0; i < max; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = f.svc.Login(ctx, "admin", "wrong password!!")
			}()
		}
		wg.Wait()
		if _, err := f.svc.Login(ctx, "admin", goodPassword); !errors.Is(err, ErrLocked) {
			t.Errorf("max=%d: after %d parallel failures err = %v, want ErrLocked", max, max, err)
		}
	}
}

func TestLoginsCheckOnlyAsManyPasswordsAtOnceAsTheSettingAllows(t *testing.T) {
	for _, limit := range []int{1, 3} {
		f := newFixture(t, map[string]string{"auth.max_concurrent_logins": itoa(limit), "auth.max_failed_logins": "100"})
		f.setup(t)
		var now, most atomic.Int32
		release := make(chan struct{})
		orig := verify
		verify = func(password, encoded string) bool {
			n := now.Add(1)
			for {
				m := most.Load()
				if n <= m || most.CompareAndSwap(m, n) {
					break
				}
			}
			<-release // every check stays in until the test has seen the limit reached
			now.Add(-1)
			return orig(password, encoded)
		}
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = f.svc.Login(context.Background(), "admin", "wrong password!!")
			}()
		}
		for deadline := time.Now().Add(30 * time.Second); now.Load() < int32(limit) && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond) // room for a check above the limit to slip in
		close(release)
		wg.Wait()
		verify = orig
		if got := most.Load(); got != int32(limit) {
			t.Errorf("limit %d: %d passwords were checked at the same time", limit, got)
		}
	}
}

func TestAWaitingLoginEndsWithItsRequest(t *testing.T) {
	f := newFixture(t, map[string]string{"auth.max_concurrent_logins": "1"})
	f.setup(t)
	release, err := f.svc.hashSlot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := f.svc.Login(ctx, "admin", goodPassword); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the end of the request while every slot is busy", err)
	}
}

func TestAnAddressIsRefusedAfterTooManyFailures(t *testing.T) {
	for _, tc := range []struct{ max, minutes int }{{3, 5}, {6, 20}} {
		f := newFixture(t, map[string]string{"auth.max_failures_per_address": itoa(tc.max), "auth.address_window_minutes": itoa(tc.minutes)})
		a, b := netip.MustParseAddr("198.51.100.7"), netip.MustParseAddr("198.51.100.8")
		for i := 0; i < tc.max; i++ {
			if err := f.svc.CheckAddress(a); err != nil {
				t.Fatalf("attempt %d refused early: %v", i+1, err)
			}
			f.svc.RecordFailure(a)
		}
		err := f.svc.CheckAddress(a)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != "too_many_attempts" || !strings.Contains(err.Error(), itoa(tc.minutes)) {
			t.Fatalf("max=%d: err = %v, want too_many_attempts naming %d minutes", tc.max, err, tc.minutes)
		}
		if err := f.svc.CheckAddress(b); err != nil {
			t.Errorf("another address must stay allowed: %v", err)
		}
		f.now = f.now.Add(time.Duration(tc.minutes)*time.Minute + time.Second)
		if err := f.svc.CheckAddress(a); err != nil {
			t.Errorf("after the window the address must be allowed again: %v", err)
		}
	}
}

func TestIPv6AddressesCountByTheirPrefix(t *testing.T) {
	for _, tc := range []struct {
		bits    int
		sibling string
		shared  bool
	}{{64, "2001:db8:1:1::99", true}, {64, "2001:db8:1:2::1", false}, {128, "2001:db8:1:1::99", false}} {
		f := newFixture(t, map[string]string{"auth.max_failures_per_address": "2", "auth.address_ipv6_prefix": itoa(tc.bits)})
		f.svc.RecordFailure(netip.MustParseAddr("2001:db8:1:1::1"))
		f.svc.RecordFailure(netip.MustParseAddr("2001:db8:1:1::2"))
		err := f.svc.CheckAddress(netip.MustParseAddr(tc.sibling))
		if (err != nil) != tc.shared {
			t.Errorf("/%d, %s: err = %v, want refused=%v", tc.bits, tc.sibling, err, tc.shared)
		}
	}
}
