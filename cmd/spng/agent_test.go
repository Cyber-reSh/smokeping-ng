package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/probe"
)

// fakeAgentServer answers the jobs of an agent: 200 for the token spng_good, 401 for every other.
func fakeAgentServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer spng_good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"agent_unauthorized","message":"The token of this agent is not valid.","hint":"Issue a new token."}}`))
			return
		}
		_, _ = w.Write([]byte(`{"jobs":[],"traces":[],"allowedNetworks":[],"pollSeconds":15,"pushSeconds":10,"bufferHours":24}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func withPingCheck(t *testing.T, err error) {
	t.Helper()
	old := pingCheck
	pingCheck = func(context.Context) error { return err }
	t.Cleanup(func() { pingCheck = old })
}

func TestAgentInstallChecksTheTokenFirst(t *testing.T) {
	rec := withSystem(t, true, "")
	withPingCheck(t, nil)
	srv := fakeAgentServer(t)
	var out bytes.Buffer
	if code := run(context.Background(), []string{"agent", "install", "--server", srv.URL, "--token", "spng_bad", "--yes"}, &out); code != 1 {
		t.Fatalf("exit %d, want 1: %s", code, out.String())
	}
	if len(rec.calls) != 0 || !strings.Contains(out.String(), "token") {
		t.Errorf("calls %v, output %q; want nothing changed and the reason", rec.calls, out.String())
	}
}

func TestAgentInstallWritesTheConfigurationAndStartsTheService(t *testing.T) {
	rec := withSystem(t, true, "")
	withPingCheck(t, nil)
	srv := fakeAgentServer(t)
	var out bytes.Buffer
	conf := filepath.Join(t.TempDir(), "agent.conf")
	code := run(context.Background(), []string{"agent", "install", "--server", srv.URL, "--token", "spng_good", "--allow", "192.0.2.0/24", "--config", conf, "--yes"}, &out)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	joined := strings.Join(rec.calls, "|")
	for _, want := range []string{"write " + conf, "chown " + conf, "service install spng-agent", "service start spng-agent"} {
		if !strings.Contains(joined, want) {
			t.Errorf("calls %v, want %q", rec.calls, want)
		}
	}
	if !strings.Contains(out.String(), "The server accepts the token") || strings.Contains(out.String(), "spng_good") {
		t.Errorf("output %q, want the check of the token without showing it", out.String())
	}
}

func TestAgentInstallSaysWhatIsMissingForPings(t *testing.T) {
	withSystem(t, true, "")
	withPingCheck(t, probe.ErrNoPermission)
	srv := fakeAgentServer(t)
	var out bytes.Buffer
	if code := run(context.Background(), []string{"agent", "install", "--server", srv.URL, "--token", "spng_good", "--dry-run"}, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "ping_group_range") {
		t.Errorf("output %q, want the fix for the missing rights", out.String())
	}
}

func TestAgentRunRefusesAnIncompleteConfiguration(t *testing.T) {
	var out bytes.Buffer
	t.Setenv("SPNG_AGENT_SERVER", "")
	t.Setenv("SPNG_AGENT_TOKEN", "")
	if code := run(context.Background(), []string{"agent", "run", "--config", t.TempDir() + "/missing.conf"}, &out); code != 1 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "server") {
		t.Errorf("output %q, want the missing server named", out.String())
	}
}

func TestAgentWithoutASubcommandShowsTheChoices(t *testing.T) {
	var out bytes.Buffer
	if code := run(context.Background(), []string{"agent"}, &out); code != 2 || !strings.Contains(out.String(), "install") || !strings.Contains(out.String(), "run") {
		t.Errorf("exit %d: %q", code, out.String())
	}
	out.Reset()
	if code := run(context.Background(), []string{"agent", "fly"}, &out); code != 2 || !strings.Contains(out.String(), "fly") {
		t.Errorf("exit %d: %q", code, out.String())
	}
}

func TestAgentInstallExplainsRootOnFreeBSD(t *testing.T) {
	withSystem(t, true, "")
	withPingCheck(t, nil)
	old := goos
	goos = "freebsd"
	t.Cleanup(func() { goos = old })
	srv := fakeAgentServer(t)
	var out bytes.Buffer
	if code := run(context.Background(), []string{"agent", "install", "--server", srv.URL, "--token", "spng_good", "--dry-run"}, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "On FreeBSD the service runs as root, because only root may send pings there.") {
		t.Errorf("output %q, want the reason for root on FreeBSD", out.String())
	}
	if strings.Contains(out.String(), "system user") {
		t.Errorf("output %q: the plan must not create a user on FreeBSD", out.String())
	}
}
