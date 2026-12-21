package contain

import (
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/brightcolor/spng/internal/apperr"
)

func TestDoTurnsAPanicIntoAReadableError(t *testing.T) {
	err := Do("a ping round", func() { var b []byte; _ = b[3] })
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "internal_error" {
		t.Fatalf("err = %v, want an internal_error", err)
	}
	if !strings.Contains(err.Error(), "a ping round") || !strings.Contains(err.Error(), "report") {
		t.Errorf("message = %q, want the task and what to do", err)
	}
	if strings.Contains(err.Error(), "goroutine") || strings.Contains(err.Error(), ".go:") {
		t.Errorf("message = %q, must hold no stack trace", err)
	}
}

func TestDoReturnsNilWhenNothingHappened(t *testing.T) {
	ran := false
	if err := Do("work", func() { ran = true }); err != nil || !ran {
		t.Errorf("ran = %v, err = %v", ran, err)
	}
}

func TestCatchEndsTheGoroutineOnly(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer Catch("a lookup")
		panic("bug")
	}()
	<-done
}

func TestTheSameCrashIsLoggedWithItsStackOnce(t *testing.T) {
	mu.Lock()
	clear(reported)
	mu.Unlock()
	var out strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	for range 3 {
		if Do("the check 4711", func() { panic("the same bug") }) == nil {
			t.Fatal("every crash must be reported to the caller")
		}
	}
	_ = Do("the check 4711", func() { panic("another bug") })
	if n := strings.Count(out.String(), "stack="); n != 2 {
		t.Errorf("%d stack traces in the log, want one per bug", n)
	}
}
