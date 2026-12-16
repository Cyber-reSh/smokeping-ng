package api

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/store"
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
	for _, kind := range []string{"imap", "jmap"} {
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
