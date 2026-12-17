package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"hash"
	"net/url"
	"strings"
	"time"
)

// otpKey is the key of an authenticator app with the parameters it was set up with. Algorithm, digits and period
// are stored with the key, so a changed setting only applies to apps set up afterwards.
type otpKey struct {
	Secret    string `json:"secret"` // base32 without padding, as the apps expect it
	Algorithm string `json:"algorithm"`
	Digits    int    `json:"digits"`
	Period    int    `json:"period"` // seconds per step
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// hashFor returns the hash function of an algorithm name from RFC 6238; unknown names fall back to SHA1.
func hashFor(algorithm string) func() hash.Hash {
	switch algorithm {
	case "SHA256":
		return sha256.New
	case "SHA512":
		return sha512.New
	default:
		return sha1.New
	}
}

// newOTPKey creates a random key. Its length is the output size of the hash, as in the test values of RFC 6238.
func newOTPKey(algorithm string, digits, period int) (otpKey, error) {
	raw := make([]byte, hashFor(algorithm)().Size())
	if _, err := rand.Read(raw); err != nil {
		return otpKey{}, err
	}
	return otpKey{Secret: b32.EncodeToString(raw), Algorithm: algorithm, Digits: digits, Period: period}, nil
}

// hotp computes the code for one counter value (RFC 4226, section 5.3).
func hotp(key []byte, counter uint64, algorithm string, digits int) string {
	mac := hmac.New(hashFor(algorithm), key)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, bin%mod)
}

// step returns the number of the time step at t (RFC 6238, T0 = 0).
func (k otpKey) step(t time.Time) int64 { return t.Unix() / int64(k.Period) }

// codeAt returns the code of one time step.
func (k otpKey) codeAt(step int64) (string, error) {
	raw, err := b32.DecodeString(k.Secret)
	if err != nil {
		return "", err
	}
	return hotp(raw, uint64(step), k.Algorithm, k.Digits), nil
}

// match looks for code among the steps from drift before to drift after the step at now, and returns the step
// that matched. Every step in the window is compared, so the time taken does not tell which one matched.
func (k otpKey) match(code string, now time.Time, drift int) (int64, bool) {
	if len(code) != k.Digits {
		return 0, false
	}
	current := k.step(now)
	var found int64
	ok := false
	for d := -int64(drift); d <= int64(drift); d++ {
		want, err := k.codeAt(current + d)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 && !ok {
			found, ok = current+d, true
		}
	}
	return found, ok
}

// uri is the otpauth address an authenticator app reads from the QR code
// (https://github.com/google/google-authenticator/wiki/Key-Uri-Format).
func (k otpKey) uri(issuer, account string) string {
	q := url.Values{}
	q.Set("secret", k.Secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", k.Algorithm)
	q.Set("digits", fmt.Sprint(k.Digits))
	q.Set("period", fmt.Sprint(k.Period))
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// otpShape reports whether input looks like a code of an app (only digits, spaces allowed) and returns it cleaned.
// Anything else is taken as a recovery code.
func otpShape(input string) (string, bool) {
	clean := strings.NewReplacer(" ", "", "\t", "").Replace(strings.TrimSpace(input))
	if clean == "" {
		return "", false
	}
	for _, r := range clean {
		if r < '0' || r > '9' {
			return clean, false
		}
	}
	return clean, true
}
