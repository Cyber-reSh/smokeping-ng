package api

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brightcolor/spng/internal/store"
)

func (h *harness) mailCheck(host int64, kind, password string) int64 {
	h.t.Helper()
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(host)+"/checks", map[string]any{
		"kind": kind, "settings": map[string]any{"username": "probe@example.org", "password": password},
	})
	if resp.StatusCode != 201 {
		h.t.Fatalf("add %s: %d %v", kind, resp.StatusCode, out)
	}
	return num(out["check"].(map[string]any)["id"])
}

func (h *harness) openedPassword(check int64) string {
	h.t.Helper()
	c, err := h.st.GetCheck(context.Background(), check)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, has := c.Settings["password"]; has {
		h.t.Errorf("the database holds the plain password: %v", c.Settings)
	}
	sealed, _ := c.Settings["passwordSealed"].(string)
	plain, err := h.sealer.Open(sealed)
	if err != nil {
		h.t.Fatalf("the sealed password does not open: %v", err)
	}
	return plain
}

func TestMailCheckPasswordIsSealedAndMasked(t *testing.T) {
	for _, kind := range []string{"imap", "jmap", "pop3", "smtp", "ftp", "ssh", "sftp", "redis", "postgres", "mysql", "ldap"} {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			h.setup()
			id := h.hostAt("Mail", "192.0.2.25")
			check := h.mailCheck(id, kind, "SECRET-PW-1")
			if got := h.openedPassword(check); got != "SECRET-PW-1" {
				t.Errorf("sealed password opens to %q", got)
			}
			answers := map[string]string{
				"list":  h.answerText("GET", "/api/v1/targets", nil),
				"patch": h.answerText("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"settings": map[string]any{"username": "probe@example.org", "password": MaskedValue}}),
			}
			for name, text := range answers {
				if strings.Contains(text, "SECRET-PW-1") || strings.Contains(text, "passwordSealed") || !strings.Contains(text, `"password":"••••••"`) {
					t.Errorf("%s = %s, want the masked password only", name, text)
				}
			}
			if text := h.answerText("GET", "/api/v1/targets/"+itoa(id)+"/series?check="+itoa(check), nil); strings.Contains(text, "SECRET-PW-1") || strings.Contains(text, "passwordSealed") {
				t.Errorf("series = %s, must not show the password", text)
			}
			if stored := h.rawChecks()[0]; strings.Contains(fmt.Sprint(stored.Settings), "SECRET-PW-1") {
				t.Errorf("the database holds the plain password: %v", stored.Settings)
			}
		})
	}
}

func TestMailCheckKeepsPasswordWhenMasked(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Mail", "192.0.2.25")
	check := h.mailCheck(id, "imap", "SECRET-PW-1")
	url := "/api/v1/checks/" + itoa(check)

	resp, out := h.call("PATCH", url, map[string]any{"settings": map[string]any{"username": "other@example.org", "password": MaskedValue, "openMailbox": "on"}})
	if resp.StatusCode != 200 {
		t.Fatalf("patch: %d %v", resp.StatusCode, out)
	}
	if got := h.openedPassword(check); got != "SECRET-PW-1" {
		t.Errorf("kept password = %q", got)
	}

	resp, _ = h.call("PATCH", url, map[string]any{"settings": map[string]any{"username": "other@example.org", "password": "NEW-PW-2"}})
	if resp.StatusCode != 200 || h.openedPassword(check) != "NEW-PW-2" {
		t.Errorf("a new password must replace the old one")
	}

	resp, _ = h.call("PATCH", url, map[string]any{"settings": map[string]any{"username": "other@example.org"}})
	if c, _ := h.st.GetCheck(context.Background(), check); resp.StatusCode != 200 || c.Settings["passwordSealed"] != nil {
		t.Errorf("an empty password field must remove the password, settings = %v", c.Settings)
	}

	resp, out = h.call("PATCH", url, map[string]any{"settings": map[string]any{"password": MaskedValue}})
	e, _ := out["error"].(map[string]any)
	if resp.StatusCode != 400 || e["code"] != "password_missing" || !strings.Contains(errMessage(out), "Enter the password again.") {
		t.Errorf("masked without a saved password: %d %v, want 400 password_missing", resp.StatusCode, out)
	}
}

func TestMailCheckTestRunUsesThePlainPassword(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Mail", "192.0.2.25")
	check := h.mailCheck(id, "jmap", "SECRET-PW-1")
	resp, out := h.call("POST", "/api/v1/checks/test", map[string]any{"targetId": id, "checkId": check, "kind": "jmap", "settings": map[string]any{"username": "u", "password": MaskedValue}})
	if resp.StatusCode != 200 {
		t.Fatalf("test: %d %v", resp.StatusCode, out)
	}
	if got := h.sched.tests[0].Settings["password"]; got != "SECRET-PW-1" {
		t.Errorf("test run password = %v, want the stored value in plain form", got)
	}
	if _, has := h.sched.tests[0].Settings["passwordSealed"]; has {
		t.Error("a test run must not seal the password")
	}
}

func TestCloneKeepsTheSealedPassword(t *testing.T) {
	h := newHarness(t)
	h.setup()
	a := h.hostAt("a", "192.0.2.1")
	b := h.hostAt("b", "192.0.2.2")
	src := h.mailCheck(a, "imap", "SECRET-PW-1")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(b)+"/checks", map[string]any{
		"kind": "imap", "copyFrom": src, "settings": map[string]any{"username": "probe@example.org", "password": MaskedValue},
	})
	if resp.StatusCode != 201 {
		t.Fatalf("copy: %d %v", resp.StatusCode, out)
	}
	if got := h.openedPassword(num(out["check"].(map[string]any)["id"])); got != "SECRET-PW-1" {
		t.Errorf("password of the copy = %q", got)
	}
}

func TestUnreadablePasswordIsExplained(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Mail", "192.0.2.25")
	if _, err := h.st.CreateCheck(context.Background(), store.Check{TargetID: id, Kind: "imap", Enabled: true, Settings: map[string]any{"passwordSealed": "not-a-sealed-value"}}); err != nil {
		t.Fatal(err)
	}
	_, list := h.call("GET", "/api/v1/targets", nil)
	c := list["checks"].([]any)[0].(map[string]any)
	if !strings.Contains(fmt.Sprint(c["note"]), "The saved password of this check cannot be read with the current key file.") {
		t.Errorf("check = %v, want the explanation in note", c)
	}
	if strings.Contains(fmt.Sprint(c["settings"]), "not-a-sealed-value") {
		t.Errorf("the sealed form must not be shown: %v", c["settings"])
	}
}

func TestAWrongSignInNeedsALongEnoughStep(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Mail", "192.0.2.25")
	reject := map[string]any{"depth": "reject", "username": "probe", "password": "pw"}
	add := func(kind string, settings map[string]any, step int) (int, string) {
		resp, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": kind, "stepSeconds": step, "settings": settings})
		return resp.StatusCode, errMessage(out)
	}
	// The step of the setting check.step_seconds is 30 in this harness, which is below the 300 seconds of the limit.
	if code, msg := add("pop3", reject, 0); code != 422 || !strings.Contains(msg, "at least 300 seconds") || !strings.Contains(msg, "has 30") {
		t.Errorf("a step of the setting: %d %q, want a refusal that names both numbers", code, msg)
	}
	if code, _ := add("pop3", reject, 120); code != 422 {
		t.Errorf("a step of 120 seconds: %d, want a refusal", code)
	}
	if code, msg := add("pop3", reject, 300); code != 201 {
		t.Errorf("a step of 300 seconds: %d %q, want it accepted", code, msg)
	}
	// Other depths and kinds are not limited.
	if code, msg := add("smtp", map[string]any{"depth": "ready"}, 10); code != 201 {
		t.Errorf("depth ready: %d %q", code, msg)
	}
	if code, msg := add("imap", map[string]any{"username": "u", "password": "p"}, 30); code != 201 {
		t.Errorf("depth login: %d %q", code, msg)
	}
	// The limit is a setting.
	if resp, out := h.call("PUT", "/api/v1/settings/probe.login.reject_min_interval_seconds", map[string]string{"value": "30"}); resp.StatusCode != 200 {
		t.Fatalf("set the limit: %d %v", resp.StatusCode, out)
	}
	if code, msg := add("ftp", reject, 30); code != 201 {
		t.Errorf("a step of 30 seconds with a limit of 30: %d %q", code, msg)
	}
	if code, _ := add("ftp", reject, 10); code != 422 {
		t.Errorf("a step of 10 seconds with a limit of 30: %d, want a refusal", code)
	}
	if resp, out := h.call("PUT", "/api/v1/settings/probe.login.reject_min_interval_seconds", map[string]string{"value": "0"}); resp.StatusCode != 200 {
		t.Fatalf("remove the limit: %d %v", resp.StatusCode, out)
	}
	if code, msg := add("ftp", reject, 10); code != 201 {
		t.Errorf("a step of 10 seconds without a limit: %d %q", code, msg)
	}
}

func TestChangingAWrongSignInCheckKeepsTheLimit(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Mail", "192.0.2.25")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{
		"kind": "imap", "stepSeconds": 600, "settings": map[string]any{"depth": "reject"},
	})
	if resp.StatusCode != 201 {
		t.Fatalf("add: %d %v", resp.StatusCode, out)
	}
	check := num(out["check"].(map[string]any)["id"])
	path := "/api/v1/checks/" + itoa(check)
	if resp, out := h.call("PATCH", path, map[string]any{"stepSeconds": 30}); resp.StatusCode != 422 || !strings.Contains(errMessage(out), "at least 300 seconds") {
		t.Errorf("a shorter step: %d %q", resp.StatusCode, errMessage(out))
	}
	if resp, _ := h.call("PATCH", path, map[string]any{"stepSeconds": 400}); resp.StatusCode != 200 {
		t.Errorf("a step of 400 seconds: %d", resp.StatusCode)
	}
	// Turning a depth that signs in into a wrong sign-in with a short step is refused as well.
	resp, out = h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": "smtp", "stepSeconds": 30, "settings": map[string]any{"depth": "login", "username": "u"}})
	if resp.StatusCode != 201 {
		t.Fatalf("add smtp: %d %v", resp.StatusCode, out)
	}
	smtp := "/api/v1/checks/" + itoa(num(out["check"].(map[string]any)["id"]))
	if resp, _ := h.call("PATCH", smtp, map[string]any{"settings": map[string]any{"depth": "reject", "username": "u"}}); resp.StatusCode != 422 {
		t.Errorf("a short step with a new depth: %d, want a refusal", resp.StatusCode)
	}
}

func TestDatabaseDirectoryAndTimeChecksAreAddedThroughTheAPI(t *testing.T) {
	h := newHarness(t)
	h.setup()
	id := h.hostAt("Servers", "192.0.2.26")
	for kind, settings := range map[string]map[string]any{
		"redis":    {"tls": "implicit", "depth": "ready"},
		"postgres": {"database": "app", "username": "probe", "password": "pw", "openMailbox": "on"},
		"mysql":    {"depth": "reject", "invalidUsername": "nobody"},
		"ldap":     {"tls": "implicit", "port": 636, "username": "uid=probe,dc=example,dc=org", "password": "pw"},
		"ntp":      {"maxStratum": 3, "port": 123},
	} {
		resp, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": kind, "stepSeconds": 600, "settings": settings})
		if resp.StatusCode != 201 {
			t.Errorf("add %s: %d %v", kind, resp.StatusCode, out)
		}
	}
	text := h.answerText("GET", "/api/v1/targets", nil)
	for _, label := range []string{"Redis ready", "PostgreSQL probe", "MySQL wrong sign-in", "LDAP uid=probe", "NTP"} {
		if !strings.Contains(text, label) {
			t.Errorf("the list lacks the label %q: %s", label, text)
		}
	}
	// The refusals come with a reason a person can act on.
	for name, c := range map[string]struct {
		kind     string
		settings map[string]any
		want     string
	}{
		"mysql ready":        {"mysql", map[string]any{"depth": "ready"}, "max_connect_errors"},
		"redis starttls":     {"redis", map[string]any{"tls": "starttls"}, "TLS mode"},
		"ntp stratum":        {"ntp", map[string]any{"maxStratum": 16}, "highest stratum"},
		"ldap with database": {"ldap", map[string]any{"database": "x"}, "no setting named"},
	} {
		resp, out := h.call("POST", "/api/v1/targets/"+itoa(id)+"/checks", map[string]any{"kind": c.kind, "settings": c.settings})
		if resp.StatusCode != 422 || !strings.Contains(fmt.Sprint(out), c.want) {
			t.Errorf("%s: %d %v, want 422 with %q", name, resp.StatusCode, out, c.want)
		}
	}
}
