package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/probe"
)

// fakeAgentServer answers the jobs of an agent: 200 for the token spng_good, 401 for every other.
func fakeAgentServer(t *testing.T) *httptest.Server {
	t.Helper()
	return fakeAgentServerAt(t, 0)
}

// fakeAgentServerAt is fakeAgentServer with a server clock off by skew and a clock limit of 30 s.
func fakeAgentServerAt(t *testing.T, skew time.Duration) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer spng_good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"agent_unauthorized","message":"The token of this satellite is not valid.","hint":"Issue a new token."}}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"jobs":[],"traces":[],"allowedNetworks":[],"pollSeconds":15,"pushSeconds":10,"bufferHours":24,"serverTime":%q,"maxClockSkewSeconds":30}`,
			time.Now().Add(skew).UTC().Format(time.RFC3339Nano))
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
	for _, want := range []string{"write " + conf, "chown " + conf, "service install spng-satellite", "service start spng-satellite"} {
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

type parsedReport struct {
	OK     bool `json:"ok"`
	Checks []struct {
		Name    string `json:"name"`
		OK      bool   `json:"ok"`
		Skipped bool   `json:"skipped"`
		Message string `json:"message"`
		Hint    string `json:"hint"`
	} `json:"checks"`
}

func agentCheckJSON(t *testing.T, args ...string) (int, parsedReport, string) {
	t.Helper()
	var out bytes.Buffer
	code := run(context.Background(), append([]string{"agent", "check", "--json"}, args...), &out)
	var rep parsedReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("output is no JSON: %v\n%s", err, out.String())
	}
	return code, rep, out.String()
}

func states(rep parsedReport) string {
	var parts []string
	for _, c := range rep.Checks {
		s := "ok"
		switch {
		case c.Skipped:
			s = "skip"
		case !c.OK:
			s = "fail"
		}
		parts = append(parts, c.Name+"="+s)
	}
	return strings.Join(parts, " ")
}

func TestAgentCheckPassesWithAGoodToken(t *testing.T) {
	withPingCheck(t, nil)
	srv := fakeAgentServer(t)
	var out bytes.Buffer
	if code := run(context.Background(), []string{"agent", "check", "--server", srv.URL, "--token", "spng_good"}, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	for _, name := range []string{"config", "server", "token", "clock", "ping"} {
		if !strings.Contains(out.String(), "OK   "+name) {
			t.Errorf("output %q, want OK for %s", out.String(), name)
		}
	}
}

func TestAgentCheckNamesARefusedToken(t *testing.T) {
	withPingCheck(t, nil)
	srv := fakeAgentServer(t)
	code, rep, _ := agentCheckJSON(t, "--server", srv.URL, "--token", "spng_bad")
	if code != 1 || rep.OK || states(rep) != "config=ok server=ok token=fail clock=skip ping=ok" {
		t.Fatalf("exit %d, %s", code, states(rep))
	}
	if !strings.Contains(rep.Checks[2].Message, "not valid") || rep.Checks[2].Hint == "" {
		t.Errorf("token check = %+v, want the reason of the server and a next step", rep.Checks[2])
	}
}

func TestAgentCheckNamesAnUnreachableServer(t *testing.T) {
	withPingCheck(t, nil)
	code, rep, _ := agentCheckJSON(t, "--server", "http://127.0.0.1:1", "--token", "spng_good")
	if code != 1 || states(rep) != "config=ok server=fail token=skip clock=skip ping=ok" {
		t.Fatalf("exit %d, %s", code, states(rep))
	}
	if !strings.Contains(rep.Checks[1].Hint, "firewall") {
		t.Errorf("server check = %+v, want a hint at address and firewall", rep.Checks[1])
	}
}

func TestAgentCheckReportsClockSkew(t *testing.T) {
	withPingCheck(t, nil)
	srv := fakeAgentServerAt(t, -120*time.Second)
	code, rep, _ := agentCheckJSON(t, "--server", srv.URL, "--token", "spng_good")
	if code != 1 || states(rep) != "config=ok server=ok token=ok clock=fail ping=ok" {
		t.Fatalf("exit %d, %s", code, states(rep))
	}
	if c := rep.Checks[3]; !strings.Contains(c.Message, "120") || !strings.Contains(c.Hint, "NTP") {
		t.Errorf("clock check = %+v, want the offset and NTP", c)
	}
}

func TestAgentCheckSaysWhenPingsAreNotAllowed(t *testing.T) {
	withPingCheck(t, probe.ErrNoPermission)
	srv := fakeAgentServer(t)
	code, rep, _ := agentCheckJSON(t, "--server", srv.URL, "--token", "spng_good")
	if code != 1 || states(rep) != "config=ok server=ok token=ok clock=ok ping=fail" || rep.Checks[4].Hint == "" {
		t.Errorf("exit %d, %s, %+v", code, states(rep), rep.Checks[4])
	}
}

func TestAgentCheckNamesABrokenConfiguration(t *testing.T) {
	withPingCheck(t, nil)
	code, rep, _ := agentCheckJSON(t, "--server", "https://spng.example.org", "--token", "nope")
	if code != 1 || states(rep) != "config=fail server=skip token=skip clock=skip ping=ok" || !strings.Contains(rep.Checks[0].Message, "token") {
		t.Errorf("exit %d, %s, %+v", code, states(rep), rep.Checks[0])
	}
}

func TestAgentCheckJSONHoldsNoToken(t *testing.T) {
	withPingCheck(t, nil)
	srv := fakeAgentServer(t)
	_, _, raw := agentCheckJSON(t, "--server", srv.URL, "--token", "spng_bad_but_secret")
	if strings.Contains(raw, "spng_bad_but_secret") {
		t.Errorf("the output carries the token: %s", raw)
	}
}

func TestAgentCheckReadsTheConfigFile(t *testing.T) {
	withPingCheck(t, nil)
	srv := fakeAgentServer(t)
	path := filepath.Join(t.TempDir(), "agent.conf")
	if err := os.WriteFile(path, []byte("server = "+srv.URL+"\ntoken = spng_good\nstatus = /tmp/x.json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, rep, _ := agentCheckJSON(t, "--config", path); code != 0 || !rep.OK {
		t.Errorf("exit %d, %s", code, states(rep))
	}
}

func TestAgentCheckSaysWhatAPlainHTTPAddressCosts(t *testing.T) {
	withPingCheck(t, nil)
	srv := fakeAgentServer(t) // an httptest server speaks plain http
	_, rep, _ := agentCheckJSON(t, "--server", srv.URL, "--token", "spng_good")
	if states(rep) != "config=ok server=ok token=ok clock=ok ping=ok" {
		t.Fatalf("states = %s, a plain http address is information and no failure", states(rep))
	}
	if msg := rep.Checks[0].Message; !strings.Contains(msg, "plain http") || !strings.Contains(msg, "satellite.credentials_need_tls") {
		t.Errorf("config line = %q, want the note about plain http", msg)
	}
	if got := plainHTTPNote("https://spng.example.org"); got != "" {
		t.Errorf("note for https = %q, want none", got)
	}
}
