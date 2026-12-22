// Package backup keeps copies of the database and the key file: the server makes one every backup.interval_hours
// and keeps the newest backup.keep, and the command spng backup makes one on demand.
package backup

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/contain"
	"github.com/brightcolor/spng/internal/store"
)

// A copy is a folder spng-<date>-<time> (UTC). While it is written its name ends in .part.
const (
	namePrefix = "spng-"
	nameLayout = "20060102-150405"
	partSuffix = ".part"
	// DatabaseName is the file of the database inside a copy, the same as in the data folder.
	DatabaseName = "spng.db"
)

var namePattern = regexp.MustCompile(`^spng-\d{8}-\d{6}$`)

// Dir returns the folder of the copies. A relative backup.dir lies in the data folder.
func Dir(vals config.Values) string {
	dir := vals.String("backup.dir")
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(vals.String("data.dir"), dir)
	}
	return dir
}

func keyFile(vals config.Values) string {
	path := vals.String("security.key_file")
	if !filepath.IsAbs(path) {
		path = filepath.Join(vals.String("data.dir"), path)
	}
	return path
}

// reason is the text of an error without the full stop some systems end it with, for the middle of a sentence.
func reason(err error) string { return strings.TrimRight(err.Error(), ". ") }

func unusable(dir string, err error) error {
	return apperr.New("backup_dir_unusable",
		fmt.Sprintf("The folder %q for the copies of the database cannot be used: %s.", dir, reason(err)),
		"Create the folder, give the user running Smokeping-ng write access to it, or change the setting backup.dir.")
}

// Create writes a copy of the database and of the key file into a new folder and returns its path. The server
// keeps working meanwhile. A copy that is cut off leaves nothing behind that counts as a copy.
func Create(ctx context.Context, st *store.Store, vals config.Values, at time.Time) (string, error) {
	root := Dir(vals)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", unusable(root, err)
	}
	final := filepath.Join(root, namePrefix+at.UTC().Format(nameLayout))
	if _, err := os.Stat(final); err == nil {
		return "", apperr.New("backup_exists", fmt.Sprintf("A copy with the name %q exists already.", filepath.Base(final)),
			"Wait a second and run the command again.")
	}
	part := final + partSuffix
	_ = os.RemoveAll(part)
	if err := os.Mkdir(part, 0o700); err != nil {
		return "", unusable(root, err)
	}
	done := false
	defer func() {
		if !done {
			_ = os.RemoveAll(part)
		}
	}()
	if err := st.CopyTo(ctx, filepath.Join(part, DatabaseName)); err != nil {
		return "", apperr.New("backup_failed", fmt.Sprintf("The database could not be copied to %q: %s.", root, reason(err)),
			"Check the free space there; a copy needs about as much as the database itself.")
	}
	// The copy holds what the database holds, so only the owner may read it, as with the database itself.
	if err := os.Chmod(filepath.Join(part, DatabaseName), 0o600); err != nil {
		return "", unusable(root, err)
	}
	key := keyFile(vals)
	raw, err := os.ReadFile(key)
	if err != nil {
		return "", apperr.New("backup_key_unreadable", fmt.Sprintf("The key file %q could not be read: %s.", key, reason(err)),
			"Without it a copy cannot open the sealed values. Check the setting security.key_file and the rights on the file.")
	}
	if err := os.WriteFile(filepath.Join(part, filepath.Base(key)), raw, 0o600); err != nil {
		return "", unusable(root, err)
	}
	if err := os.Rename(part, final); err != nil {
		return "", unusable(root, err)
	}
	done = true
	return final, nil
}

// list returns the names of the finished copies, oldest first, and of the cut off ones.
func list(root string) (finished, cutOff []string, err error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, unusable(root, err)
	}
	for _, e := range entries {
		switch name := e.Name(); {
		case !e.IsDir():
		case namePattern.MatchString(name):
			finished = append(finished, name)
		case strings.HasSuffix(name, partSuffix) && namePattern.MatchString(strings.TrimSuffix(name, partSuffix)):
			cutOff = append(cutOff, name)
		}
	}
	sort.Strings(finished)
	return finished, cutOff, nil
}

// Latest returns when the newest copy was made.
func Latest(vals config.Values) (time.Time, bool) {
	finished, _, err := list(Dir(vals))
	if err != nil || len(finished) == 0 {
		return time.Time{}, false
	}
	at, err := time.Parse(nameLayout, strings.TrimPrefix(finished[len(finished)-1], namePrefix))
	return at, err == nil
}

// Prune removes the copies beyond the newest backup.keep and those that were cut off. It returns the names of
// what it removed and leaves everything else in the folder alone.
func Prune(vals config.Values) ([]string, error) {
	root := Dir(vals)
	finished, remove, err := list(root)
	if err != nil {
		return nil, err
	}
	if extra := len(finished) - vals.Int("backup.keep"); extra > 0 {
		remove = append(remove, finished[:extra]...)
	}
	sort.Strings(remove)
	for _, name := range remove {
		if err := os.RemoveAll(filepath.Join(root, name)); err != nil {
			return nil, unusable(root, err)
		}
	}
	return remove, nil
}

// Service makes the regular copies of a running server.
type Service struct {
	st   *store.Store
	now  func() time.Time
	wait func(time.Duration) <-chan time.Time // tests replace it
	log  *slog.Logger

	mu      sync.Mutex
	vals    config.Values
	problem string
	changed chan struct{}
}

// New creates the service. now may be nil for time.Now.
func New(st *store.Store, vals config.Values, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{st: st, vals: vals, now: now, wait: time.After, log: slog.Default(), changed: make(chan struct{}, 1)}
}

// SetValues replaces the settings. Run looks at once whether a copy is due under the new ones.
func (s *Service) SetValues(v config.Values) {
	s.mu.Lock()
	s.vals = v
	s.mu.Unlock()
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *Service) values() config.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vals
}

// Problem says why the latest copy failed, with the next step; it is empty when the latest copy worked.
func (s *Service) Problem() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.problem
}

// Problems returns Problem as a list, for the health of the server.
func (s *Service) Problems() []string {
	if p := s.Problem(); p != "" {
		return []string{p}
	}
	return nil
}

func (s *Service) setProblem(p string) {
	s.mu.Lock()
	s.problem = p
	s.mu.Unlock()
}

// Run makes a copy whenever the newest one is older than backup.interval_hours, and removes the copies beyond
// backup.keep. After a failure it tries again after backup.retry_minutes. With an interval of 0 it makes none.
func (s *Service) Run(ctx context.Context) {
	for ctx.Err() == nil {
		vals := s.values()
		interval := vals.Duration("backup.interval_hours")
		var timer <-chan time.Time
		if interval > 0 {
			// Without a copy so far, one is due now.
			var next time.Duration
			if last, ok := Latest(vals); ok {
				next = last.Add(interval).Sub(s.now())
			}
			if next <= 0 {
				next = interval
				if !s.copyNow(ctx, vals) {
					next = vals.Duration("backup.retry_minutes")
				}
			}
			timer = s.wait(next)
		} else {
			s.setProblem("")
		}
		select {
		case <-ctx.Done():
		case <-timer:
		case <-s.changed:
		}
	}
}

// copyNow makes one copy and removes the old ones. It reports whether the copy worked.
func (s *Service) copyNow(ctx context.Context, vals config.Values) bool {
	var path string
	var err error
	if crash := contain.Do("the copy of the database", func() { path, err = Create(ctx, s.st, vals, s.now()) }); crash != nil {
		err = crash
	}
	if err != nil {
		if ctx.Err() != nil {
			return false
		}
		s.setProblem("The copy of the database failed: " + err.Error())
		s.log.Error("The copy of the database failed.", "problem", err.Error())
		return false
	}
	s.setProblem("")
	removed, err := Prune(vals)
	if err != nil {
		s.log.Warn("Old copies of the database could not be removed.", "problem", err.Error())
	}
	s.log.Info("A copy of the database and the key file was made.", "folder", path, "old_copies_removed", len(removed))
	return true
}
