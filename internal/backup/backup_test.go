package backup

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/store"
)

func values(t *testing.T, dataDir string, kv map[string]string) config.Values {
	t.Helper()
	base := map[string]string{"data.dir": dataDir}
	for k, v := range kv {
		base[k] = v
	}
	v, err := config.Load("", func(string) string { return "" }, base)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// dataFolder is a data folder with a database that holds one channel, and a key file.
func dataFolder(t *testing.T) (string, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.CreateChannel(context.Background(), store.Channel{Name: "Phone", Scheme: "ntfy", URLSealed: "sealed", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.key"), []byte("0123abcd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, st
}

var day = time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)

func TestACopyHoldsTheDatabaseAndTheKeyFile(t *testing.T) {
	dir, st := dataFolder(t)
	vals := values(t, dir, nil)
	path, err := Create(context.Background(), st, vals, day)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "backups", "spng-20261222-060000"); path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	key, err := os.ReadFile(filepath.Join(path, "secret.key"))
	if err != nil || string(key) != "0123abcd\n" {
		t.Errorf("key file in the copy = %q, %v", key, err)
	}
	copied, err := store.Open(filepath.Join(path, "spng.db"))
	if err != nil {
		t.Fatalf("the copied database does not open: %v", err)
	}
	defer copied.Close()
	channels, err := copied.ListChannels(context.Background())
	if err != nil || len(channels) != 1 || channels[0].Name != "Phone" {
		t.Errorf("channels in the copy = %+v, %v", channels, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "backups")); len(entries) != 1 {
		t.Errorf("the folder holds %d entries, want only the finished copy", len(entries))
	}
}

func TestOnlyTheOwnerCanReadACopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps the rights of a file in a list this test does not read.")
	}
	data, st := dataFolder(t)
	dir, err := Create(context.Background(), st, values(t, data, nil), day)
	if err != nil {
		t.Fatal(err)
	}
	// The database holds the sealed addresses of the channels and the password hashes.
	for _, name := range []string{DatabaseName, "secret.key"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Errorf("%s has the rights %o, want 600", name, got)
		}
	}
}

func TestTheFolderOfTheCopiesComesFromTheSetting(t *testing.T) {
	dir, st := dataFolder(t)
	elsewhere := filepath.Join(t.TempDir(), "copies")
	path, err := Create(context.Background(), st, values(t, dir, map[string]string{"backup.dir": elsewhere}), day)
	if err != nil || filepath.Dir(path) != elsewhere {
		t.Errorf("path = %q, %v: want it in %q", path, err, elsewhere)
	}
}

func TestCreateExplainsAFolderItCannotUse(t *testing.T) {
	dir, st := dataFolder(t)
	blocked := filepath.Join(dir, "file")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Create(context.Background(), st, values(t, dir, map[string]string{"backup.dir": blocked}), day)
	if err == nil || !strings.Contains(err.Error(), "backup.dir") {
		t.Errorf("err = %v, want a message that names the setting backup.dir", err)
	}
	if strings.Contains(err.Error(), "..") {
		t.Errorf("err = %v, want one full stop at the end of each sentence", err)
	}
}

func TestPruneKeepsTheNewestCopies(t *testing.T) {
	dir, st := dataFolder(t)
	vals := values(t, dir, map[string]string{"backup.keep": "2"})
	for i := 0; i < 4; i++ {
		if _, err := Create(context.Background(), st, vals, day.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(dir, "backups")
	_ = os.MkdirAll(filepath.Join(root, "spng-20261222-010000.part"), 0o700) // a copy that was cut off
	_ = os.MkdirAll(filepath.Join(root, "my own folder"), 0o700)
	removed, err := Prune(vals)
	if err != nil || len(removed) != 3 {
		t.Fatalf("removed = %v, %v: want the two oldest copies and the cut off one", removed, err)
	}
	var left []string
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if strings.Join(left, ",") != "my own folder,spng-20261222-080000,spng-20261222-090000" {
		t.Errorf("left = %v", left)
	}
	if at, ok := Latest(vals); !ok || !at.Equal(day.Add(3*time.Hour)) {
		t.Errorf("latest = %v, %v", at, ok)
	}
}

// fakeWait hands out one channel per wait and remembers how long each was.
type fakeWait struct {
	mu    sync.Mutex
	waits []time.Duration
	cs    []chan time.Time
}

func (w *fakeWait) wait(d time.Duration) <-chan time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := make(chan time.Time, 1)
	w.waits, w.cs = append(w.waits, d), append(w.cs, c)
	return c
}

func (w *fakeWait) count() int { w.mu.Lock(); defer w.mu.Unlock(); return len(w.waits) }
func (w *fakeWait) last() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.waits[len(w.waits)-1]
}
func (w *fakeWait) fire() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cs[len(w.cs)-1] <- time.Time{}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func copies(dir string) int {
	entries, _ := os.ReadDir(filepath.Join(dir, "backups"))
	return len(entries)
}

func TestRunMakesACopyWheneverTheNewestIsOlderThanTheInterval(t *testing.T) {
	dir, st := dataFolder(t)
	now := day
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	w := &fakeWait{}
	s := New(st, values(t, dir, map[string]string{"backup.interval_hours": "6", "backup.keep": "2"}), clock)
	s.wait = w.wait
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	waitFor(t, "the first wait", func() bool { return w.count() == 1 })
	if copies(dir) != 1 || w.last() != 6*time.Hour {
		t.Fatalf("copies = %d, wait = %v: a data folder without a copy gets one at once, then waits 6 h", copies(dir), w.last())
	}
	for i := 2; i <= 3; i++ {
		mu.Lock()
		now = now.Add(6 * time.Hour)
		mu.Unlock()
		w.fire()
		waitFor(t, "the next wait", func() bool { return w.count() == i })
	}
	if copies(dir) != 2 {
		t.Errorf("copies = %d, want the newest 2 of 3", copies(dir))
	}
	if s.Problem() != "" {
		t.Errorf("problem = %q", s.Problem())
	}
}

func TestRunWaitsForTheRestOfTheIntervalAfterARestart(t *testing.T) {
	dir, st := dataFolder(t)
	vals := values(t, dir, map[string]string{"backup.interval_hours": "24"})
	if _, err := Create(context.Background(), st, vals, day); err != nil {
		t.Fatal(err)
	}
	w := &fakeWait{}
	s := New(st, vals, func() time.Time { return day.Add(10 * time.Hour) })
	s.wait = w.wait
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, "the first wait", func() bool { return w.count() == 1 })
	if copies(dir) != 1 || w.last() != 14*time.Hour {
		t.Errorf("copies = %d, wait = %v: want no new copy and a wait of 14 h", copies(dir), w.last())
	}
}

func TestRunMakesNoCopiesWithIntervalZeroUntilTheSettingChanges(t *testing.T) {
	dir, st := dataFolder(t)
	w := &fakeWait{}
	s := New(st, values(t, dir, map[string]string{"backup.interval_hours": "0"}), func() time.Time { return day })
	s.wait = w.wait
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(100 * time.Millisecond)
	if copies(dir) != 0 || w.count() != 0 {
		t.Fatalf("copies = %d, waits = %d: 0 switches the copies off", copies(dir), w.count())
	}
	s.SetValues(values(t, dir, map[string]string{"backup.interval_hours": "12"}))
	waitFor(t, "the copy after the change", func() bool { return w.count() == 1 })
	if copies(dir) != 1 {
		t.Errorf("copies = %d after the setting was changed", copies(dir))
	}
}

func TestAFailedCopyIsAProblemAndIsTriedAgain(t *testing.T) {
	dir, st := dataFolder(t)
	blocked := filepath.Join(dir, "file")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := &fakeWait{}
	s := New(st, values(t, dir, map[string]string{"backup.dir": blocked, "backup.retry_minutes": "20"}), func() time.Time { return day })
	s.wait = w.wait
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, "the wait after the failure", func() bool { return w.count() == 1 })
	if w.last() != 20*time.Minute || !strings.Contains(s.Problem(), "The copy of the database failed") || !strings.Contains(s.Problem(), "backup.dir") {
		t.Fatalf("wait = %v, problem = %q", w.last(), s.Problem())
	}
	s.SetValues(values(t, dir, nil)) // the default folder works
	waitFor(t, "the copy after the change", func() bool { return w.count() == 2 })
	if s.Problem() != "" || copies(dir) != 1 {
		t.Errorf("problem = %q, copies = %d", s.Problem(), copies(dir))
	}
}
