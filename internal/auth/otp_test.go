package auth

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// The test values of RFC 6238, appendix B: 8 digits, 30-second steps, one key per hash.
func TestCodesMatchTheTestValuesOfRFC6238(t *testing.T) {
	keys := map[string]string{
		"SHA1":   "12345678901234567890",
		"SHA256": "12345678901234567890123456789012",
		"SHA512": "1234567890123456789012345678901234567890123456789012345678901234",
	}
	cases := []struct {
		at   int64
		want map[string]string
	}{
		{59, map[string]string{"SHA1": "94287082", "SHA256": "46119246", "SHA512": "90693936"}},
		{1111111109, map[string]string{"SHA1": "07081804", "SHA256": "68084774", "SHA512": "25091201"}},
		{1111111111, map[string]string{"SHA1": "14050471", "SHA256": "67062674", "SHA512": "99943326"}},
		{1234567890, map[string]string{"SHA1": "89005924", "SHA256": "91819424", "SHA512": "93441116"}},
		{2000000000, map[string]string{"SHA1": "69279037", "SHA256": "90698825", "SHA512": "38618901"}},
		{20000000000, map[string]string{"SHA1": "65353130", "SHA256": "77737706", "SHA512": "47863826"}},
	}
	for alg, raw := range keys {
		k := otpKey{Secret: b32.EncodeToString([]byte(raw)), Algorithm: alg, Digits: 8, Period: 30}
		for _, c := range cases {
			got, err := k.codeAt(k.step(time.Unix(c.at, 0)))
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want[alg] {
				t.Errorf("%s at %d: got %s, want %s", alg, c.at, got, c.want[alg])
			}
		}
	}
}

func TestSixDigitCodesKeepLeadingZeros(t *testing.T) {
	k := otpKey{Secret: b32.EncodeToString([]byte("12345678901234567890")), Algorithm: "SHA1", Digits: 6, Period: 30}
	got, _ := k.codeAt(k.step(time.Unix(1111111109, 0)))
	if got != "081804" {
		t.Fatalf("got %q, want 081804", got)
	}
}

func TestMatchAcceptsOnlyStepsWithinTheDrift(t *testing.T) {
	k, err := newOTPKey("SHA1", 6, 30)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	old, _ := k.codeAt(k.step(now) - 2)
	if _, ok := k.match(old, now, 1); ok {
		t.Error("a code two steps old must fail with a drift of 1")
	}
	if step, ok := k.match(old, now, 2); !ok || step != k.step(now)-2 {
		t.Errorf("with a drift of 2 the code must match its own step: %d, %v", step, ok)
	}
	cur, _ := k.codeAt(k.step(now))
	if _, ok := k.match(cur, now, 0); !ok {
		t.Error("the current code must match with a drift of 0")
	}
	if _, ok := k.match(cur+"0", now, 1); ok {
		t.Error("a code with the wrong length must fail")
	}
}

func TestKeyLengthFollowsTheHash(t *testing.T) {
	for alg, bytes := range map[string]int{"SHA1": 20, "SHA256": 32, "SHA512": 64} {
		k, _ := newOTPKey(alg, 6, 30)
		raw, err := b32.DecodeString(k.Secret)
		if err != nil || len(raw) != bytes {
			t.Errorf("%s: key has %d bytes (%v), want %d", alg, len(raw), err, bytes)
		}
	}
}

func TestURICarriesIssuerAccountAndParameters(t *testing.T) {
	k := otpKey{Secret: "JBSWY3DPEHPK3PXP", Algorithm: "SHA256", Digits: 8, Period: 60}
	raw := k.uri("Smokeping-ng Office", "ad min")
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" {
		t.Fatalf("uri %q must start with otpauth://totp/", raw)
	}
	if !strings.HasPrefix(u.Path, "/Smokeping-ng Office:ad min") {
		t.Errorf("label = %q", u.Path)
	}
	q := u.Query()
	for key, want := range map[string]string{"secret": "JBSWY3DPEHPK3PXP", "issuer": "Smokeping-ng Office", "algorithm": "SHA256", "digits": "8", "period": "60"} {
		if q.Get(key) != want {
			t.Errorf("%s = %q, want %q", key, q.Get(key), want)
		}
	}
}

func TestOTPShapeTellsAppCodesFromRecoveryCodes(t *testing.T) {
	if c, ok := otpShape(" 123 456 "); !ok || c != "123456" {
		t.Errorf("app code: %q %v", c, ok)
	}
	if _, ok := otpShape("ABCD-EFGH-2345-6723"); ok {
		t.Error("a recovery code must not count as app code")
	}
	if _, ok := otpShape(""); ok {
		t.Error("an empty code is no app code")
	}
}
