package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash"
	"net/http"
	"strings"
	"testing"
	"time"

	"rsc.io/qr"
)

const adminPassword = "correct horse battery"

// appCode computes the code an authenticator app shows for the setup answer, steps away from now (RFC 6238).
func appCode(t *testing.T, setup map[string]any, steps int64) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(setup["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	digits, period := int(num(setup["digits"])), num(setup["period"])
	newHash := map[string]func() hash.Hash{"SHA1": sha1.New, "SHA256": sha256.New, "SHA512": sha512.New}[setup["algorithm"].(string)]
	mac := hmac.New(newHash, key)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(time.Now().Unix()/period+steps))
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, bin%mod)
}

// enableTOTP turns two-step sign-in on for the signed-in administrator and returns the setup answer and the
// recovery codes. Later sign-ins use codes of later steps, which the drift of 3 in the settings accepts.
func (h *harness) enableTOTP() (map[string]any, []string) {
	h.t.Helper()
	h.putSetting("auth.totp_drift_steps", "3")
	resp, out := h.call("POST", "/api/v1/account/totp/setup", map[string]string{"password": adminPassword})
	if resp.StatusCode != 200 {
		h.t.Fatalf("setup: %d %v", resp.StatusCode, out)
	}
	setup := out["setup"].(map[string]any)
	resp, out = h.call("POST", "/api/v1/account/totp/enable", map[string]string{"code": appCode(h.t, setup, 0)})
	if resp.StatusCode != 200 {
		h.t.Fatalf("enable: %d %v", resp.StatusCode, out)
	}
	var codes []string
	for _, c := range out["recoveryCodes"].([]any) {
		codes = append(codes, c.(string))
	}
	return setup, codes
}

func (h *harness) signIn(address string, body map[string]string) (*http.Response, map[string]any) {
	h.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/session", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", address)
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestTOTPSetupShowsKeyAndQRCode(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, out := h.call("GET", "/api/v1/account/totp", nil)
	if resp.StatusCode != 200 || out["totp"].(map[string]any)["enabled"] != false {
		t.Fatalf("state before: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/account/totp/setup", map[string]string{"password": "not the password"})
	if resp.StatusCode != 403 || errCode(out) != "wrong_password" {
		t.Fatalf("wrong password: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/account/totp/setup", map[string]string{"password": adminPassword})
	if resp.StatusCode != 200 {
		t.Fatalf("setup: %d %v", resp.StatusCode, out)
	}
	setup := out["setup"].(map[string]any)
	if !strings.HasPrefix(setup["uri"].(string), "otpauth://totp/Smokeping-ng:admin?") || setup["secret"] == "" {
		t.Errorf("setup = %v", setup)
	}
	img := setup["qr"].(string)
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(img, "data:image/svg+xml;base64,"))
	if !strings.HasPrefix(img, "data:image/svg+xml;base64,") || err != nil || !bytes.HasPrefix(raw, []byte("<svg")) || !bytes.Contains(raw, []byte("<path")) {
		t.Errorf("qr is no SVG data URL: %.80s", img)
	}
	resp, out = h.call("POST", "/api/v1/account/totp/enable", map[string]string{"code": "12"})
	if resp.StatusCode != 401 || errCode(out) != "invalid_totp" || !strings.Contains(errMessage(out), "clock") {
		t.Fatalf("wrong first code: %d %v", resp.StatusCode, out)
	}
}

func TestSignInAsksForTheCodeAfterThePassword(t *testing.T) {
	h := newHarness(t)
	h.setup()
	setup, codes := h.enableTOTP()
	if len(codes) != 10 {
		t.Fatalf("%d recovery codes", len(codes))
	}
	if resp, _ := h.call("GET", "/api/v1/session", nil); resp.StatusCode != 200 {
		t.Fatalf("the session that turned it on must stay: %d", resp.StatusCode)
	}
	h.call("DELETE", "/api/v1/session", nil)

	resp, out := h.signIn("198.51.100.20", map[string]string{"username": "admin", "password": adminPassword})
	if resp.StatusCode != 401 || errCode(out) != "totp_required" || !strings.Contains(errMessage(out), "recovery code") {
		t.Fatalf("password only: %d %v", resp.StatusCode, out)
	}
	if len(resp.Cookies()) != 0 {
		t.Error("no session cookie before the code")
	}
	resp, out = h.signIn("198.51.100.20", map[string]string{"username": "admin", "password": adminPassword, "code": appCode(t, setup, 1)})
	if resp.StatusCode != 200 || out["user"] == nil {
		t.Fatalf("password and code: %d %v", resp.StatusCode, out)
	}
	resp, out = h.signIn("198.51.100.20", map[string]string{"username": "admin", "password": adminPassword, "code": appCode(t, setup, 1)})
	if resp.StatusCode != 401 || errCode(out) != "totp_used" {
		t.Fatalf("the same code twice: %d %v", resp.StatusCode, out)
	}
	resp, out = h.signIn("198.51.100.20", map[string]string{"username": "admin", "password": adminPassword, "code": codes[0]})
	if resp.StatusCode != 200 {
		t.Fatalf("recovery code: %d %v", resp.StatusCode, out)
	}
	_, out = h.call("GET", "/api/v1/account/totp", nil)
	if left := num(out["totp"].(map[string]any)["recoveryCodesLeft"]); left != 9 {
		t.Errorf("recovery codes left = %d, want 9", left)
	}
}

func TestWrongCodesCountTowardTheLimitPerAddress(t *testing.T) {
	h := newHarness(t)
	h.setup()
	setup, _ := h.enableTOTP()
	h.putSetting("auth.max_failures_per_address", "2")
	h.putSetting("auth.max_failed_logins", "50")
	h.call("DELETE", "/api/v1/session", nil)
	for i := range 2 {
		resp, out := h.signIn("198.51.100.30", map[string]string{"username": "admin", "password": adminPassword, "code": "ZZZZ-ZZZZ-ZZZZ-ZZZZ"})
		if resp.StatusCode != 401 || errCode(out) != "invalid_totp" {
			t.Fatalf("attempt %d: %d %v", i+1, resp.StatusCode, out)
		}
	}
	resp, out := h.signIn("198.51.100.30", map[string]string{"username": "admin", "password": adminPassword, "code": appCode(t, setup, 1)})
	if resp.StatusCode != 429 || errCode(out) != "too_many_attempts" {
		t.Fatalf("third attempt from the same address: %d %v", resp.StatusCode, out)
	}
	resp, out = h.signIn("198.51.100.31", map[string]string{"username": "admin", "password": adminPassword, "code": appCode(t, setup, 1)})
	if resp.StatusCode != 200 {
		t.Fatalf("another address: %d %v", resp.StatusCode, out)
	}
}

func TestWrongCodesLockTheAccount(t *testing.T) {
	h := newHarness(t)
	h.setup()
	setup, _ := h.enableTOTP()
	h.putSetting("auth.max_failed_logins", "2")
	h.call("DELETE", "/api/v1/session", nil)
	for i := range 2 {
		if resp, out := h.signIn(fmt.Sprintf("198.51.100.%d", 40+i), map[string]string{"username": "admin", "password": adminPassword, "code": "ZZZZ-ZZZZ-ZZZZ-ZZZZ"}); errCode(out) != "invalid_totp" {
			t.Fatalf("attempt %d: %d %v", i+1, resp.StatusCode, out)
		}
	}
	resp, out := h.signIn("198.51.100.49", map[string]string{"username": "admin", "password": adminPassword, "code": appCode(t, setup, 1)})
	if resp.StatusCode != 429 || errCode(out) != "account_locked" {
		t.Fatalf("after two wrong codes: %d %v", resp.StatusCode, out)
	}
}

func TestTurningTOTPOffAndNewRecoveryCodes(t *testing.T) {
	h := newHarness(t)
	h.setup()
	setup, codes := h.enableTOTP()
	resp, out := h.call("POST", "/api/v1/account/totp/setup", map[string]string{"password": adminPassword})
	if resp.StatusCode != 409 || errCode(out) != "totp_already_on" {
		t.Fatalf("second setup: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/account/totp/recovery-codes", map[string]string{"password": adminPassword, "code": appCode(t, setup, 1)})
	if resp.StatusCode != 200 || len(out["recoveryCodes"].([]any)) != 10 {
		t.Fatalf("new recovery codes: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/account/totp/disable", map[string]string{"password": adminPassword, "code": codes[0]})
	if resp.StatusCode != 401 || errCode(out) != "invalid_totp" {
		t.Fatalf("an old recovery code must no longer work: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/account/totp/disable", map[string]string{"password": "not the password", "code": appCode(t, setup, 2)})
	if resp.StatusCode != 403 || errCode(out) != "wrong_password" {
		t.Fatalf("wrong password: %d %v", resp.StatusCode, out)
	}
	if resp, out = h.call("POST", "/api/v1/account/totp/disable", map[string]string{"password": adminPassword, "code": appCode(t, setup, 2)}); resp.StatusCode != 204 {
		t.Fatalf("turn off: %d %v", resp.StatusCode, out)
	}
	h.call("DELETE", "/api/v1/session", nil)
	if resp, out := h.signIn("198.51.100.50", map[string]string{"username": "admin", "password": adminPassword}); resp.StatusCode != 200 {
		t.Fatalf("password alone after turning it off: %d %v", resp.StatusCode, out)
	}
}

func TestTOTPPathsNeedASession(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("DELETE", "/api/v1/session", nil)
	for _, p := range []string{"setup", "enable", "disable", "recovery-codes"} {
		if resp, out := h.call("POST", "/api/v1/account/totp/"+p, map[string]string{}); resp.StatusCode != 401 {
			t.Errorf("%s without session: %d %v", p, resp.StatusCode, out)
		}
	}
	if resp, _ := h.call("PUT", "/api/v1/account/totp", map[string]string{}); resp.StatusCode != 405 {
		t.Errorf("wrong method: %d, want 405", resp.StatusCode)
	}
}

// The SVG must draw exactly the dark modules of the QR code, shifted by the quiet zone of four modules.
func TestQRSVGDrawsEveryModule(t *testing.T) {
	text := "otpauth://totp/Smokeping-ng:admin?secret=JBSWY3DPEHPK3PXP&issuer=Smokeping-ng"
	img, err := qrSVG(text)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(img, "data:image/svg+xml;base64,"))
	code, _ := qr.Encode(text, qr.M)
	side := code.Size + 8
	if !bytes.Contains(raw, []byte(fmt.Sprintf(`viewBox="0 0 %d %d"`, side, side))) {
		t.Fatalf("viewBox does not include the quiet zone: %.120s", raw)
	}
	drawn := map[[2]int]bool{}
	d := string(raw[bytes.Index(raw, []byte(` d="`))+4:])
	d = d[:strings.IndexByte(d, '"')]
	for _, part := range strings.Split(d, "z") {
		if part == "" {
			continue
		}
		var x, y, run, back int
		if _, err := fmt.Sscanf(part, "M%d %dh%dv1h-%d", &x, &y, &run, &back); err != nil || run != back {
			t.Fatalf("path part %q: %v", part, err)
		}
		for i := range run {
			drawn[[2]int{x + i - 4, y - 4}] = true
		}
	}
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) != drawn[[2]int{x, y}] {
				t.Fatalf("module %d,%d: black %v, drawn %v", x, y, code.Black(x, y), drawn[[2]int{x, y}])
			}
		}
	}
}
