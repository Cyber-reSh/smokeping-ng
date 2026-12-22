package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/secret"
)

func TestBackupMakesACopyAndRemovesTheOldOnes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SPNG_DATA_DIR", dir)
	t.Setenv("SPNG_BACKUP_KEEP", "1")
	if _, err := secret.LoadOrCreateKey("secret.key", dir); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "backups", "spng-20200101-000000")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := run(context.Background(), []string{"backup"}, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "backups"))
	if len(entries) != 1 || entries[0].Name() == filepath.Base(old) {
		t.Fatalf("copies = %v, want the new one alone", entries)
	}
	made := filepath.Join(dir, "backups", entries[0].Name())
	for _, name := range []string{"spng.db", "secret.key"} {
		if info, err := os.Stat(filepath.Join(made, name)); err != nil || info.Size() == 0 {
			t.Errorf("the copy misses %s: %v", name, err)
		}
	}
	text := out.String()
	for _, want := range []string{made, "1 older copy was removed", "backup.keep", "stop the server"} {
		if !strings.Contains(text, want) {
			t.Errorf("the output misses %q: %s", want, text)
		}
	}
}

func TestBackupExplainsAFolderItCannotUse(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SPNG_DATA_DIR", dir)
	blocked := filepath.Join(dir, "file")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SPNG_BACKUP_DIR", blocked)
	var out bytes.Buffer
	if code := run(context.Background(), []string{"backup"}, &out); code == 0 || !strings.Contains(out.String(), "backup.dir") {
		t.Errorf("exit %d, output %q: want a failure that names the setting backup.dir", code, out.String())
	}
}

func TestServeMakesACopyOfTheDatabaseAfterItsStart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SPNG_DATA_DIR", dir)
	t.Setenv("SPNG_SERVER_LISTEN", freeAddr(t))
	ctx, cancel := context.WithCancel(context.Background())
	var out syncBuffer
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, &out) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		found, _ := filepath.Glob(filepath.Join(dir, "backups", "spng-*", "spng.db"))
		keys, _ := filepath.Glob(filepath.Join(dir, "backups", "spng-*", "secret.key"))
		if len(found) == 1 && len(keys) == 1 && !strings.HasSuffix(filepath.Dir(found[0]), ".part") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no copy appeared in %s; output: %s", filepath.Join(dir, "backups"), out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}
