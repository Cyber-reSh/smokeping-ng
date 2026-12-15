package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

const keyBytes = 32 // AES-256

// Cipher seals and opens secret values such as the addresses of notification channels and the header values of
// HTTP checks. They hold tokens and passwords, so the database stores only the sealed form.
type Cipher struct{ aead cipher.AEAD }

// NewCipher builds a cipher from a 32-byte key.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != keyBytes {
		return nil, fmt.Errorf("the key has %d bytes instead of %d", len(key), keyBytes)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{aead: aead}, nil
}

// Seal encrypts text and returns it as base64 text. Every call gives a different result.
func (c *Cipher) Seal(plain string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(c.aead.Seal(nonce, nonce, []byte(plain), nil)), nil
}

// Open decrypts text that Seal produced.
func (c *Cipher) Open(sealed string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < c.aead.NonceSize() {
		return "", errors.New("the stored value is damaged")
	}
	n := c.aead.NonceSize()
	plain, err := c.aead.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", errors.New("the stored value does not fit the key file")
	}
	return string(plain), nil
}

// LoadOrCreateKey reads the key file, or creates it with a random key when it does not exist yet. A relative path
// is placed in dataDir. The file is readable by its owner only.
func LoadOrCreateKey(path, dataDir string) (*Cipher, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(dataDir, path)
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key := make([]byte, keyBytes)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, apperr.New("key_file_unusable",
				fmt.Sprintf("The key file %q for sealed values could not be created: %v.", path, err),
				"Give the user running Smokeping-ng write access to the folder, or change the setting security.key_file.")
		}
		_, werr := f.WriteString(hex.EncodeToString(key) + "\n")
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return nil, apperr.New("key_file_unusable", fmt.Sprintf("The key file %q could not be written: %v.", path, werr), "Check the free space and the rights on the folder.")
		}
		return NewCipher(key)
	}
	if err != nil {
		return nil, apperr.New("key_file_unusable", fmt.Sprintf("The key file %q could not be read: %v.", path, err),
			"Give the user running Smokeping-ng read access, or change the setting security.key_file.")
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != keyBytes {
		return nil, apperr.New("key_file_damaged", fmt.Sprintf("The key file %q does not hold a valid key.", path),
			"Restore the file from a backup. Without the original key the saved values (notification addresses and header values) cannot be read; delete the file only to start again with new channels.")
	}
	return NewCipher(key)
}
