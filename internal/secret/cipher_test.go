package secret

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

func TestCipherSealsAndOpensAndNeverRepeats(t *testing.T) {
	c, err := LoadOrCreateKey("secret.key", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := c.Seal("ntfy://ntfy.sh/topic")
	b, _ := c.Seal("ntfy://ntfy.sh/topic")
	if a == b || strings.Contains(a, "ntfy") {
		t.Errorf("sealed text %q must differ per call and hide the content", a)
	}
	if got, err := c.Open(a); err != nil || got != "ntfy://ntfy.sh/topic" {
		t.Errorf("Open = %q, %v", got, err)
	}
	if _, err := c.Open("not base64 !"); err == nil {
		t.Error("damaged text must be refused")
	}
}

func TestKeyFileIsCreatedOnceAndReused(t *testing.T) {
	dir := t.TempDir()
	c1, err := LoadOrCreateKey("my.key", dir)
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := c1.Seal("secret")
	c2, err := LoadOrCreateKey("my.key", dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c2.Open(sealed); err != nil || got != "secret" {
		t.Errorf("a second load must read the same key: %q, %v", got, err)
	}
	other, _ := LoadOrCreateKey("other.key", dir)
	if _, err := other.Open(sealed); err == nil {
		t.Error("another key must not open the text, and the message must say so")
	}
}

func TestOpenWithAnotherKeyFailsWithReadableMessage(t *testing.T) {
	dir := t.TempDir()
	a, _ := LoadOrCreateKey("a.key", dir)
	b, _ := LoadOrCreateKey("b.key", dir)
	sealed, _ := a.Seal("x")
	_, err := b.Open(sealed)
	if err == nil || !strings.Contains(err.Error(), "does not fit the key file") {
		t.Errorf("err = %v, want a message that says the value does not fit the key file", err)
	}
}

func TestDamagedKeyFileIsExplained(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadOrCreateKey("k", dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "k"), []byte("zz"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadOrCreateKey("k", dir)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "key_file_damaged" || ae.Hint == "" {
		t.Errorf("err = %v, want key_file_damaged with a hint", err)
	}
}
