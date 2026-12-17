package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVersionCommandPrintsVersion(t *testing.T) {
	var out bytes.Buffer
	code := run(context.Background(), []string{"version"}, &out)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got := out.String(); got != "dev\n" {
		t.Fatalf("output = %q, want %q", got, "dev\n")
	}
}

func TestUnknownCommandReturnsHint(t *testing.T) {
	var out bytes.Buffer
	code := run(context.Background(), []string{"bogus"}, &out)
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
	msg := out.String()
	if !strings.Contains(msg, `Unknown command "bogus"`) {
		t.Fatalf("message does not name the command: %q", msg)
	}
	for _, name := range []string{"version", "serve", "setup-code", "totp-reset"} {
		if !strings.Contains(msg, name) {
			t.Errorf("message does not list %q: %q", name, msg)
		}
	}
}

func TestNoCommandPrintsUsage(t *testing.T) {
	var out bytes.Buffer
	code := run(context.Background(), nil, &out)
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
	if !strings.Contains(out.String(), "Usage: spng <command>") {
		t.Fatalf("missing usage line: %q", out.String())
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestServeStartsAnswersAndStopsAndSetupCodeIsStable(t *testing.T) {
	addr := freeAddr(t)
	t.Setenv("SPNG_DATA_DIR", t.TempDir())
	t.Setenv("SPNG_SERVER_LISTEN", addr)

	ctx, cancel := context.WithCancel(context.Background())
	var out syncBuffer
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, &out) }()

	deadline := time.Now().Add(10 * time.Second)
	for {
		if status, _ := get(t, "http://"+addr+"/healthz"); status == 200 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("the server did not answer /healthz; output: %s", out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status, body := get(t, "http://"+addr+"/api/v1/status"); status != 200 || !strings.Contains(body, `"setupRequired":true`) {
		t.Errorf("status = %d %s", status, body)
	}

	var first, second bytes.Buffer
	if code := run(context.Background(), []string{"setup-code"}, &first); code != 0 {
		t.Fatalf("setup-code exit %d: %s", code, first.String())
	}
	run(context.Background(), []string{"setup-code"}, &second)
	if !regexp.MustCompile(`^[A-Z2-7]{4}(-[A-Z2-7]{4}){3}\n$`).MatchString(first.String()) || first.String() != second.String() {
		t.Errorf("setup codes: %q and %q", first.String(), second.String())
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code after a clean stop = %d", code)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the server did not stop after its context ended")
	}
}

func TestServeReportsInvalidSettingReadably(t *testing.T) {
	t.Setenv("SPNG_DATA_DIR", t.TempDir())
	t.Setenv("SPNG_CHECK_STEP_SECONDS", "2")
	var out bytes.Buffer
	code := run(context.Background(), []string{"serve"}, &out)
	msg := out.String()
	if code == 0 || !strings.Contains(msg, "SPNG_CHECK_STEP_SECONDS") || !strings.Contains(msg, "between 5 and 3600") {
		t.Errorf("exit %d, message %q", code, msg)
	}
}

func TestServeReportsPortInUseReadably(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	t.Setenv("SPNG_DATA_DIR", t.TempDir())
	t.Setenv("SPNG_SERVER_LISTEN", ln.Addr().String())
	var out bytes.Buffer
	code := run(context.Background(), []string{"serve"}, &out)
	if code == 0 || !strings.Contains(out.String(), "server.listen") || !strings.Contains(out.String(), ln.Addr().String()) {
		t.Errorf("exit %d, message %q", code, out.String())
	}
}

func TestHealthURL(t *testing.T) {
	for listen, want := range map[string]string{
		":8080":          "http://127.0.0.1:8080/healthz",
		"0.0.0.0:9000":   "http://127.0.0.1:9000/healthz",
		"10.1.2.3:8081":  "http://10.1.2.3:8081/healthz",
		"[::]:8080":      "http://127.0.0.1:8080/healthz",
		"[::1]:8082":     "http://[::1]:8082/healthz",
		"not-an-address": "http://127.0.0.1:8080/healthz",
	} {
		if got := healthURL(listen); got != want {
			t.Errorf("healthURL(%q) = %q, want %q", listen, got, want)
		}
	}
}

func TestHealthcheckAgainstRunningAndMissingServer(t *testing.T) {
	addr := freeAddr(t)
	t.Setenv("SPNG_DATA_DIR", t.TempDir())
	t.Setenv("SPNG_SERVER_LISTEN", addr)
	var out bytes.Buffer
	if code := run(context.Background(), []string{"healthcheck", "--timeout", "1s"}, &out); code == 0 || !strings.Contains(out.String(), "does not answer") {
		t.Errorf("no server: exit %d, %q", code, out.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, io.Discard) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		out.Reset()
		if run(context.Background(), []string{"healthcheck", "--timeout", "1s"}, &out) == 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("the healthcheck never succeeded: %s", out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestTOTPResetNamesTheAccountAndRefusesUnknownOnes(t *testing.T) {
	t.Setenv("SPNG_DATA_DIR", t.TempDir())
	var out bytes.Buffer
	if code := run(context.Background(), []string{"totp-reset"}, &out); code != 2 || !strings.Contains(out.String(), "spng totp-reset admin") {
		t.Fatalf("without a name: exit %d, %q", code, out.String())
	}
	out.Reset()
	if code := run(context.Background(), []string{"totp-reset", "nobody"}, &out); code == 0 || !strings.Contains(out.String(), "no account") {
		t.Fatalf("unknown account: exit %d, %q", code, out.String())
	}
}
